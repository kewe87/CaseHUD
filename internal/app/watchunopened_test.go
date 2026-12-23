package app

import (
	"bytes"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/panel"
)

// scanResult is what the next search for displays answers.
type scanResult struct {
	panels []panel.Panel
	err    error
}

// scanEngine is a running engine whose searches answer what res holds.
func scanEngine(t *testing.T, res *scanResult) *Engine {
	t.Helper()
	e := startEngine(t, true)
	oldD, oldU := discoverPanels, unopenedDisplays
	t.Cleanup(func() { discoverPanels, unopenedDisplays = oldD, oldU })
	discoverPanels = func() ([]panel.Panel, error) { return res.panels, res.err }
	unopenedDisplays = func([]panel.Panel) []string { return nil }
	return e
}

func TestScanErrorWithOtherDisplays(t *testing.T) {
	e := scanEngine(t, &scanResult{[]panel.Panel{&startFan{key: "a"}}, errors.New("us88: busy")})
	e.Rescan()
	if n := len(e.Panels()); n != 1 {
		t.Fatalf("%d panels, want 1", n)
	}
	if got := e.ScanError(); !strings.Contains(got, "busy") {
		t.Fatalf("scan error %q", got)
	}
}

// lockedBuffer collects the log; the engine's goroutines write to it too.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) count(s string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.b.String(), s)
}

func TestScanErrorLoggedOncePerText(t *testing.T) {
	res := &scanResult{}
	e := scanEngine(t, res)
	buf := &lockedBuffer{}
	old := log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })

	scan := func(err error, want int) {
		t.Helper()
		res.err = err
		e.Rescan()
		if got := buf.count("panel discovery:"); got != want {
			t.Fatalf("after %v: %d log lines, want %d", err, got, want)
		}
	}
	busy := errors.New("us88: busy")
	scan(busy, 1)
	scan(busy, 1)
	scan(busy, 1)
	scan(errors.New("us88: gone"), 2)
	scan(nil, 2)
	scan(errors.New("us88: gone"), 3)
}

// A rescan reopens every display, so a partial error must not cause one.
func TestPartialScanErrorDoesNotTriggerRescan(t *testing.T) {
	res := &scanResult{[]panel.Panel{&startFan{key: "a"}}, errors.New("us88: busy")}
	e := scanEngine(t, res)

	rescans := func() int {
		n := 0
		w := &watcher{
			fingerprint: func() (string, error) { return "device", nil },
			failingFor:  func() time.Time { return time.Time{} },
			scanFailed:  e.scanBroken,
			rescan:      func() { n++ },
		}
		now := time.Now()
		for i := 0; i < 4; i++ {
			w.step(now.Add(time.Duration(i) * watchPoll))
		}
		return n
	}

	e.Rescan()
	if e.ScanError() == "" {
		t.Fatal("partial error not kept")
	}
	if n := rescans(); n != 0 {
		t.Fatalf("partial error caused %d rescans", n)
	}

	res.panels = nil // nothing found and an error: as before, try again
	e.Rescan()
	if n := rescans(); n == 0 {
		t.Fatal("failed discovery no longer causes a rescan")
	}
}

func TestDisplayUnopenedUsesEnumerateSeam(t *testing.T) {
	old := unopenedDisplays
	defer func() { unopenedDisplays = old }()
	var got int
	var res []string
	unopenedDisplays = func(open []panel.Panel) []string { got = len(open); return res }

	e := &Engine{Store: &Store{Dir: t.TempDir()}}
	e.Demo = true
	if e.displayUnopened() {
		t.Fatal("demo mode must not look at devices")
	}
	e.Demo = false
	e.cfg.Disclaimer.Version = 0
	if e.displayUnopened() {
		t.Fatal("disclaimer gate ignored")
	}
	e.cfg.Disclaimer.Version = DisclaimerVersion
	if e.displayUnopened() {
		t.Fatal("nothing unopened but reported")
	}
	res = []string{`\?\usb#vid_1cbe&pid_a088`}
	if !e.displayUnopened() || got != 0 {
		t.Fatalf("unopened display not reported (open=%d)", got)
	}
	e.rescanMu.Lock() // a rescan is running: stay quiet, never queue a second one
	if e.displayUnopened() {
		t.Fatal("reported during a rescan")
	}
	e.rescanMu.Unlock()
}
