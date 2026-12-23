package app

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

// boomSensors panics while asked for Test/Boom, as a fault in drawing would.
type boomSensors struct {
	metrics.Func
	armed atomic.Bool
}

func (s *boomSensors) Get(source string) (metrics.Reading, bool) {
	if source != "Test/Boom" {
		return metrics.Reading{}, false
	}
	if s.armed.Load() {
		panic("boom in drawing")
	}
	return metrics.Reading{Value: 1}, true
}

type lockedLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) lines(part string) (out []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range strings.Split(l.b.String(), "\n") {
		if strings.Contains(s, part) {
			out = append(out, s)
		}
	}
	return out
}

func captureLog(t *testing.T) *lockedLog {
	t.Helper()
	l := &lockedLog{}
	old := log.Writer()
	log.SetOutput(l)
	t.Cleanup(func() { log.SetOutput(old) })
	return l
}

// survived checks what follows a face that failed: the normal content, the
// state, and a worker and locks that still work.
func survived(r *faceRig) {
	r.t.Helper()
	waitFaces(r.t, func() string { return "state " + r.state("p1").State },
		func() bool { return r.state("p1").Reason == "render_error" })
	r.wantState("p1", "hidden", "render_error")
	r.waitColor(barID, "blue")
	r.normal(barID, "yellow.png")
	r.waitColor(barID, "yellow")
	r.e.prov.Swap(&metrics.Func{}) // waits for every reader of the sensors
}

func TestFacePanicWhileBuildingIsSurvived(t *testing.T) {
	old := newFaceRenderer
	var armed atomic.Bool
	armed.Store(true)
	newFaceRenderer = func(l lcd.Layout) (*lcd.Renderer, error) {
		if armed.Load() {
			panic("boom in building")
		}
		return old(l)
	}
	t.Cleanup(func() { newFaceRenderer = old })
	lg := captureLog(t)
	r := newFaceRig(t)
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	survived(r)
	if got := lg.lines("boom in building"); len(got) != 1 {
		t.Fatalf("log lines %q, want one", got)
	}
	armed.Store(false)
	r.advance(2 * time.Second)
	r.put("p1", faceSpec("a"))
	r.wantState("p1", "shown", "", barID)
	r.waitColor(barID, "red")
}

func TestFacePanicWhileDrawingIsSurvived(t *testing.T) {
	lg := captureLog(t)
	r := newFaceRig(t)
	p := &boomSensors{}
	p.armed.Store(true)
	r.e.prov.Swap(p)
	s := faceSpec("secretid")
	s.Name = "Example"
	s.Round = colorLayout(480, 480, "#00ff00")
	for _, l := range []*lcd.Layout{s.Bar, s.Round} {
		l.Widgets = append(l.Widgets, lcd.Widget{Type: "value", X: 0, Y: 100, W: 200, H: 100, Source: "Test/Boom", Label: "private label"})
	}
	r.allow("p1", barID, fanID)
	r.put("p1", s) // two workers draw it
	survived(r)
	r.waitColor(fanID, "blue")
	got := lg.lines("boom in drawing")
	if len(got) != 1 {
		t.Fatalf("log lines %q, want one per Rev", got)
	}
	// The face id and the program, and where it panicked.
	for _, want := range []string{"secretid", "p1", "app.(*boomSensors).Get:", " <- "} {
		if !strings.Contains(got[0], want) {
			t.Errorf("log line %q lacks %q", got[0], want)
		}
	}
	// The name of a face is text of the program.
	if strings.Contains(got[0], "Example") || strings.Contains(got[0], "private label") || strings.Contains(got[0], "Test/Boom") {
		t.Errorf("log line has content of the face: %q", got[0])
	}
	again := &boomSensors{}
	r.e.prov.Swap(again)
	r.advance(2 * time.Second)
	r.put("p1", s)
	r.wantState("p1", "shown", "", fanID, barID)
	r.waitColor(barID, "red")
	r.waitColor(fanID, "green")
}

// The faces ask for the alarm twice a second: that must neither read a file
// (there is no Store here) nor list devices, in the one state that would.
func TestFaceAlarmCheckIsCheap(t *testing.T) {
	var listed atomic.Int64
	old := coolingDevicePresent
	coolingDevicePresent = func() bool { listed.Add(1); return false }
	t.Cleanup(func() { coolingDevicePresent = old })
	e := &Engine{}
	e.setCoolingState(coolingState{errMsg: "unusable", configured: true})
	if !faceAlarm(e) {
		t.Error("an unusable cooling config must hide faces")
	}
	if n := listed.Load(); n != 0 {
		t.Errorf("devices listed %d times", n)
	}
}

// A late frame of an older face must not lift the brake of a newer one.
func TestOldFrameKeepsTheBrake(t *testing.T) {
	e := &Engine{}
	e.faceManager()
	e.breakFace("p1", 5, 0)
	e.breakFace("p1", 3, 0)
	if !e.faceBroken("p1", 5) {
		t.Fatal("the newer face is no longer braked")
	}
}

func TestOnlyRealCoolingTroubleHidesFaces(t *testing.T) {
	r := newFaceRig(t)
	r.real.Store(true)
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	r.waitColor(barID, "red")

	// Running on the safety copy of cooling.json is a note, not trouble.
	r.e.crash.mu.Lock()
	r.e.crash.restored, r.e.crash.kept = true, "cooling.json.broken"
	r.e.crash.mu.Unlock()
	if a := r.e.CoolingView().Alarm; a == nil || a.Kind != coolingAlarmConfigCopy {
		t.Fatalf("premise: alarm %+v", a)
	}
	r.e.syncFaces(r.now())
	r.wantState("p1", "shown", "", barID)
	r.stays(barID, "red")

	// Anything else takes the face away, by the ticker alone.
	start := time.Now()
	r.e.setCoolingState(coolingState{errMsg: "broken", configured: true})
	r.waitColor(barID, "blue")
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Errorf("the face went after %v", d)
	}
	r.wantState("p1", "hidden", "alarm")
}
