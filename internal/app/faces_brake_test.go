package app

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

const quickFrame = 10 * time.Millisecond

// waitReason waits until the face of owner is hidden for that reason.
func (r *faceRig) waitReason(owner, reason string) {
	r.t.Helper()
	waitFaces(r.t, func() string { return fmt.Sprintf("%+v, want %s", r.state(owner), reason) },
		func() bool { return r.state(owner).Reason == reason })
}

// A face the brake took off comes back 10 s later at the earliest, whatever its
// program puts meanwhile; then the last Put is enough.
func TestBrakedFaceStaysAwayForTenSeconds(t *testing.T) {
	var script atomic.Pointer[[]time.Duration]
	script.Store(&[]time.Duration{3100 * time.Millisecond, quickFrame})
	scriptElapsed(t, &script)
	r := newFaceRig(t)
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	r.waitReason("p1", "render_error")

	r.advance(2 * time.Second)
	if st := r.put("p1", faceSpec("a")); st.State != "hidden" || st.Reason != "render_error" {
		t.Fatalf("put after 2 s: %+v", st)
	}
	// Ending it and starting another one is no way around.
	if err := r.e.RemoveFace("p1", "a"); err != nil {
		t.Fatal(err)
	}
	r.advance(2 * time.Second)
	if st := r.put("p1", faceSpec("b")); st.State != "hidden" || st.Reason != "render_error" {
		t.Fatalf("another id after 4 s: %+v", st)
	}
	r.stays(barID, "blue")
	// Another program is not held up.
	r.allow("p2")
	r.put("p2", faceSpec("a"))
	r.wantState("p2", "shown", "", barID)
	if err := r.e.RemoveFace("p2", "a"); err != nil {
		t.Fatal(err)
	}

	r.advance(5900 * time.Millisecond)
	r.wantState("p1", "hidden", "render_error")
	r.advance(100 * time.Millisecond)
	r.waitColor(barID, "red") // by the ticker, without another Put
	r.wantState("p1", "shown", "", barID)
}

// Only the brake makes a face wait: one that could not be built is taken again
// with the next Put.
func TestUnbuiltFaceComesBackWithTheNextPut(t *testing.T) {
	old := newFaceRenderer
	var broken atomic.Bool
	broken.Store(true)
	newFaceRenderer = func(l lcd.Layout) (*lcd.Renderer, error) {
		if broken.Load() {
			return nil, errors.New("no renderer")
		}
		return old(l)
	}
	t.Cleanup(func() { newFaceRenderer = old })
	r := newFaceRig(t)
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	r.waitReason("p1", "render_error")
	broken.Store(false)
	r.advance(time.Second)
	r.put("p1", faceSpec("a"))
	r.wantState("p1", "shown", "", barID)
	r.waitColor(barID, "red")
}

// frameTimes makes every frame of a face count as took and tells when each was
// drawn.
func frameTimes(t *testing.T, took func(n int) time.Duration) func() []time.Time {
	t.Helper()
	old := faceElapsed
	var mu sync.Mutex
	var at []time.Time
	faceElapsed = func(string, time.Time) time.Duration {
		mu.Lock()
		defer mu.Unlock()
		at = append(at, time.Now())
		return took(len(at))
	}
	t.Cleanup(func() { faceElapsed = old })
	return func() []time.Time {
		mu.Lock()
		defer mu.Unlock()
		return append([]time.Time(nil), at...)
	}
}

// After a slow frame the worker rests as long as the drawing took, whatever
// wakes it: another Put, or the face ending and starting anew.
func TestWorkerRestsAfterASlowFrame(t *testing.T) {
	const slow = 1200 * time.Millisecond
	for name, disturb := range map[string]func(r *faceRig){
		"undisturbed": func(*faceRig) {},
		"another put": func(r *faceRig) {
			r.advance(time.Second)
			r.put("p1", faceSpec("a"))
		},
		"ended and put": func(r *faceRig) {
			if err := r.e.RemoveFace("p1", "a"); err != nil {
				r.t.Fatal(err)
			}
			r.waitColor(barID, "blue")
			r.advance(time.Second)
			r.put("p1", faceSpec("b"))
		},
		"settings changed": func(r *faceRig) { r.normal(barID, "yellow.png") },
	} {
		t.Run(name, func(t *testing.T) {
			times := frameTimes(t, func(n int) time.Duration {
				if n == 1 {
					return slow
				}
				return quickFrame
			})
			r := newFaceRig(t)
			r.allow("p1")
			r.put("p1", faceSpec("a"))
			waitFaces(t, func() string { return "no frame" }, func() bool { return len(times()) >= 1 })
			disturb(r)
			waitFaces(t, func() string { return "no second frame" }, func() bool { return len(times()) >= 2 })
			if at := times(); at[1].Sub(at[0]) < slow {
				t.Fatalf("the next frame came after %v, want at least %v", at[1].Sub(at[0]), slow)
			}
			r.waitColor(barID, "red")
		})
	}
}

