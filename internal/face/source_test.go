package face

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

// sensors is a PC with n sensors whose names look like real ones.
func sensors(n int) *metrics.Func {
	rs := make([]metrics.Reading, n)
	for i := range rs {
		rs[i] = metrics.Reading{Key: fmt.Sprintf("/board/%d/temperature/%d", i/40, i%40),
			Path: fmt.Sprintf("Example Mainboard %d/Example Super IO Chip/Temperatures/Temperature #%d", i/40, i), Value: float64(i)}
	}
	p := &metrics.Func{Fn: func() []metrics.Reading { return rs }}
	_ = p.Refresh()
	return p
}

func TestSourcesAreLimited(t *testing.T) {
	alts := func(n int) string { return strings.Repeat("a|", n-1) + "a" }
	for name, tc := range map[string]struct {
		source string
		ok     bool
	}{
		"empty":                     {"", true},
		"8 alternatives":            {alts(8), true},
		"9 alternatives":            {alts(9), false},
		"empty alternatives count":  {strings.Repeat("|", 8), false},
		"4 terms":                   {"a + b - c + d", true},
		"5 terms":                   {"a + b - c + d - e", false},
		"4 terms of 8 alternatives": {strings.Join([]string{alts(8), alts(8), alts(8), alts(8)}, " + "), true},
		"9 alternatives in a term":  {"a + " + alts(9), false},
		"any space around a sign":   {"a\t+  b\n- c + d + e", false},
		"own value first":           {"Face/fps|FPS/Framerate", true},
		// Signs inside a name are part of it.
		"brackets and slash": {"Temperatures/Core (Tctl/Tdie)", true},
		"voltage":            {"Voltages/+12V|Voltages/-12V|Voltages/+5V", true},
		"signs in a name":    {"Fans/W_PUMP+|A-B-C-D-E-F/x+y+z+u+v", true},
		"coolant":            {lcd.SourceCoolant, true},
		"pump":               {lcd.SourcePump, true},
		"coolant delta":      {lcd.SourceCoolant + " - Temperatures/Ambient", true},
	} {
		for _, field := range []string{"source", "sub_source"} {
			m, _ := setup()
			s := spec("a")
			if field == "source" {
				s.Bar.Widgets[0].Source = tc.source
			} else {
				s.Bar.Widgets[0].SubSource = tc.source
			}
			_, err := m.Put("p1", s)
			if tc.ok && err != nil {
				t.Errorf("%s as %s: %v", name, field, err)
			}
			if !tc.ok {
				wantInvalid(t, name+" as "+field, err, "layouts.bar")
			}
		}
	}
}

// BenchmarkLookups draws one frame, sampling included, of a face whose cost is
// the search for its sources among 400 real readings: 64 widgets with two
// sources each, as costly as the checks let them be. A variant that is refused
// is skipped. Run it with
//
//	go test -run ^$ -bench Lookups -benchtime 3x ./internal/face
func BenchmarkLookups(b *testing.B) {
	const n = 400
	// Found last of all: every alternative before it is searched for in vain.
	last := fmt.Sprintf("#%d", n-1)
	term := func(alts int) string { return strings.Repeat("a|", alts-1) + "Temperature " + last }
	cases := []struct{ name, source string }{
		{"one name", term(1)},
		{"4 terms of 8 alternatives", strings.Join([]string{term(8), term(8), term(8), term(8)}, " + ")},
		{"100 alternatives", strings.Repeat("a|", 99) + "a"},
	}
	for _, c := range cases {
		for _, kind := range []string{"gauge", "value", "graph"} {
			b.Run(c.name+"/"+kind, func(b *testing.B) {
				var ws []lcd.Widget
				for i := range maxWidgets {
					ws = append(ws, lcd.Widget{Type: kind, X: i % 16 * 120, Y: i / 16 * 120, W: 120, H: 120,
						Source: c.source, SubSource: c.source, Max: 100})
				}
				m, _ := setup()
				f, err := m.Put("p1", Spec{ID: "a", Name: "Example", Bar: &lcd.Layout{
					Width: barWidth, Height: barHeight, HistorySize: maxHistory, Widgets: ws}})
				if err != nil {
					b.Skip(err)
				}
				r, err := lcd.NewRenderer(*f.Bar)
				if err != nil {
					b.Fatal(err)
				}
				p := m.Provider("p1", "a", sensors(n))
				r.Frame(p) // fonts
				for b.Loop() {
					r.Sample(p)
					r.Frame(p)
				}
			})
		}
	}
}
