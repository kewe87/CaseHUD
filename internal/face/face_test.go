package face

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

// clock is a test clock that only moves when told to.
type clock struct{ t time.Time }

func newClock() *clock { return &clock{t: time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)} }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func setup() (*Manager, *clock)      { c := newClock(); return New(c.now), c }

// barLayout is a neutral 1920x480 design: two text values, a graph and a gauge
// on an own sensor.
func barLayout() *lcd.Layout {
	return &lcd.Layout{
		Name: "Example", Width: 1920, Height: 480, IntervalMS: 500, HistorySize: 60,
		Widgets: []lcd.Widget{
			{Type: "text", X: 0, Y: 0, W: 480, H: 120, Source: "Face/mode"},
			{Type: "value", X: 0, Y: 120, W: 480, H: 360, Label: "FPS", Source: "Face/real_fps"},
			{Type: "graph", X: 480, Y: 0, W: 960, H: 480, Label: "FRAME", Source: "Face/frame_ms", Max: 50},
			{Type: "gauge", X: 1440, Y: 0, W: 480, H: 480, Label: "CPU", Source: "Load/CPU Total", Max: 100},
		},
	}
}

func roundLayout() *lcd.Layout {
	return &lcd.Layout{Width: 480, Height: 480, Widgets: []lcd.Widget{
		{Type: "value", X: 0, Y: 0, W: 480, H: 480, Source: "Face/real_fps"},
	}}
}

func spec(id string) Spec { return Spec{ID: id, Name: "Example " + id, Bar: barLayout()} }

func mustPut(t *testing.T, m *Manager, owner string, s Spec) Face {
	t.Helper()
	f, err := m.Put(owner, s)
	if err != nil {
		t.Fatalf("Put(%q, %q): %v", owner, s.ID, err)
	}
	return f
}

func mustValues(t *testing.T, m *Manager, owner, id string, vs ...Value) {
	t.Helper()
	if err := m.Values(owner, id, vs); err != nil {
		t.Fatalf("Values(%q, %q): %v", owner, id, err)
	}
}

func ids(fs []Face) string {
	s := ""
	for _, f := range fs {
		s += f.ID + " "
	}
	return s
}

func get(m *Manager, owner, id, source string) (metrics.Reading, bool) {
	return m.Provider(owner, id, &base{}).Get(source)
}

func TestLeaseEnds(t *testing.T) {
	m, c := setup()
	f := mustPut(t, m, "p1", spec("a"))
	if want := c.t.Add(5 * time.Second); !f.Until.Equal(want) {
		t.Fatalf("Until = %v, want %v", f.Until, want)
	}
	c.add(4900 * time.Millisecond)
	if len(m.List()) != 1 {
		t.Fatal("face gone before the lease ended")
	}
	c.add(100 * time.Millisecond)
	if n := len(m.List()); n != 0 {
		t.Fatalf("%d faces after the lease ended", n)
	}
	if err := m.Values("p1", "a", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Values after the end: %v", err)
	}

	mustPut(t, m, "p1", spec("a"))
	c.add(4 * time.Second)
	mustValues(t, m, "p1", "a", Value{ID: "x", Num: 1})
	if want := c.t.Add(5 * time.Second); !m.List()[0].Until.Equal(want) {
		t.Fatalf("Until = %v, want %v", m.List()[0].Until, want)
	}
	c.add(4900 * time.Millisecond)
	if len(m.List()) != 1 {
		t.Fatal("Values did not extend the lease")
	}
	c.add(100 * time.Millisecond)
	if len(m.List()) != 0 {
		t.Fatal("extended lease did not end")
	}
}

func TestLeaseLimits(t *testing.T) {
	m, c := setup()
	for _, d := range []time.Duration{time.Second, 2*time.Second - 1, 30*time.Second + 1, 31 * time.Second, -time.Second} {
		s := spec("a")
		s.Lease = d
		_, err := m.Put("p1", s)
		wantInvalid(t, fmt.Sprint(d), err, "leaseSeconds")
	}
	for i, d := range []time.Duration{0, 2 * time.Second, 30 * time.Second} {
		c.add(time.Second)
		s := spec("a")
		s.Lease = d
		f := mustPut(t, m, "p1", s)
		want := d
		if i == 0 {
			want = 5 * time.Second
		}
		if f.Lease != want || !f.Until.Equal(c.t.Add(want)) {
			t.Fatalf("lease %v: got %v until %v", d, f.Lease, f.Until)
		}
	}
}