// While the worker rests, the picture of a face that was hidden goes at once.
func TestRestingWorkerDropsAHiddenFace(t *testing.T) {
	times := frameTimes(t, func(int) time.Duration { return 2900 * time.Millisecond })
	r := newFaceRig(t)
	r.allow("p1")
	r.allow("p2")
	r.put("p2", faceSpec("a"))
	r.advance(time.Second)
	r.wantState("p2", "shown", "", barID)
	waitFaces(t, func() string { return "no frame" }, func() bool { return len(times()) >= 1 })
	r.waitColor(barID, "red")
	start := time.Now()
	green := faceSpec("a")
	green.Bar = colorLayout(1920, 480, "#00ff00")
	r.put("p1", green) // now p1 holds the display
	r.waitColor(barID, "blue")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the other face's picture stayed for %v", d)
	}
}

// A program that puts its face anew after every frame does not get around the
// brake.
func TestNewPutDoesNotForgetASlowFrame(t *testing.T) {
	times := frameTimes(t, func(int) time.Duration { return 1100 * time.Millisecond })
	r := newFaceRig(t)
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	waitFaces(t, func() string { return "no frame" }, func() bool { return len(times()) >= 1 })
	r.advance(time.Second)
	r.put("p1", faceSpec("a"))
	r.waitReason("p1", "render_error")
	if n := len(times()); n != 2 {
		t.Errorf("%d slow frames, want the brake after two", n)
	}
}

// searchingSensors takes a while to look a source up. Unlike a refresh in
// progress that is work the face causes.
type searchingSensors struct{ metrics.Func }

func (s *searchingSensors) Get(source string) (metrics.Reading, bool) {
	if source != "Test/Search" {
		return metrics.Reading{}, false
	}
	time.Sleep(700 * time.Millisecond)
	return metrics.Reading{Value: 1}, true
}

func TestCostlyLookupsBrakeAFace(t *testing.T) {
	r := newFaceRig(t)
	r.e.prov.Swap(&searchingSensors{})
	s := faceSpec("a")
	s.Bar.Widgets = append(s.Bar.Widgets, lcd.Widget{Type: "value", X: 0, Y: 100, W: 200, H: 100, Source: "Test/Search"})
	r.allow("p1")
	r.put("p1", s)
	r.waitReason("p1", "render_error")
}

// faceLog returns the lines about the face id.
func faceLog(lg *lockedLog, id string) []string { return lg.lines(fmt.Sprintf("face %q", id)) }

func checkFaceLine(t *testing.T, line string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(line, w) {
			t.Errorf("log line %q lacks %q", line, w)
		}
	}
	if strings.Contains(line, "Example") || strings.Contains(line, "Launcher") {
		t.Errorf("log line has text of the program: %q", line)
	}
}

func TestBrakeIsLogged(t *testing.T) {
	var script atomic.Pointer[[]time.Duration]
	script.Store(&[]time.Duration{3100 * time.Millisecond})
	scriptElapsed(t, &script)
	lg := captureLog(t)
	r := newFaceRig(t)
	s := faceSpec("braked")
	s.Round = colorLayout(480, 480, "#00ff00")
	r.allow("p1", barID, fanID) // two workers draw it
	r.put("p1", s)
	r.waitReason("p1", "render_error")
	r.waitColor(barID, "blue")
	r.waitColor(fanID, "blue")
	got := faceLog(lg, "braked")
	if len(got) != 1 {
		t.Fatalf("log lines %q, want one", got)
	}
	checkFaceLine(t, got[0], `"p1"`, "3.1s")
}

// A program that keeps sending a face that cannot be built does not fill the
// log.
func TestUnbuiltFaceIsLoggedNowAndThen(t *testing.T) {
	old := newFaceRenderer
	newFaceRenderer = func(lcd.Layout) (*lcd.Renderer, error) { return nil, errors.New("secret reason") }
	t.Cleanup(func() { newFaceRenderer = old })
	lg := captureLog(t)
	r := newFaceRig(t)
	r.allow("p1")
	put := func() {
		t.Helper()
		rev := func() uint64 {
			r.e.fc.brokenMu.Lock()
			defer r.e.fc.brokenMu.Unlock()
			return r.e.fc.broken["p1"]
		}
		before := rev()
		r.put("p1", faceSpec("unbuilt"))
		waitFaces(t, func() string { return "the face was not given up" }, func() bool { return rev() != before })
	}
	for range 4 { // at 0, 3, 6 and 9 s
		put()
		r.advance(3 * time.Second)
	}
	got := faceLog(lg, "unbuilt")
	if len(got) != 1 {
		t.Fatalf("log lines within 10 s: %q, want one", got)
	}
	checkFaceLine(t, got[0], `"p1"`, "after")
	if strings.Contains(got[0], "secret") {
		t.Errorf("the reason may quote the face: %q", got[0])
	}
	put() // at 12 s
	waitFaces(t, func() string { return "no second line" }, func() bool { return len(faceLog(lg, "unbuilt")) == 2 })
}
