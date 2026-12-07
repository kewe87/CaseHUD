package app

import (
	"context"
	"math"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

// noisyMock is the mock with the jitter real sensors have: every value moves a
// little at each refresh, so the displays glide to it each second.
type noisyMock struct {
	*metrics.Mock
	tick float64
}

func (n *noisyMock) Refresh() error { n.tick++; return n.Mock.Refresh() }

func (n *noisyMock) Get(src string) (metrics.Reading, bool) {
	r, ok := n.Mock.Get(src)
	if ok && r.Unit != "" {
		r.Value *= 1 + 0.3*math.Sin(n.tick*1.7+float64(len(src)))
	}
	return r, ok
}

// TestDemoLoad measures the CPU time of a demo run, with and without the game
// mode. It only runs when CASEHUD_LOAD_SECONDS is set, e.g.
//
//	CASEHUD_LOAD_SECONDS=10 go test ./internal/app -run TestDemoLoad -v -cpuprofile cpu.out
//
// CASEHUD_LOAD_GAME=1 runs it in the game mode, CASEHUD_LOAD_BG=1 puts an
// animated background on every display.
func TestDemoLoad(t *testing.T) {
	secs, _ := strconv.Atoi(os.Getenv("CASEHUD_LOAD_SECONDS"))
	if secs <= 0 {
		t.Skip("set CASEHUD_LOAD_SECONDS to measure")
	}
	f := &fakeGame{t: time.Now()}
	f.set(os.Getenv("CASEHUD_LOAD_GAME") != "", "x")
	e := &Engine{Store: &Store{Dir: t.TempDir()}, Demo: true, gamingFn: f.status}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	if err := e.Acknowledge("lighting"); err != nil {
		t.Fatal(err)
	}
	on := true
	if _, err := e.PatchLighting(LightingPatch{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	e.prov.Swap(&noisyMock{Mock: metrics.NewMock()})
	if os.Getenv("CASEHUD_LOAD_BG") != "" { // animated backgrounds, the expensive case
		for _, p := range e.Panels() {
			c := p.Config
			c.Background = lcd.BackgroundEffects[0]
			if err := e.SetPanelConfig(p.ID, c); err != nil {
				t.Fatal(err)
			}
		}
	}
	time.Sleep(3 * time.Second) // settle
	frames := func() (n uint64) {
		e.mu.Lock()
		defer e.mu.Unlock()
		for _, w := range e.workers {
			w.mu.Lock()
			n += w.lastSeq
			w.mu.Unlock()
		}
		return n
	}
	t0, c0, n0 := time.Now(), processCPU(), frames()
	time.Sleep(time.Duration(secs) * time.Second)
	wall, cpu := time.Since(t0), processCPU()-c0
	t.Logf("game=%v: %.1f %% of one core (%v CPU in %v), %.1f display frames/s in all", f.status(time.Now()).Active,
		100*float64(cpu)/float64(wall), cpu.Round(time.Millisecond), wall.Round(time.Millisecond), float64(frames()-n0)/wall.Seconds())
}
