package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// disclaimerEngine is a live control with a fan and a board pump whose gates
// both answer with g.reason.
func disclaimerEngine(t *testing.T, g *openGate) *Engine {
	t.Helper()
	e, _ := liveEngine(t, g)
	e.cooling.configured = true
	e.cooling.pumps.gate = func() (string, string) { return g.reason, g.program }
	return e
}

func apiOutput(t *testing.T, v CoolingAPI, id string) CoolingAPIOutput {
	t.Helper()
	for _, o := range v.Outputs {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("no output %s: %+v", id, v.Outputs)
	return CoolingAPIOutput{}
}

func TestCoolingAPITellsTheDisclaimer(t *testing.T) {
	g := &openGate{dev: newFakeTL(map[string]int{"port1-fan1": 900}), reason: coolingBlockedDisclaimer}
	e := disclaimerEngine(t, g)
	e.cooling.ctrl.Tick()
	v := e.CoolingAPIView()
	if v.State != CoolingStateBlocked || v.BlockedBy != "" {
		t.Fatalf("state %q blockedBy %q", v.State, v.BlockedBy)
	}
	if v.Alarm == nil || v.Alarm.Code != "disclaimer" || v.Alarm.Name != "" {
		t.Errorf("alarm %+v", v.Alarm)
	}
	for _, o := range v.Outputs {
		if o.Percent != nil {
			t.Errorf("%s: percent %d, want null", o.ID, *o.Percent)
		}
		if o.Problem != "" {
			t.Errorf("%s: problem %q", o.ID, o.Problem)
		}
	}
	if len(v.Outputs) != 2 {
		t.Fatalf("%+v", v.Outputs)
	}
}

// A standing pump is the worse news, also while the disclaimer is open.
func TestCoolingAPIStandingPumpBeatsTheDisclaimer(t *testing.T) {
	g := &openGate{dev: newFakeTL(map[string]int{"port1-fan1": 900}), reason: coolingBlockedDisclaimer}
	e := disclaimerEngine(t, g)
	e.prov.p.(*coolingReadings).readings[1].Value = 0
	for range 6 {
		e.cooling.ctrl.Tick()
	}
	v := e.CoolingAPIView()
	if v.Alarm == nil || v.Alarm.Code != "pump" {
		t.Fatalf("alarm %+v", v.Alarm)
	}
	if o := apiOutput(t, v, "pump"); o.Problem != "pump_down" {
		t.Fatalf("%+v", o)
	}
}

func TestCoolingAPIMissingDeviceIsStillLost(t *testing.T) {
	g := &openGate{openErr: errors.New("not there")}
	e := disclaimerEngine(t, g)
	e.cooling.ctrl.Tick()
	v := e.CoolingAPIView()
	if o := apiOutput(t, v, "port1-fan1"); o.Problem != "device_lost" || o.Percent == nil {
		t.Fatalf("%+v", o)
	}
	if v.Alarm == nil || v.Alarm.Code != "device" {
		t.Fatalf("alarm %+v", v.Alarm)
	}
}

func TestCoolingAPIWithAcceptedDisclaimerIsUnchanged(t *testing.T) {
	g := &openGate{dev: newFakeTL(map[string]int{"port1-fan1": 900})}
	e := disclaimerEngine(t, g)
	e.cooling.ctrl.Tick()
	v := e.CoolingAPIView()
	b, err := json.Marshal([]any{v.State, v.BlockedBy, v.Alarm, v.Outputs})
	if err != nil {
		t.Fatal(err)
	}
	const want = `["running","",null,[{"id":"port1-fan1","name":"Top","kind":"fan","rpm":900,"percent":50,"mode":"curve","unregulated":false,"calibrating":false,"unproven":false,"notReleased":false,"notMatched":false,"noSource":false,"temp":30,"problem":""},{"id":"pump","name":"Pumpe","kind":"pump","rpm":3000,"percent":70,"mode":"curve","unregulated":false,"calibrating":false,"unproven":false,"notReleased":false,"notMatched":false,"noSource":false,"temp":30,"problem":""}]]`
	if string(b) != want {
		t.Fatalf("got %s", b)
	}
}

func TestDisclaimerAlarmSaysWhatToDo(t *testing.T) {
	a := CoolingAlarm{Kind: coolingBlockedDisclaimer}
	for german, want := range map[bool]string{
		true:  "Keine Ausgabe an Lüfter. CaseHUD öffnen und den Haftungsausschluss bestätigen.",
		false: "No output to fans. Open CaseHUD and accept the disclaimer.",
	} {
		if got := a.Message(german); got != want || strings.Contains(got, "{") {
			t.Errorf("german %v: %q", german, got)
		}
	}
}
