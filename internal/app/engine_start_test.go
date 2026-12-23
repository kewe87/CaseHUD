package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// Start sets up its state before it starts anything that looks at it. The
// gaming check is the earliest reader, so this one looks, without a lock, at
// what Start writes: with -race a write after the start of a goroutine fails
// the test. Without -race it only checks that the migration still happens.
func TestStartSetsTheStateUpBeforeAnythingRuns(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if err := s.SaveConfig(Config{
		Panels:   map[string]PanelConfig{"x": {Tiles: []Tile{{Design: "../bad", Mode: "design"}}}},
		Rotation: RotationConfig{PauseGaming: true},
	}); err != nil {
		t.Fatal(err)
	}
	var looked atomic.Int64
	e := &Engine{Store: s} // not a demo: only then the service is told about games
	e.gamingFn = func(time.Time) GamingStatus {
		// Only what nothing writes again once Start has set it up.
		_, _, _ = e.rot.skip, e.awWake, e.aw.status != nil
		_, _ = e.cfg.GamingMigrated, e.cfg.Rotation.PauseGaming
		_ = e.cfg.Panels["x"].Tiles[0].Mode
		looked.Add(1)
		return GamingStatus{}
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()
	// The rotation asks as well, so two calls mean that both have looked.
	waitFaces(t, func() string { return "the state was never looked at" },
		func() bool { return looked.Load() >= 2 })
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.cfg.GamingMigrated || e.cfg.Panels["x"].Tiles[0].Mode != "off" {
		t.Errorf("configuration not cleaned: %+v", e.cfg)
	}
}
