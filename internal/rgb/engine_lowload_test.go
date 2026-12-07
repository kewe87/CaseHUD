package leds_test

import (
	"context"
	"testing"
	"time"

	leds "github.com/kewe87/casehud/internal/rgb"
	"github.com/kewe87/casehud/internal/rgb/backend/fake"
)

// holdDev is a fake device that keeps its colors during a game.
type holdDev struct{ *fake.Device }

func (holdDev) HoldInLowLoad() bool { return true }

type devBackend struct{ devs []leds.Device }

func (devBackend) Name() string                                      { return "lowload" }
func (b devBackend) Discover(context.Context) ([]leds.Device, error) { return b.devs, nil }

func lowLoadDev(id string) *fake.Device {
	return &fake.Device{DeviceID: id, DeviceName: id, ZoneList: []leds.Zone{{ID: "z", Count: 4, Max: 4, Order: "RGB"}}}
}

// The game mode lowers the frame rate and a device that holds its colors gets
// no frames until something really changes.
func TestLowLoadRateAndHold(t *testing.T) {
	fast, held := lowLoadDev("fake:fast"), lowLoadDev("fake:held")
	cfg := leds.DefaultConfig()
	cfg.FPS = 100
	cfg.Effect = "rainbow"
	e := leds.New(cfg, leds.Options{Backends: []leds.Backend{devBackend{[]leds.Device{fast, holdDev{held}}}}, ProcessRunning: noProcs})
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Stop() })
	waitFrames(t, fast, 20)
	waitFrames(t, held, 20)

	e.SetLowLoad(true)
	time.Sleep(100 * time.Millisecond) // the new rate takes over
	f0, h0 := fast.Frames(), held.Frames()
	time.Sleep(time.Second)
	df, dh := fast.Frames()-f0, held.Frames()-h0
	if df < 5 || df > leds.LowFPS+4 {
		t.Fatalf("%d frames in a second, want about %d at most", df, leds.LowFPS)
	}
	if dh > 1 {
		t.Fatalf("held device got %d frames during the game", dh)
	}

	// A real change reaches the device once.
	h1 := held.Frames()
	e.SetBrightness(40)
	waitFor(t, "frame after the change", func() bool { return held.Frames() > h1 })
	time.Sleep(300 * time.Millisecond)
	if n := held.Frames() - h1; n != 1 {
		t.Fatalf("%d frames for one change, want 1", n)
	}

	// Back to normal: full rate again, for both.
	e.SetLowLoad(false)
	time.Sleep(100 * time.Millisecond)
	f0, h0 = fast.Frames(), held.Frames()
	time.Sleep(500 * time.Millisecond)
	if fast.Frames()-f0 < 3*leds.LowFPS/2 || held.Frames()-h0 < 3*leds.LowFPS/2 {
		t.Fatalf("rate after the game: %d and %d frames in 0.5 s", fast.Frames()-f0, held.Frames()-h0)
	}
}
