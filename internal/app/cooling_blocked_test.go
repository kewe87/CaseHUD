package app

import (
	"context"
	"testing"
)

// calibrationRigWithLines is a live engine with one fan on the fake controller
// and one pump on a fake board line, both behind the gate of g.
func calibrationRigWithLines(t *testing.T, g *openGate) (*Engine, *fakePumpLine) {
	t.Helper()
	e := disclaimerEngine(t, g)
	line := useFakePumpLine(t)
	e.Demo = true // what follows a measurement must not reach a real device
	ctx, cancel := context.WithCancel(context.Background())
	e.ctx = ctx
	c := e.coolingSnapshot()
	c.ctx, c.cancel = ctx, cancel
	e.setCoolingState(c)
	t.Cleanup(func() {
		cancel()
		e.waitCooling()
	})
	_ = e.prov.Refresh()
	return e, line
}

func calibrationStarts(e *Engine) map[string]func() error {
	return map[string]func() error{
		"fan":  func() error { return e.StartCoolingMeasure("port1-fan1") },
		"all":  e.StartCoolingMeasureAll,
		"pump": func() error { return e.StartCoolingPumpMeasure("pump") },
	}
}

func TestCalibrationNamesWhyItIsBlockedAndWritesNothing(t *testing.T) {
	for reason, want := range map[string]string{
		coolingBlockedDisclaimer: "the disclaimer is not accepted yet",
		coolingBlockedProgram:    "another fan program is in charge",
		coolingBlockedCheck:      "the check for other fan programs is not possible",
	} {
		t.Run(reason, func(t *testing.T) {
			g := &openGate{dev: newFakeTL(map[string]int{"port1-fan1": 900}), reason: reason}
			e, line := calibrationRigWithLines(t, g)
			e.cooling.ctrl.Tick()
			for name, start := range calibrationStarts(e) {
				if err := start(); err == nil || err.Error() != want {
					t.Errorf("%s: %v, want %q", name, err, want)
				}
			}
			if e.coolingMeasuring() {
				t.Error("a measurement runs")
			}
			if g.opens != 0 || len(g.dev.duty) != 0 || len(g.dev.taken) != 0 || len(line.holds) != 0 {
				t.Errorf("written to: opens %d, fans %v %v, pump %v", g.opens, g.dev.duty, g.dev.taken, line.holds)
			}
		})
	}
}

// The counterpart of the test above: unblocked, the same rig does write.
func TestCalibrationStartsOnTheSameRigWhenNotBlocked(t *testing.T) {
	for _, name := range []string{"fan", "all", "pump"} {
		t.Run(name, func(t *testing.T) {
			g := &openGate{dev: newFakeTL(map[string]int{"port1-fan1": 900})}
			g.dev.rpmPerDuty = 20
			e, line := calibrationRigWithLines(t, g)
			calibrationWait(t, e)
			e.cooling.ctrl.Tick()
			fans, pump := len(g.dev.duty["port1-fan1"]), len(line.holds)
			if err := calibrationStarts(e)[name](); err != nil {
				t.Fatal(err)
			}
			waitMeasureEnd(t, e)
			if name == "pump" && len(line.holds) <= pump {
				t.Errorf("the pump was not written to: %v", line.holds)
			}
			if name != "pump" && len(g.dev.duty["port1-fan1"]) <= fans {
				t.Errorf("the fan was not written to: %v", g.dev.duty)
			}
		})
	}
}

// Nothing is sent while the disclaimer is open, but a standing pump is still
// found once the spin-up time is over.
func TestStandingPumpIsFoundWhileTheDisclaimerIsOpen(t *testing.T) {
	g := &openGate{dev: newFakeTL(map[string]int{"port1-fan1": 900}), reason: coolingBlockedDisclaimer}
	e := disclaimerEngine(t, g)
	e.prov.p.(*coolingReadings).readings[1].Value = 0
	tick := func(n int) CoolingView {
		for range n {
			e.cooling.ctrl.Tick()
		}
		return e.CoolingView()
	}
	v := tick(4)
	if v.Blocked != coolingBlockedDisclaimer || v.Outputs[1].PumpDown || v.Alarm == nil || v.Alarm.Kind != coolingBlockedDisclaimer {
		t.Fatalf("within the spin-up time: blocked %q alarm %+v pump %+v", v.Blocked, v.Alarm, v.Outputs[1])
	}
	v = tick(2)
	if v.Blocked != coolingBlockedDisclaimer || !v.Outputs[1].PumpDown || v.Alarm == nil || v.Alarm.Kind != coolingAlarmPump {
		t.Fatalf("after the spin-up time: blocked %q alarm %+v pump %+v", v.Blocked, v.Alarm, v.Outputs[1])
	}
	if g.opens != 0 || len(g.dev.duty) != 0 {
		t.Fatalf("written to the controller: %d %v", g.opens, g.dev.duty)
	}
}
