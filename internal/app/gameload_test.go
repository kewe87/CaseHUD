package app

import (
	"reflect"
	"testing"
	"time"
)

func TestGameWait(t *testing.T) {
	e := &Engine{}
	if got := e.gameWait(33 * time.Millisecond); got != 33*time.Millisecond {
		t.Fatalf("no game: wait %v changed", got)
	}
	e.gameLoad.Store(true)
	if got := e.gameWait(33 * time.Millisecond); got != gameFrameWait {
		t.Fatalf("game: wait %v, want %v", got, gameFrameWait)
	}
	if got := e.gameWait(time.Second); got != time.Second {
		t.Fatalf("game: a long wait %v must stay", got)
	}
}

// The automation loop turns the game mode on and off with Gaming; it reaches the
// lighting engine and leaves the cooling alone.
func TestGameLoadFollowsGaming(t *testing.T) {
	e, f := autoEngine(t)
	_ = e.Acknowledge("lighting")
	on := true
	if _, err := e.PatchLighting(LightingPatch{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	eng := e.light.engPtr.Load()
	if eng == nil {
		t.Fatal("no lighting engine")
	}
	coolBefore, revBefore := e.CoolingConfigDoc(), e.CoolingRevision()
	cfgBefore := e.Settings()

	f.set(true, "x")
	e.automate(f.advance(time.Second))
	if !e.GameLoad() {
		t.Fatal("game mode is off while a game runs")
	}
	if got := e.gameWait(time.Millisecond); got != gameFrameWait {
		t.Fatalf("display wait %v in the game", got)
	}
	if !eng.LowLoad() {
		t.Fatal("lighting engine is not in the low-load mode")
	}

	f.set(false, "")
	e.automate(f.advance(time.Second))
	if e.GameLoad() || eng.LowLoad() || e.gameWait(time.Millisecond) != time.Millisecond {
		t.Fatal("game mode stays on after the game")
	}

	if !reflect.DeepEqual(coolBefore, e.CoolingConfigDoc()) || revBefore != e.CoolingRevision() || !reflect.DeepEqual(cfgBefore, e.Settings()) {
		t.Fatal("the game mode changed the cooling or the settings")
	}
}

// A lighting engine that starts during a game starts in the game mode.
func TestGameLoadReachesNewLightEngine(t *testing.T) {
	e, f := autoEngine(t)
	f.set(true, "x")
	e.automate(f.advance(time.Second))
	_ = e.Acknowledge("lighting")
	on := true
	if _, err := e.PatchLighting(LightingPatch{Enabled: &on}); err != nil {
		t.Fatal(err)
	}
	if eng := e.light.engPtr.Load(); eng == nil || !eng.LowLoad() {
		t.Fatal("new lighting engine does not know about the game")
	}
}
