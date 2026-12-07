package app

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/kewe87/casehud/internal/rgb/backend/enram"
)

// While a game runs, the sensor service reads memory, power supply and drives
// less often. It learns of the game from CaseHUD over its cooling pipe, which
// admits only the installed CaseHUD programs. The notice is a lease: the service
// lets it lapse after 60 s, so it is repeated while the game runs and nothing is
// sent otherwise. If CaseHUD ends or hangs, the service is back to normal rates.
const gamingNoticeEvery = 10 * time.Second

// gamingLine is the connection that carries the notice.
type gamingLine interface {
	Notice(active bool) error
}

type serviceGamingLine struct{ *enram.PipeTransport }

func (l serviceGamingLine) Notice(active bool) error {
	req, err := json.Marshal(struct {
		V      int    `json:"v"`
		Type   string `json:"type"`
		Active bool   `json:"active"`
	}{1, "gaming", active})
	if err != nil {
		return err
	}
	return l.Repeatable(req)
}

// openGamingLine connects to the service on first use (tests replace it). It is
// a line of its own, so that a closed line never disturbs the pump.
var openGamingLine = func() gamingLine {
	return serviceGamingLine{enram.NewPipeTransport(coolingPipe)}
}

// notifyGaming sends the notice while gaming() is true, and once that it ended.
// A failing line is logged once; the notice is not needed for any function.
func notifyGaming(ctx context.Context, gaming func(time.Time) bool, now func() time.Time, every time.Duration, line gamingLine) {
	t := time.NewTicker(every)
	defer t.Stop()
	sent, failed := false, false
	for {
		want := gaming(now())
		if want || sent {
			if err := line.Notice(want); err != nil {
				if !failed {
					log.Printf("sensors: the service was not told about the game: %v", err)
					failed = true
				}
			} else {
				failed = false
				sent = want
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (e *Engine) watchSensorGaming(ctx context.Context) {
	if e.Demo {
		return
	}
	gaming := func(now time.Time) bool {
		if e.gamingFn != nil {
			return e.gamingFn(now).Active
		}
		return e.Gaming(now).Active
	}
	notifyGaming(ctx, gaming, e.Clock, gamingNoticeEvery, openGamingLine())
}
