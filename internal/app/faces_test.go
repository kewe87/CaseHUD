package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/face"
	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

const (
	barID = "us88-0"
	fanID = "tllcd-p1-i0"
	aioID = "aio-7398-0" // square: neither bar nor round
)

// faceRig is a demo engine with a bar display whose clock, cooling alarm and
// processes the test controls. Normal content is a plain media picture and each
// face layout has a background of its own, so the colour of a display says what
// is on it.
type faceRig struct {
	t       *testing.T
	e       *Engine
	offset  atomic.Int64 // ns added to the clock
	alarm   atomic.Bool
	real    atomic.Bool // ask the real cooling instead of alarm
	deadPID atomic.Int64
}

func (r *faceRig) now() time.Time {
	return time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC).Add(time.Duration(r.offset.Load()))
}

func (r *faceRig) advance(d time.Duration) time.Time {
	r.offset.Add(int64(d))
	return r.now()
}

// faceSeams replaces the alarm and process seams for one test. It must run
// before the engine starts, so they are restored after it stopped.
func faceSeams(t *testing.T, r *faceRig) {
	t.Helper()
	oldAlarm, oldAlive := faceAlarm, processAlive
	faceAlarm = func(e *Engine) bool {
		if r.real.Load() {
			return oldAlarm(e)
		}
		return r.alarm.Load()
	}
	processAlive = func(pid int) bool { return int64(pid) != r.deadPID.Load() }
	t.Cleanup(func() { faceAlarm, processAlive = oldAlarm, oldAlive })
}

func newFaceRig(t *testing.T) *faceRig {
	t.Helper()
	t.Setenv("CASEHUD_DEMO_BAR", "1")
	r := &faceRig{t: t}
	faceSeams(t, r)
	r.e = &Engine{Store: &Store{Dir: t.TempDir()}, Demo: true, Now: r.now}
	writeMedia(t, r.e, "blue.png", color.RGBA{0, 0, 255, 255})
	writeMedia(t, r.e, "yellow.png", color.RGBA{255, 255, 0, 255})
	if err := r.e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.e.Stop)
	for _, id := range []string{barID, fanID, aioID} {
		r.normal(id, "blue.png")
	}
	for _, id := range []string{barID, fanID, aioID} {
		r.waitColor(id, "blue")
	}
	return r
}

func writeMedia(t *testing.T, e *Engine, name string, c color.RGBA) {
	t.Helper()
	dir := filepath.Join(e.Store.Dir, "media")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, solidImage(image.Rect(0, 0, 64, 64), c)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *faceRig) normal(id, media string) {
	r.t.Helper()
	if err := r.e.SetPanelConfig(id, PanelConfig{Mode: "media", Media: media, Brightness: 50}); err != nil {
		r.t.Fatal(err)
	}
}

func colorName(c color.Color) string {
	r, g, b, _ := c.RGBA()
	hi := func(v uint32) bool { return v > 0xb000 }
	lo := func(v uint32) bool { return v < 0x5000 }
	switch {
	case hi(r) && lo(g) && lo(b):
		return "red"
	case lo(r) && hi(g) && lo(b):
		return "green"
	case lo(r) && lo(g) && hi(b):
		return "blue"
	case hi(r) && hi(g) && lo(b):
		return "yellow"
	case hi(r) && lo(g) && hi(b):
		return "magenta"
	case lo(r) && lo(g) && lo(b):
		return "black"
	case hi(r) && hi(g) && hi(b):
		return "white"
	}
	return "other"
}

// picture is what display id was sent last, nil if nothing yet.
func (r *faceRig) picture(id string) image.Image {
	b := r.e.Preview(id)
	if b == nil {
		return nil
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		r.t.Fatal(err)
	}
	return img
}

// shows is the colour in the middle of display id.
func (r *faceRig) shows(id string) string {
	img := r.picture(id)
	if img == nil {
		return "nothing"
	}
	b := img.Bounds()
	return colorName(img.At(b.Dx()/2, b.Dy()/2))
}

