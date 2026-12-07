package app

import "time"

// gameFrameWait is the longest rate of the displays while a game runs: four
// pictures a second at most. Clock seconds get coarse and animations jerk,
// the picture never goes out of date by more than a quarter of a second.
// The picture content is unchanged; a display only gets fewer frames.
const gameFrameWait = 250 * time.Millisecond

// setGameLoad tells the parts that cost CPU time whether a game runs. It
// follows Gaming and changes nothing else: the cooling is not touched, no
// device is written because of the switch, and the displays and lights return
// to their normal rate by themselves (the display workers pick it up with
// their next frame, at most gameFrameWait later).
func (e *Engine) setGameLoad(on bool) {
	if e.gameLoad.Swap(on) == on {
		return
	}
	if eng := e.light.engPtr.Load(); eng != nil {
		eng.SetLowLoad(on)
	}
}

// GameLoad reports whether the engine runs in the lowered-load game mode.
func (e *Engine) GameLoad() bool { return e.gameLoad.Load() }

// gameWait is the time a display waits for its next frame: wait, but at least
// gameFrameWait while a game runs.
func (e *Engine) gameWait(wait time.Duration) time.Duration {
	if e.gameLoad.Load() {
		return max(wait, gameFrameWait)
	}
	return wait
}