func TestPutReplacesAndClearsValues(t *testing.T) {
	m, c := setup()
	first := mustPut(t, m, "p1", spec("a"))
	mustValues(t, m, "p1", "a", Value{ID: "x", Num: 1})
	if !m.Hide("p1", "a") {
		t.Fatal("Hide = false")
	}
	c.add(time.Second)
	second := mustPut(t, m, "p1", spec("a"))
	if second.Rev <= first.Rev {
		t.Fatalf("Rev %d after %d", second.Rev, first.Rev)
	}
	if !second.Hidden || !m.List()[0].Hidden {
		t.Fatal("Hidden lost by replacing the same face")
	}
	if _, ok := get(m, "p1", "a", "Face/x"); ok {
		t.Fatal("old value survived the Put")
	}

	c.add(time.Second)
	other := mustPut(t, m, "p1", spec("b"))
	if other.Hidden {
		t.Fatal("another face starts hidden")
	}
	if got := ids(m.List()); got != "b " {
		t.Fatalf("faces = %q", got)
	}
	if err := m.Values("p1", "a", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Values on the replaced face: %v", err)
	}
}

func TestHiddenEndsWithTheFace(t *testing.T) {
	m, c := setup()
	mustPut(t, m, "p1", spec("a"))
	m.Hide("p1", "a")
	if !m.Remove("p1", "a") {
		t.Fatal("Remove = false")
	}
	c.add(time.Second)
	if mustPut(t, m, "p1", spec("a")).Hidden {
		t.Fatal("still hidden after Remove")
	}
	m.Hide("p1", "a")
	c.add(5 * time.Second)
	if m.Hide("p1", "a") {
		t.Fatal("Hide on an ended face = true")
	}
	if m.Remove("p1", "a") {
		t.Fatal("Remove on an ended face = true")
	}
	if mustPut(t, m, "p1", spec("a")).Hidden {
		t.Fatal("still hidden after the lease ended")
	}
}

func TestNinthOwnerIsRefused(t *testing.T) {
	m, c := setup()
	for i := range 8 {
		mustPut(t, m, fmt.Sprint("p", i), spec("a"))
	}
	if _, err := m.Put("p8", spec("a")); !errors.Is(err, ErrFull) {
		t.Fatalf("ninth Put: %v, want ErrFull", err)
	}
	c.add(time.Second)
	// a program that has a face may replace it, also with another id
	mustPut(t, m, "p0", spec("b"))
	// a refused call does not count against the rate
	if _, err := m.Put("p8", spec("a")); !errors.Is(err, ErrFull) {
		t.Fatalf("ninth Put: %v, want ErrFull", err)
	}
	m.RemoveOwner("p1")
	mustPut(t, m, "p8", spec("a"))
	c.add(10 * time.Second)
	mustPut(t, m, "p9", spec("a")) // ended faces do not take a place
}

