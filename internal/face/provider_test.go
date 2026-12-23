package face

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/metrics"
)

var errRefresh = errors.New("refresh")

// base is a sensor source with one reading; it notes what it was asked for.
type base struct{ asked []string }

var fps = metrics.Reading{Key: "/fps", Path: "FPS/Framerate", Value: 60, Unit: "FPS"}

func (b *base) Refresh() error         { return errRefresh }
func (b *base) All() []metrics.Reading { return []metrics.Reading{fps} }
func (b *base) Get(source string) (metrics.Reading, bool) {
	b.asked = append(b.asked, source)
	return metrics.Match(b.All(), source)
}

func TestProvider(t *testing.T) {
	m, c := setup()
	mustPut(t, m, "p1", spec("a"))
	mustValues(t, m, "p1", "a",
		Value{ID: "real_fps", Num: 38.8, Unit: "fps"},
		Value{ID: "mode", Text: "Balanced"})
	b := &base{}
	p := m.Provider("p1", "a", b)

	if r, ok := p.Get("Face/real_fps"); !ok || r.Value != 38.8 || r.Unit != "fps" || r.Text != "" {
		t.Errorf("Face/real_fps = %+v %v", r, ok)
	}
	if r, ok := p.Get("Face/mode"); !ok || r.Text != "Balanced" {
		t.Errorf("Face/mode = %+v %v", r, ok)
	}
	for source, want := range map[string]float64{
		"Face/none|FPS/Framerate":       60,
		"Face/none | FPS/Framerate":     60,
		"FPS/Framerate|Face/real_fps":   60,
		"Face/real_fps|FPS/Framerate":   38.8,
		"Fans/Pump||Face/real_fps":      38.8,
		"Face/real_fps + FPS/Framerate": 98.8,
	} {
		if r, ok := metrics.Eval(p, source); !ok || r.Value != want {
			t.Errorf("%s = %v %v, want %v", source, r.Value, ok, want)
		}
	}
	for _, source := range []string{"Face/none", "Face/", "Face/none|Fans/Pump"} {
		if r, ok := p.Get(source); ok {
			t.Errorf("%s = %+v, want nothing", source, r)
		}
	}

	// without a Face/ alternative the whole source goes to the sensors
	b.asked = nil
	p.Get("Fans/Pump | FPS/Framerate")
	if !slices.Equal(b.asked, []string{"Fans/Pump | FPS/Framerate"}) {
		t.Errorf("sensors asked for %q", b.asked)
	}
	// Face/ alternatives never reach them
	b.asked = nil
	p.Get("Face/none|FPS/Framerate")
	if !slices.Equal(b.asked, []string{"FPS/Framerate"}) {
		t.Errorf("sensors asked for %q", b.asked)
	}

	if all := p.All(); len(all) != 1 || all[0] != fps {
		t.Errorf("All = %+v", all)
	}
	if err := p.Refresh(); !errors.Is(err, errRefresh) {
		t.Errorf("Refresh = %v", err)
	}

	c.add(5 * time.Second)
	if r, ok := p.Get("Face/real_fps"); ok {
		t.Errorf("value after the lease: %+v", r)
	}
	// the same provider must not show the values of another face
	mustPut(t, m, "p1", spec("b"))
	mustValues(t, m, "p1", "b", Value{ID: "real_fps", Num: 1})
	if r, ok := p.Get("Face/real_fps"); ok {
		t.Errorf("value of another face: %+v", r)
	}
}