func waitFaces(t *testing.T, what func() string, ok func() bool) {
	t.Helper()
	for range 1500 { // up to 15 s: slow machines with -race
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout: %s", what())
}

func (r *faceRig) waitColor(id, want string) {
	r.t.Helper()
	waitFaces(r.t, func() string { return id + " shows " + r.shows(id) + ", want " + want },
		func() bool { return r.shows(id) == want })
}

// stays checks that display id keeps the colour for a while.
func (r *faceRig) stays(id, want string) {
	r.t.Helper()
	for range 30 {
		if got := r.shows(id); got != want {
			r.t.Fatalf("%s shows %s, want %s to stay", id, got, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func colorLayout(w, h int, bg string) *lcd.Layout {
	return &lcd.Layout{Width: w, Height: h, Background: bg, IntervalMS: 250,
		Widgets: []lcd.Widget{{Type: "text", X: 0, Y: 0, W: 100, H: 40, Text: "x", Size: 20}}}
}

func faceSpec(id string) face.Spec {
	return face.Spec{ID: id, Name: "Example", Game: "Example Game", Lease: 30 * time.Second,
		Bar: colorLayout(1920, 480, "#ff0000")}
}

func (r *faceRig) put(owner string, s face.Spec) FaceState {
	r.t.Helper()
	st, err := r.e.PutFace(owner, "Launcher "+owner, s)
	if err != nil {
		r.t.Fatal(err)
	}
	return st
}

func (r *faceRig) allow(owner string, panels ...string) {
	r.t.Helper()
	if err := r.e.SetFaceConsent(owner, FaceConsent{Name: "Launcher", Allowed: true, Panels: panels}); err != nil {
		r.t.Fatal(err)
	}
}

// state is the face of owner as Faces reports it.
func (r *faceRig) state(owner string) FaceState {
	r.t.Helper()
	fs := r.e.Faces(owner)
	if len(fs) != 1 {
		r.t.Fatalf("%d faces of %s", len(fs), owner)
	}
	return fs[0]
}

func (r *faceRig) wantState(owner, state, reason string, panels ...string) {
	r.t.Helper()
	st := r.state(owner)
	if st.State != state || st.Reason != reason || !slices.Equal(st.Panels, panels) {
		r.t.Fatalf("%s: %s/%q on %v, want %s/%q on %v", owner, st.State, st.Reason, st.Panels, state, reason, panels)
	}
}

func TestFaceWaitsForConsent(t *testing.T) {
	r := newFaceRig(t)
	st := r.put("p1", faceSpec("a"))
	want := FaceState{Owner: "p1", OwnerName: "Launcher p1", ID: "a", Name: "Example", Game: "Example Game",
		State: "waiting_consent", Until: r.now().Add(30 * time.Second)}
	if !reflect.DeepEqual(st, want) {
		t.Fatalf("state %+v, want %+v", st, want)
	}
	r.e.syncFaces(r.now())
	r.stays(barID, "blue")
	r.allow("p1")
	r.wantState("p1", "shown", "", barID)
	r.waitColor(barID, "red")
	r.stays(fanID, "blue")
	r.stays(aioID, "blue")
}

func TestFaceOnFansOnlyWhenPicked(t *testing.T) {
	t.Run("with a round layout", func(t *testing.T) {
		r := newFaceRig(t)
		s := faceSpec("a")
		s.Round = colorLayout(480, 480, "#00ff00")
		r.put("p1", s)
		r.allow("p1")
		r.waitColor(barID, "red")
		r.stays(fanID, "blue") // not picked
		r.allow("p1", barID, fanID, aioID)
		r.wantState("p1", "shown", "", fanID, barID)
		r.waitColor(fanID, "green")
		r.waitColor(barID, "red")
		r.stays(aioID, "blue") // a square display never shows a face
	})
	t.Run("without a round layout", func(t *testing.T) {
		r := newFaceRig(t)
		r.put("p1", faceSpec("a"))
		r.allow("p1", barID, fanID)
		r.waitColor(barID, "red")
		r.wantState("p1", "shown", "", barID)
		r.stays(fanID, "blue")
	})
}

func TestFaceDisplaysStates(t *testing.T) {
	r := newFaceRig(t)
	r.put("p1", faceSpec("a"))
	r.allow("p1", fanID) // only a fan, and there is no round layout
	r.wantState("p1", "hidden", "no_display")
	r.allow("p1")
	r.wantState("p1", "shown", "", barID)

	// The newer face takes the bar.
	s := faceSpec("b")
	s.Bar.Background = "#00ff00"
	r.put("p2", s)
	r.allow("p2")
	r.wantState("p2", "shown", "", barID)
	r.wantState("p1", "hidden", "other_face")
	r.waitColor(barID, "green")

	all := r.e.Faces("")
	if len(all) != 2 || all[0].Owner != "p2" || all[1].Owner != "p1" {
		t.Fatalf("all faces: %+v", all)
	}
}

func TestFaceBeatsAutomationAndRotation(t *testing.T) {
	r := newFaceRig(t)
	e := r.e
	r.normal(barID, "yellow.png")
	if err := e.SaveScene("Yellow"); err != nil {
		t.Fatal(err)
	}
	r.normal(barID, "blue.png")
	if err := e.SaveScene("Blue"); err != nil {
		t.Fatal(err)
	}
	r.put("p1", faceSpec("a"))
	r.allow("p1")
	r.waitColor(barID, "red")

	w := e.workers[barID]
	under := func(media string) {
		t.Helper()
		waitFaces(t, func() string { return "under the face: " + w.current().Media + ", want " + media },
			func() bool { return w.current().Media == media })
		if got := r.shows(barID); got != "red" {
			t.Fatalf("bar shows %s while a face is on", got)
		}
	}
	rc := e.Rotation()
	rc.Enabled, rc.IntervalS = true, 5
	if err := e.SetRotation(rc); err != nil {
		t.Fatal(err)
	}
	under("yellow.png")
	r.advance(6 * time.Second)
	under("blue.png")

	if err := e.SetAutomation(AutomationConfig{Enabled: true, Rules: []AutomationRule{{When: "game", Scene: "Yellow"}}}); err != nil {
		t.Fatal(err)
	}
	e.SetGamingHint(true, "x", 0, time.Minute)
	e.automate(r.now())
	e.automate(r.advance(4 * time.Second))
	under("yellow.png")
	r.stays(barID, "red")

	if err := e.RemoveFace("p1", "a"); err != nil {
		t.Fatal(err)
	}
	r.waitColor(barID, "yellow")
}

func TestFaceEnds(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, r *faceRig){
		"lease": func(t *testing.T, r *faceRig) { r.e.syncFaces(r.advance(31 * time.Second)) },
		"removed": func(t *testing.T, r *faceRig) {
			if err := r.e.RemoveFace("p1", "a"); err != nil {
				t.Fatal(err)
			}
		},
		"dropped":     func(t *testing.T, r *faceRig) { r.e.DropFaces("p1") },
		"all dropped": func(t *testing.T, r *faceRig) { r.e.DropFaces("") },
		"dead process": func(t *testing.T, r *faceRig) {
			r.deadPID.Store(4711)
			r.e.syncFaces(r.now())
		},
		"consent taken back": func(t *testing.T, r *faceRig) {
			if err := r.e.SetFaceConsent("p1", FaceConsent{Name: "Launcher"}); err != nil {
				t.Fatal(err)
			}
			r.wantState("p1", "hidden", "off")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFaceRig(t)
			s := faceSpec("a")
			s.PID = 4711
			r.put("p1", s)
			r.allow("p1")
			r.waitColor(barID, "red")
			end(t, r)
			r.waitColor(barID, "blue")
			if name != "consent taken back" && len(r.e.Faces("")) != 0 {
				t.Fatalf("face still there: %+v", r.e.Faces(""))
			}
		})
	}
}

// The ticker alone notices that a lease ran out or a process is gone, and it
// ends with the last face.
func TestFaceTickerEndsFaces(t *testing.T) {
	r := newFaceRig(t)
	running := func() bool {
		r.e.fc.mu.Lock()
		defer r.e.fc.mu.Unlock()
		return r.e.fc.running
	}
	if running() {
		t.Fatal("ticker runs without a face")
	}
	s := faceSpec("a")
	s.PID = 4711
	r.put("p1", s)
	r.allow("p1")
	r.waitColor(barID, "red")
	if !running() {
		t.Fatal("no ticker while a face exists")
	}
	r.deadPID.Store(4711)
	r.waitColor(barID, "blue")
	waitFaces(t, func() string { return "ticker still runs" }, func() bool { return !running() })

	r.advance(2 * time.Second)
	r.put("p1", faceSpec("a"))
	r.waitColor(barID, "red")
	r.advance(31 * time.Second)
	r.waitColor(barID, "blue")
	waitFaces(t, func() string { return "ticker still runs" }, func() bool { return !running() })

	r.put("p1", faceSpec("a"))
	r.waitColor(barID, "red")
	r.e.Stop() // with a face shown; a second Stop by the cleanup is harmless
	if _, err := r.e.PutFace("p2", "x", faceSpec("b")); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { r.e.fc.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("ticker left behind after Stop")
	}
}

func TestAlarmHidesFace(t *testing.T) {
	r := newFaceRig(t)
	r.put("p1", faceSpec("a"))
	r.allow("p1")
	r.waitColor(barID, "red")
	r.alarm.Store(true)
	r.e.syncFaces(r.now())
	r.wantState("p1", "hidden", "alarm")
	r.waitColor(barID, "blue")
	r.alarm.Store(false)
	r.waitColor(barID, "red") // by the ticker
	r.wantState("p1", "shown", "", barID)
}

func TestFaceKeepsSettings(t *testing.T) {
	r := newFaceRig(t)
	if err := r.e.persist(); err != nil {
		t.Fatal(err)
	}
	config := func() map[string]any {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(r.e.Store.Dir, "config.json"))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	before := config()
	r.put("p1", faceSpec("secret-face"))
	r.allow("p1")
	if err := r.e.FaceValues("p1", "secret-face", []face.Value{{ID: "secret_value", Num: 1}}); err != nil {
		t.Fatal(err)
	}
	r.waitColor(barID, "red")
	after := config()
	if after["faces"] == nil {
		t.Fatal("consent not saved")
	}
	delete(after, "faces")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("the face changed the configuration:\n%v\n%v", before, after)
	}

	r.normal(barID, "yellow.png")
	if got := r.e.cfgOf(barID).Media; got != "yellow.png" {
		t.Fatalf("setting not stored: %q", got)
	}
	r.waitColor(barID, "red") // the restarted worker shows the face again
	r.stays(barID, "red")
	b, err := os.ReadFile(filepath.Join(r.e.Store.Dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "yellow.png") || strings.Contains(string(b), "secret") {
		t.Fatalf("config.json: %s", b)
	}
	if err := r.e.RemoveFace("p1", "secret-face"); err != nil {
		t.Fatal(err)
	}
	r.waitColor(barID, "yellow")
}

func TestFaceSurvivesRescan(t *testing.T) {
	r := newFaceRig(t)
	r.put("p1", faceSpec("a"))
	r.allow("p1")
	r.waitColor(barID, "red")
	old := r.e.workers[barID]
	r.e.Rescan()
	r.e.mu.Lock()
	w := r.e.workers[barID]
	r.e.mu.Unlock()
	if w == old {
		t.Fatal("no new worker")
	}
	// At once, not only with the next tick of the ticker.
	if v := w.currentFace(); v == nil || v.owner != "p1" {
		t.Fatalf("the new worker has no face right after Rescan: %+v", v)
	}
	r.waitColor(barID, "red")
	r.wantState("p1", "shown", "", barID)
}

// scriptElapsed makes the frames of faces take the scripted times, one each,
// and the last one from then on. It returns how many frames were measured.
func scriptElapsed(t *testing.T, script *atomic.Pointer[[]time.Duration]) *atomic.Int64 {
	t.Helper()
	old := faceElapsed
	var mu sync.Mutex
	var n atomic.Int64
	faceElapsed = func(string, time.Time) time.Duration {
		mu.Lock()
		defer mu.Unlock()
		n.Add(1)
		s := *script.Load()
		if len(s) > 1 {
			rest := s[1:]
			script.Store(&rest)
		}
		return s[0]
	}
	t.Cleanup(func() { faceElapsed = old })
	return &n
}

func TestFaceRenderErrorKeepsNormal(t *testing.T) {
	const quick, slow = 10 * time.Millisecond, 1500 * time.Millisecond
	for name, tc := range map[string]struct {
		times  []time.Duration
		broken bool
	}{
		"one over 3 s":           {[]time.Duration{3100 * time.Millisecond, quick}, true},
		"two over 1 s in a row":  {[]time.Duration{quick, slow, slow, quick}, true},
		"slow ones apart":        {[]time.Duration{slow, quick, slow, quick, slow, quick}, false},
		"exactly 1 s is no case": {[]time.Duration{time.Second}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var script atomic.Pointer[[]time.Duration]
			script.Store(&tc.times)
			n := scriptElapsed(t, &script)
			r := newFaceRig(t)
			r.put("p1", faceSpec("a"))
			r.allow("p1")
			if !tc.broken {
				waitFaces(t, func() string { return "too few frames" }, func() bool { return n.Load() >= 8 })
				r.wantState("p1", "shown", "", barID)
				r.waitColor(barID, "red")
				return
			}
			waitFaces(t, func() string { return "state " + r.state("p1").State },
				func() bool { return r.state("p1").Reason == "render_error" })
			r.wantState("p1", "hidden", "render_error")
			r.waitColor(barID, "blue")
			r.stays(barID, "blue")
			// Values do not bring it back, the next Put does.
			if err := r.e.FaceValues("p1", "a", nil); err != nil {
				t.Fatal(err)
			}
			r.e.syncFaces(r.now())
			r.wantState("p1", "hidden", "render_error")
			ok := []time.Duration{quick}
			script.Store(&ok)
			r.advance(10 * time.Second) // the pause of the brake
			r.put("p1", faceSpec("a"))
			r.wantState("p1", "shown", "", barID)
			r.waitColor(barID, "red")
		})
	}
	t.Run("source cannot be built", func(t *testing.T) {
		old := newFaceRenderer
		newFaceRenderer = func(lcd.Layout) (*lcd.Renderer, error) { return nil, errors.New("no renderer") }
		t.Cleanup(func() { newFaceRenderer = old })
		r := newFaceRig(t)
		r.put("p1", faceSpec("a"))
		r.allow("p1")
		waitFaces(t, func() string { return "state " + r.state("p1").State },
			func() bool { return r.state("p1").Reason == "render_error" })
		r.wantState("p1", "hidden", "render_error")
		r.stays(barID, "blue")
	})
}

// slowSensors hold up one refresh, when told to, longer than a stuck frame.
// Nobody can read them meanwhile.
type slowSensors struct {
	metrics.Func
	hold    atomic.Bool
	holding chan struct{} // closed once the held refresh has begun
}

func (s *slowSensors) Refresh() error {
	if s.hold.CompareAndSwap(true, false) {
		close(s.holding)
		time.Sleep(faceStuckFrame + 500*time.Millisecond)
	}
	return nil
}

func (s *slowSensors) Get(string) (metrics.Reading, bool) {
	return metrics.Reading{Value: 1}, true
}

// Waiting for the sensors is not the face's drawing: it must not be braked.
func TestSlowSensorsDoNotBrakeAFace(t *testing.T) {
	p := &slowSensors{holding: make(chan struct{})}
	var r *faceRig
	var once sync.Once
	old := newFaceRenderer
	// The source is built inside the frame, right before it reads the sensors: a
	// refresh that begins here holds up that frame, however busy the machine is.
	newFaceRenderer = func(l lcd.Layout) (*lcd.Renderer, error) {
		once.Do(func() {
			p.hold.Store(true)
			go func() { _ = r.e.prov.Refresh() }()
			<-p.holding
		})
		return old(l)
	}
	t.Cleanup(func() { newFaceRenderer = old }) // after the engine has stopped
	r = newFaceRig(t)
	r.e.prov.Swap(p)
	s := faceSpec("a")
	s.Bar.Widgets = append(s.Bar.Widgets, lcd.Widget{Type: "value", X: 0, Y: 100, W: 200, H: 100, Source: "Load/CPU Total"})
	r.allow("p1")
	began := time.Now()
	r.put("p1", s)
	// The frame is judged before it is sent, so one is enough: it is either on
	// the display or the face was braked.
	waitFaces(t, func() string { return "no frame, state " + r.state("p1").State },
		func() bool { return r.shows(barID) == "red" || r.state("p1").Reason != "" })
	r.wantState("p1", "shown", "", barID)
	if took := time.Since(began); took <= faceStuckFrame {
		t.Fatalf("the frame took %v: not held up long enough to tell", took)
	}
}

// A face that draws slowly holds up its own display only.
func TestSlowFaceHoldsNothingElseUp(t *testing.T) {
	old := faceElapsed
	stuck, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	faceElapsed = func(owner string, _ time.Time) time.Duration {
		if owner == "slow" {
			once.Do(func() { close(stuck) })
			<-release
		}
		return 0
	}
	t.Cleanup(func() { faceElapsed = old })
	r := newFaceRig(t)
	var free sync.Once
	unblock := func() { free.Do(func() { close(release) }) }
	t.Cleanup(unblock) // before the engine stops
	r.allow("slow", barID)
	r.put("slow", faceSpec("a"))
	select {
	case <-stuck:
	case <-time.After(10 * time.Second):
		t.Fatal("the slow face was never drawn")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s := face.Spec{ID: "b", Name: "Example", Round: colorLayout(480, 480, "#00ff00")}
		if _, err := r.e.PutFace("fast", "x", s); err != nil {
			t.Error(err)
		}
		if err := r.e.SetFaceConsent("fast", FaceConsent{Allowed: true, Panels: []string{fanID}}); err != nil {
			t.Error(err)
		}
		r.e.Faces("")
		r.e.Panels()
		r.e.syncFaces(r.now())
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		unblock()
		t.Fatal("calls wait for the slow face")
	}
	r.waitColor(fanID, "green")
	unblock()
}

func TestFaceRespectsPowerAndSleep(t *testing.T) {
	r := newFaceRig(t)
	r.put("p1", faceSpec("a"))
	r.allow("p1")
	r.waitColor(barID, "red")

	r.e.SetPower(false)
	r.wantState("p1", "hidden", "displays_off")
	r.waitColor(barID, "black")
	r.e.syncFaces(r.now())
	r.stays(barID, "black")
	r.e.SetPower(true)
	r.waitColor(barID, "red")
	r.wantState("p1", "shown", "", barID)

	// the screen saver
	sleep := func(on bool) {
		r.e.mu.Lock()
		r.e.idleOff = on
		r.e.mu.Unlock()
		r.e.syncSleep()
	}
	sleep(true)
	r.wantState("p1", "hidden", "displays_off")
	r.waitColor(barID, "black")
	sleep(false)
	r.waitColor(barID, "red")
}

func TestIdentifyShowsOverAFace(t *testing.T) {
	r := newFaceRig(t)
	r.put("p1", faceSpec("a"))
	r.allow("p1")
	r.waitColor(barID, "red")
	if err := r.e.Identify(barID); err != nil {
		t.Fatal(err)
	}
	white := func() bool {
		img := r.picture(barID)
		// left of the number box, inside the white background
		return colorName(img.At(20, 240)) == "white"
	}
	waitFaces(t, func() string { return "no number over the face" }, white)
}

func TestFaceValuesReachTheDisplay(t *testing.T) {
	var builds atomic.Int64
	old := newFaceRenderer
	newFaceRenderer = func(l lcd.Layout) (*lcd.Renderer, error) { builds.Add(1); return old(l) }
	t.Cleanup(func() { newFaceRenderer = old })
	r := newFaceRig(t)
	s := faceSpec("a")
	s.Bar.Widgets = []lcd.Widget{{Type: "text", X: 0, Y: 0, W: 1920, H: 480, Text: "--", Source: "Face/mode", Size: 300, Color: "#ffffff"}}
	r.allow("p1")
	r.put("p1", s)
	r.waitColorSomewhere(barID, "red")
	before := r.e.Preview(barID)
	if err := r.e.FaceValues("p1", "a", []face.Value{{ID: "mode", Text: "RACE"}}); err != nil {
		t.Fatal(err)
	}
	waitFaces(t, func() string { return "the value never showed" }, func() bool { return !bytes.Equal(before, r.e.Preview(barID)) })
	if n := builds.Load(); n != 1 {
		t.Fatalf("source built %d times, values must not rebuild it", n)
	}
	r.advance(2 * time.Second)
	r.put("p1", s)
	waitFaces(t, func() string { return "a new Put must rebuild the source" }, func() bool { return builds.Load() == 2 })
}

// waitColorSomewhere looks at a corner, for layouts with text in the middle.
func (r *faceRig) waitColorSomewhere(id, want string) {
	r.t.Helper()
	waitFaces(r.t, func() string { return id + " never showed " + want }, func() bool {
		img := r.picture(id)
		return img != nil && colorName(img.At(8, 8)) == want
	})
}

func TestFaceBackgroundAndUprightBar(t *testing.T) {
	r := newFaceRig(t)
	s := faceSpec("a")
	s.Background = solidImage(image.Rect(0, 0, 960, 240), color.RGBA{255, 0, 255, 255})
	r.put("p1", s)
	r.allow("p1")
	r.waitColor(barID, "magenta") // scaled up and not dimmed
	if got := colorName(r.picture(barID).At(1900, 460)); got != "magenta" {
		t.Fatalf("background not scaled to the display: %s in the corner", got)
	}

	c := r.e.cfgOf(barID)
	c.Rotation = 90
	if err := r.e.SetPanelConfig(barID, c); err != nil {
		t.Fatal(err)
	}
	waitFaces(t, func() string { return "no upright picture" }, func() bool {
		img := r.picture(barID)
		return img != nil && img.Bounds().Size() == image.Pt(480, 1920) && r.shows(barID) == "magenta"
	})
	img := r.picture(barID)
	// the layout is fitted into the middle; the picture belongs to it
	if got := colorName(img.At(240, 100)); got != "red" {
		t.Fatalf("outside the layout: %s, want its background colour", got)
	}
	if got := colorName(img.At(470, 1010)); got != "magenta" {
		t.Fatalf("inside the layout: %s", got)
	}
}

func TestHiddenByUserStaysHidden(t *testing.T) {
	r := newFaceRig(t)
	r.put("p1", faceSpec("a"))
	r.allow("p1")
	r.waitColor(barID, "red")
	if err := r.e.HideFace("p1", "a"); err != nil {
		t.Fatal(err)
	}
	r.wantState("p1", "hidden", "user")
	r.waitColor(barID, "blue")
	if err := r.e.FaceValues("p1", "a", []face.Value{{ID: "mode", Text: "x"}}); err != nil {
		t.Fatal(err)
	}
	r.advance(2 * time.Second)
	if st := r.put("p1", faceSpec("a")); st.Reason != "user" {
		t.Fatalf("after PUT of the same id: %+v", st)
	}
	r.stays(barID, "blue")
	// it ends with the face
	if err := r.e.RemoveFace("p1", "a"); err != nil {
		t.Fatal(err)
	}
	r.advance(2 * time.Second)
	r.put("p1", faceSpec("a"))
	r.waitColor(barID, "red")
}

func TestFaceErrorsPassThrough(t *testing.T) {
	r := newFaceRig(t)
	for name, err := range map[string]error{
		"values": r.e.FaceValues("p1", "a", nil),
		"remove": r.e.RemoveFace("p1", "a"),
		"hide":   r.e.HideFace("p1", "a"),
	} {
		if !errors.Is(err, face.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	r.put("p1", faceSpec("a"))
	if _, err := r.e.PutFace("p1", "x", faceSpec("a")); !errors.Is(err, face.ErrTooFast) {
		t.Errorf("second Put: %v", err)
	}
	var inv face.InvalidError
	if _, err := r.e.PutFace("p2", "x", face.Spec{ID: "a", Name: "n"}); !errors.As(err, &inv) {
		t.Errorf("no layout: %v", err)
	}
	if got := r.e.Faces(""); len(got) != 1 {
		t.Errorf("faces: %+v", got)
	}
}

// Values of a face are seen by its own layout only, never by the sensor list or
// the cooling.
func TestFaceValuesStayOutOfSensors(t *testing.T) {
	r := newFaceRig(t)
	// The made-up sensors of the demo answer to any name; these answer like
	// real ones, to what they have.
	r.e.prov.Swap(&metrics.Func{Fn: func() []metrics.Reading {
		return []metrics.Reading{{Key: "/cpu/load", Path: "CPU/Load/CPU Total", Value: 12, Unit: "%"}}
	}})
	const curve = `{"curves":[{"id":"c","name":"C","sources":["Face/real_fps"],"points":[[20,60],[40,80]],"rise_after":1,"fall_after":1}],
 "outputs":[{"id":"port1-fan1","name":"F","curve":"c","step_up":100,"step_down":100,"safe_duty":80}]}`
	if err := os.WriteFile(filepath.Join(r.e.Store.Dir, coolingFile), []byte(curve), 0o600); err != nil {
		t.Fatal(err)
	}
	r.put("p1", faceSpec("a"))
	r.allow("p1")
	if err := r.e.FaceValues("p1", "a", []face.Value{{ID: "real_fps", Num: 30, Unit: "°C"}}); err != nil {
		t.Fatal(err)
	}
	r.waitColor(barID, "red")
	if got, ok := r.e.faceManager().Provider("p1", "a", r.e.prov).Get("Face/real_fps"); !ok || got.Value != 30 {
		t.Fatalf("the face does not see its own value: %+v %v", got, ok)
	}
	if err := r.e.prov.Refresh(); err != nil {
		t.Fatal(err)
	}
	for _, rd := range r.e.prov.All() {
		if strings.HasPrefix(rd.Key, "Face/") || strings.HasPrefix(rd.Path, "Face/") {
			t.Fatalf("face value among the sensors: %+v", rd)
		}
	}
	if rd, ok := r.e.prov.Get("Face/real_fps"); ok {
		t.Fatalf("the sensors answer for a face value: %+v", rd)
	}
	if _, ok := metrics.Eval(r.e.prov, "Face/real_fps"); ok {
		t.Fatal("face value found outside the face")
	}
	r.e.startCooling()
	ctrl := r.e.coolingSnapshot().ctrl
	if ctrl == nil {
		t.Fatalf("no preview control: %+v", r.e.CoolingView())
	}
	ctrl.Tick()
	if o := outputByID(r.e.CoolingView(), "port1-fan1"); !o.SensorLost || o.Temp != nil {
		t.Fatalf("a curve on a face value must count as a missing sensor: %+v", o)
	}
}

func TestFaceConsents(t *testing.T) {
	r := newFaceRig(t)
	e := r.e
	long := strings.Repeat("ä", 70)
	for name, tc := range map[string]struct {
		owner string
		c     FaceConsent
	}{
		"no owner":        {"", FaceConsent{}},
		"too many panels": {"p", FaceConsent{Panels: make([]string, 33)}},
		"panel too long":  {"p", FaceConsent{Panels: []string{strings.Repeat("x", 65)}}},
	} {
		var inv face.InvalidError
		if err := e.SetFaceConsent(tc.owner, tc.c); !errors.As(err, &inv) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(e.FaceConsents()) != 0 {
		t.Fatalf("refused consents stored: %v", e.FaceConsents())
	}
	panels := []string{"unplugged", strings.Repeat("ö", 64)}
	if err := e.SetFaceConsent("p1", FaceConsent{Name: long, Allowed: true, Panels: panels}); err != nil {
		t.Fatal(err)
	}
	panels[0] = "changed by the caller"
	got := e.FaceConsents()["p1"]
	if got.Name != strings.Repeat("ä", 40) || got.Panels[0] != "unplugged" || !got.Allowed {
		t.Fatalf("consent %+v", got)
	}
	got.Panels[0] = "changed by the reader"
	if e.FaceConsents()["p1"].Panels[0] != "unplugged" {
		t.Fatal("the consent is shared with the reader")
	}
	for i := len(e.FaceConsents()); i < 64; i++ {
		if err := e.SetFaceConsent("o"+strings.Repeat("x", i), FaceConsent{}); err != nil {
			t.Fatal(err)
		}
	}
	var inv face.InvalidError
	if err := e.SetFaceConsent("one-more", FaceConsent{}); !errors.As(err, &inv) {
		t.Fatalf("65th consent: %v", err)
	}
	if err := e.SetFaceConsent("p1", FaceConsent{Name: "again"}); err != nil {
		t.Fatalf("changing one of 64: %v", err)
	}
	saved, err := e.Store.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Faces) != 64 || saved.Faces["p1"].Name != "again" {
		t.Fatalf("saved %d consents, p1 %+v", len(saved.Faces), saved.Faces["p1"])
	}

	if err := e.PruneFaceConsents([]string{"p1", "unknown"}); err != nil {
		t.Fatal(err)
	}
	if saved, err = e.Store.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	if len(saved.Faces) != 1 || len(e.FaceConsents()) != 1 || saved.Faces["p1"].Name != "again" {
		t.Fatalf("after pruning: %v", saved.Faces)
	}
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	r.waitColor(barID, "red")
	if err := e.PruneFaceConsents(nil); err != nil {
		t.Fatal(err)
	}
	r.waitColor(barID, "blue")
	r.wantState("p1", "waiting_consent", "")
}

func TestFaceDisplays(t *testing.T) {
	r := newFaceRig(t)
	bar := FaceDisplay{ID: barID, Name: `Universal Screen 8.8"`, Shape: "bar", W: 1920, H: 480}
	if got := r.e.FaceDisplays("p1"); !slices.Equal(got, []FaceDisplay{bar}) {
		t.Fatalf("default: %+v", got)
	}
	r.allow("p1", barID, fanID, aioID, "unplugged")
	got := r.e.FaceDisplays("p1")
	if len(got) != 2 || got[0].ID != fanID || got[0].Shape != "round" || got[0].W != 400 || got[1] != bar {
		t.Fatalf("picked: %+v", got)
	}
	c := r.e.cfgOf(barID)
	c.Rotation = 90
	if err := r.e.SetPanelConfig(barID, c); err != nil {
		t.Fatal(err)
	}
	r.allow("p1")
	if got := r.e.FaceDisplays("p1"); len(got) != 1 || got[0].Shape != "bar" || got[0].W != 480 || got[0].H != 1920 {
		t.Fatalf("upright: %+v", got)
	}
	if err := r.e.SetFaceConsent("p1", FaceConsent{}); err != nil {
		t.Fatal(err)
	}
	if got := r.e.FaceDisplays("p1"); len(got) != 0 || got == nil {
		t.Fatalf("denied: %#v", got)
	}
}

// With layers on, a face goes out as plain pictures (which clear the overlay
// and stop a video on the device) and the layers come back afterwards.
func TestFaceLeavesLayerModeAndReturns(t *testing.T) {
	for name, background := range map[string]string{"overlay": "", "video": "media:clip.mp4"} {
		t.Run(name, func(t *testing.T) {
			if background != "" {
				fakeFFmpegPresent(t)
			}
			rig := &faceRig{t: t}
			faceSeams(t, rig)
			f := newLayerFake()
			rec := &shownFake{layerFake: f}
			w := newLayerWorker(t, f)
			w.p = rec
			id := plainDesign(t, w, false)
			if background != "" {
				seedVideo(t, w, mediaSpec(0.35))
			}
			cfg := PanelConfig{Mode: "design", Design: id, Background: background, Brightness: 50}
			w.e.mu.Lock()
			w.e.cfg.Panels[barID] = cfg
			w.e.mu.Unlock()
			w.start(w.e.ctx, cfg)
			count := func() (int, int, bool) {
				f.mu.Lock()
				defer f.mu.Unlock()
				return f.layers, f.images, f.lastBack.Video != nil
			}
			wait := func(what string, ok func(layers, images int) bool) {
				t.Helper()
				waitFaces(t, func() string {
					l, i, _ := count()
					return fmt.Sprintf("%s: layers %d images %d", what, l, i)
				}, func() bool { l, i, _ := count(); return ok(l, i) })
			}
			wait("layers", func(l, _ int) bool { return l >= 1 })
			if _, i, video := count(); i != 0 || video != (background != "") {
				t.Fatalf("before the face: images %d video %v", i, video)
			}

			if err := w.e.SetFaceConsent("p1", FaceConsent{Allowed: true}); err != nil {
				t.Fatal(err)
			}
			if _, err := w.e.PutFace("p1", "x", faceSpec("a")); err != nil {
				t.Fatal(err)
			}
			wait("face pictures", func(_, i int) bool { return i >= 1 })
			l0, i0, _ := count()
			wait("more face pictures", func(_, i int) bool { return i >= i0+3 })
			if l1, _, _ := count(); l1 != l0 {
				t.Fatalf("%d layered steps while the face is shown", l1-l0)
			}
			if got := rec.color(); got != "red" {
				t.Fatalf("the display got %s, want the face", got)
			}

			if err := w.e.RemoveFace("p1", "a"); err != nil {
				t.Fatal(err)
			}
			wait("layers again", func(l, _ int) bool { return l >= l0+1 })
			_, i1, video := count()
			if video != (background != "") {
				t.Fatalf("video after the face: %v", video)
			}
			time.Sleep(600 * time.Millisecond)
			if _, i2, _ := count(); i2 != i1 {
				t.Fatal("plain pictures after the face is gone")
			}
		})
	}
}

// Switching the display area off ends the faces: none comes back by itself
// when it is switched on again, and none is taken while it is off.
func TestFaceEndsWithTheDisplayArea(t *testing.T) {
	r := newFaceRig(t)
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	m := r.e.Modules()
	m.Display = false
	if err := r.e.SetModules(m); err != nil {
		t.Fatal(err)
	}
	if fs := r.e.Faces(""); len(fs) != 0 {
		t.Fatalf("faces stay: %+v", fs)
	}
	r.advance(2 * time.Second)
	if _, err := r.e.PutFace("p1", "p1", faceSpec("a")); !errors.Is(err, ErrDisplayOff) {
		t.Fatalf("put while off: %v", err)
	}
	m.Display = true
	if err := r.e.SetModules(m); err != nil {
		t.Fatal(err)
	}
	if fs := r.e.Faces(""); len(fs) != 0 {
		t.Fatalf("faces came back: %+v", fs)
	}
	r.put("p1", faceSpec("a"))
}

// A face that names a process that is not there is refused, and takes nothing
// away.
func TestFaceNeedsARunningProcess(t *testing.T) {
	r := newFaceRig(t)
	r.put("p1", faceSpec("a"))
	r.advance(2 * time.Second)
	r.deadPID.Store(4711)
	s := faceSpec("b")
	s.PID = 4711
	_, err := r.e.PutFace("p1", "p1", s)
	var bad face.InvalidError
	if !errors.As(err, &bad) || bad.Field != "pid" {
		t.Fatalf("put: %v", err)
	}
	if fs := r.e.Faces("p1"); len(fs) != 1 || fs[0].ID != "a" {
		t.Fatalf("faces: %+v", fs)
	}
}

// Every built-in design, brought to the sizes of a face as the app does it, is
// within the limits for faces.
func TestBuiltinDesignsAreAcceptedAsFaces(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	for id := range builtinDesigns() {
		for _, sz := range []image.Point{{1920, 480}, {480, 480}} {
			l, err := s.DesignFor(id, sz)
			if err != nil {
				t.Fatal(err)
			}
			fit := l.FitTo(sz.X, sz.Y)
			spec := face.Spec{ID: "a", Name: "a", Bar: &fit}
			if sz.X == sz.Y {
				spec.Bar, spec.Round = nil, &fit
			}
			if _, err := face.New(time.Now).Put("p", spec); err != nil {
				t.Errorf("%s at %dx%d: %v", id, sz.X, sz.Y, err)
			}
		}
	}
}