func TestOwnersAreSeparate(t *testing.T) {
	m, _ := setup()
	mustPut(t, m, "p1", spec("a"))
	mustPut(t, m, "p2", spec("b"))
	if err := m.Values("p2", "a", []Value{{ID: "x", Num: 1}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign Values: %v", err)
	}
	if m.Remove("p2", "a") || m.Hide("p2", "a") {
		t.Fatal("foreign Remove or Hide succeeded")
	}
	mustValues(t, m, "p1", "a", Value{ID: "x", Num: 1})
	if _, ok := get(m, "p2", "a", "Face/x"); ok {
		t.Fatal("foreign program reads the value")
	}
	m.RemoveOwner("p1")
	if got := ids(m.List()); got != "b " {
		t.Fatalf("faces = %q", got)
	}
}

func TestValueRate(t *testing.T) {
	m, c := setup()
	mustPut(t, m, "p1", spec("a"))
	for range 4 {
		c.add(100 * time.Millisecond)
		mustValues(t, m, "p1", "a", Value{ID: "x", Num: 1})
	}
	until := m.List()[0].Until
	c.add(100 * time.Millisecond)
	if err := m.Values("p1", "a", []Value{{ID: "x", Num: 2}}); !errors.Is(err, ErrTooFast) {
		t.Fatalf("fifth call: %v, want ErrTooFast", err)
	}
	if !m.List()[0].Until.Equal(until) {
		t.Fatal("refused call extended the lease")
	}
	if r, _ := get(m, "p1", "a", "Face/x"); r.Value != 1 {
		t.Fatalf("refused call changed the value: %v", r.Value)
	}
	// invalid input is reported as such, not as too fast
	wantInvalid(t, "invalid while limited", m.Values("p1", "a", []Value{{ID: "X"}}), "values")
	// the first call leaves the window 1 s after it was made; the refused one
	// did not count
	c.add(600 * time.Millisecond)
	mustValues(t, m, "p1", "a", Value{ID: "x", Num: 3})
	if err := m.Values("p1", "a", nil); !errors.Is(err, ErrTooFast) {
		t.Fatalf("window is not sliding: %v", err)
	}
}

func TestPutRate(t *testing.T) {
	m, c := setup()
	mustPut(t, m, "p1", spec("a"))
	c.add(999 * time.Millisecond)
	until := m.List()[0].Until
	if _, err := m.Put("p1", spec("a")); !errors.Is(err, ErrTooFast) {
		t.Fatalf("second Put: %v, want ErrTooFast", err)
	}
	if !m.List()[0].Until.Equal(until) {
		t.Fatal("refused Put extended the lease")
	}
	_, err := m.Put("p1", Spec{ID: "a"})
	wantInvalid(t, "invalid while limited", err, "name")
	mustPut(t, m, "p2", spec("a")) // per program
	c.add(time.Millisecond)
	mustPut(t, m, "p1", spec("a"))

	// remove and put in a loop does not get around the limit
	m.Remove("p1", "a")
	if _, err := m.Put("p1", spec("a")); !errors.Is(err, ErrTooFast) {
		t.Fatalf("Put after Remove: %v, want ErrTooFast", err)
	}
	m.RemoveOwner("p1")
	if _, err := m.Put("p1", spec("b")); !errors.Is(err, ErrTooFast) {
		t.Fatalf("Put after RemoveOwner: %v, want ErrTooFast", err)
	}
}

// PutTooSoon tells beforehand what Put would say about the rate, and nothing
// else: asking does not count as a call.
func TestPutTooSoon(t *testing.T) {
	m, c := setup()
	for range 2 {
		if m.PutTooSoon("p1") {
			t.Fatal("too soon before any Put")
		}
	}
	mustPut(t, m, "p1", spec("a"))
	c.add(999 * time.Millisecond)
	if !m.PutTooSoon("p1") || m.PutTooSoon("p2") {
		t.Fatal("within the second")
	}
	c.add(time.Millisecond)
	if m.PutTooSoon("p1") {
		t.Fatal("a second later")
	}
}

func TestValidID(t *testing.T) {
	for id, want := range map[string]bool{"a": true, "game_1-x": true, strings.Repeat("a", 32): true,
		"": false, "A": false, "a.b": false, "a/b": false, strings.Repeat("a", 33): false, "a\n": false} {
		if ValidID(id) != want {
			t.Errorf("%q: %t", id, !want)
		}
	}
}

func TestOldRateEntriesAreDropped(t *testing.T) {
	m, c := setup()
	for i := range 100 {
		owner := fmt.Sprint("p", i)
		mustPut(t, m, owner, spec("a"))
		m.RemoveOwner(owner)
		c.add(time.Second)
	}
	if n := len(m.puts); n > 1 {
		t.Fatalf("%d rate entries kept", n)
	}
}

func TestLatestFaceFirst(t *testing.T) {
	m, c := setup()
	mustPut(t, m, "p1", spec("a"))
	mustPut(t, m, "p2", spec("b")) // same instant: still later
	c.add(time.Second)
	mustPut(t, m, "p3", spec("c"))
	if got := ids(m.List()); got != "c b a " {
		t.Fatalf("order = %q", got)
	}
	c.add(time.Second)
	mustPut(t, m, "p1", spec("a"))
	if got := ids(m.List()); got != "c b a " {
		t.Fatalf("order after replacing = %q", got)
	}
	c.add(time.Second)
	mustPut(t, m, "p1", spec("d"))
	if got := ids(m.List()); got != "d c b " {
		t.Fatalf("order after a new face = %q", got)
	}
}

func TestValuesMerge(t *testing.T) {
	m, c := setup()
	mustPut(t, m, "p1", spec("a"))
	mustValues(t, m, "p1", "a", Value{ID: "x", Num: 1}, Value{ID: "y", Num: 2})
	mustValues(t, m, "p1", "a", Value{ID: "y", Num: 3})
	for source, want := range map[string]float64{"Face/x": 1, "Face/y": 3} {
		if r, ok := get(m, "p1", "a", source); !ok || r.Value != want {
			t.Fatalf("%s = %v %v, want %v", source, r.Value, ok, want)
		}
	}

	// one invalid value rejects the whole call without extending the lease
	until := m.List()[0].Until
	c.add(time.Second)
	wantInvalid(t, "mixed call", m.Values("p1", "a", []Value{{ID: "x", Num: 9}, {ID: "Bad"}}), "values")
	if r, _ := get(m, "p1", "a", "Face/x"); r.Value != 1 {
		t.Fatalf("x = %v after a rejected call", r.Value)
	}
	if !m.List()[0].Until.Equal(until) {
		t.Fatal("rejected call extended the lease")
	}
}

func TestValueCount(t *testing.T) {
	m, c := setup()
	mustPut(t, m, "p1", spec("a"))
	var vs []Value
	for i := range 64 {
		vs = append(vs, Value{ID: fmt.Sprint("v", i), Num: 1})
	}
	mustValues(t, m, "p1", "a", vs...)
	// known ids, also twice in one call, do not add up
	mustValues(t, m, "p1", "a", Value{ID: "v0", Num: 2}, Value{ID: "v0", Num: 3})
	until := m.List()[0].Until
	c.add(100 * time.Millisecond)
	wantInvalid(t, "65th id", m.Values("p1", "a", []Value{{ID: "v1", Num: 7}, {ID: "more"}}), "values")
	if r, _ := get(m, "p1", "a", "Face/v1"); r.Value != 1 {
		t.Fatalf("v1 = %v after a refused call", r.Value)
	}
	if _, ok := get(m, "p1", "a", "Face/more"); ok {
		t.Fatal("65th value stored")
	}
	if !m.List()[0].Until.Equal(until) {
		t.Fatal("refused call extended the lease")
	}
}

func TestStateIsCopied(t *testing.T) {
	m, _ := setup()
	s := spec("a")
	s.Round = roundLayout()
	s.Background = image.NewRGBA(image.Rect(0, 0, 1920, 480))
	f := mustPut(t, m, "p1", s)
	s.Bar.Widgets[0].Source = "changed"
	s.Bar.Name = "changed"
	s.Round.Widgets[0].Source = "changed"
	f.Bar.Widgets[1].Source = "changed"
	f.Round.Width = 1
	l := m.List()[0]
	l.Bar.Widgets[2].Source = "changed"
	l.Round.Widgets[0].Label = "changed"

	got := m.List()[0]
	want := barLayout()
	if got.Bar.Name != want.Name {
		t.Fatalf("name = %q", got.Bar.Name)
	}
	for i, w := range got.Bar.Widgets {
		if w.Source != want.Widgets[i].Source {
			t.Fatalf("widget %d source = %q", i, w.Source)
		}
	}
	if r := got.Round; r.Width != 480 || r.Widgets[0].Source != "Face/real_fps" || r.Widgets[0].Label != "" {
		t.Fatalf("round layout changed: %+v", r)
	}
	if got.Background != s.Background {
		t.Fatal("background not handed through")
	}

	vs := []Value{{ID: "x", Num: 1}}
	mustValues(t, m, "p1", "a", vs...)
	vs[0].Num = 2
	if r, _ := get(m, "p1", "a", "Face/x"); r.Value != 1 {
		t.Fatalf("x = %v", r.Value)
	}
}

func TestConcurrentUse(t *testing.T) {
	m := New(time.Now)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			owner := fmt.Sprint("p", i)
			p := m.Provider(owner, "a", &base{})
			for range 50 {
				_, _ = m.Put(owner, spec("a"))
				_ = m.Values(owner, "a", []Value{{ID: "x", Num: 1}})
				p.Get("Face/x")
				m.List()
				m.Hide(owner, "a")
				m.Remove(owner, "b")
			}
		}()
	}
	wg.Wait()
	if n := len(m.List()); n != 8 {
		t.Fatalf("%d faces", n)
	}
}
