package face

import (
	"strings"
	"testing"

	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

// swing reads the largest allowed number, with the sign changing at every read:
// the longest text and the most jagged curve.
type swing struct{ n int }

func (s *swing) Refresh() error         { return nil }
func (s *swing) All() []metrics.Reading { return nil }
func (s *swing) Get(source string) (metrics.Reading, bool) {
	s.n++
	return metrics.Reading{Key: source, Path: source, Value: float64(1-s.n%2*2) * 1e12}, true
}

// BenchmarkWorstFace draws one frame of the dearest face of each widget type
// that the checks let through: 64 widgets that together use the area limit, in
// wide, square and 1 px shapes, with every costly field at its maximum. It is a
// benchmark, so a plain "go test" does not run it:
//
//	go test -run ^$ -bench WorstFace -benchtime 3x ./internal/face
func BenchmarkWorstFace(b *testing.B) {
	wide := strings.Repeat("W", maxText)
	clock := strings.Repeat("Monday January ", 5)[:maxText]
	kinds := []string{"pump", "fan", "flow", "temp", "chip", "power", "fps", "clock"}

	full := lcd.Widget{Source: "a", SubSource: "b", Label: wide, Unit: wide, SubUnit: wide,
		Min: -maxNumber, Max: maxNumber, Warn: 1, Crit: 2, Decimals: maxDecimals, SubDecimals: maxDecimals,
		Smooth: true, Glow: true}
	with := func(f func(*lcd.Widget)) lcd.Widget {
		w := full
		f(&w)
		return w
	}
	types := []struct {
		name string
		w    lcd.Widget
	}{
		{"gauge-segments", with(func(w *lcd.Widget) { w.Type, w.Ticks, w.Segments, w.Thickness = "gauge", 100, 100, maxThickness })},
		{"gauge-ring", with(func(w *lcd.Widget) { w.Type, w.Ticks, w.Thickness = "gauge", 100, maxThickness })},
		{"bar", with(func(w *lcd.Widget) { w.Type, w.Segments = "bar", 100 })},
		{"value", with(func(w *lcd.Widget) { w.Type = "value" })},
		{"value-center", with(func(w *lcd.Widget) { w.Type, w.Align = "value", "center" })},
		// the largest type that 64 uniform cells may share
		{"value-uniform", with(func(w *lcd.Widget) {
			w.Type, w.Align, w.Uniform, w.Size, w.ValueSize = "value", "center", true, 22, 22
		})},
		{"text", lcd.Widget{Type: "text", Text: wide}},
		{"clock", lcd.Widget{Type: "clock", Text: clock}},
		{"icon-clean", lcd.Widget{Type: "icon", Style: "clean", Source: "a"}},
		{"icon-neon", lcd.Widget{Type: "icon", Style: "neon", Source: "a"}},
		{"icon-retro", lcd.Widget{Type: "icon", Style: "retro", Source: "a"}},
		{"icon-cyberpunk", lcd.Widget{Type: "icon", Style: "cyberpunk", Source: "a"}},
		{"graph", with(func(w *lcd.Widget) { w.Type = "graph" })},
	}
	shapes := []struct {
		name string
		w, h int
	}{{"120x480", 120, 480}, {"240x240", 240, 240}, {"1x480", 1, 480}}

	for _, t := range types {
		for _, s := range shapes {
			var ws []lcd.Widget
			for i := range maxWidgets {
				w := t.w
				// layers of the shape side by side, four times over the canvas
				perRow := barWidth / s.w
				w.X, w.Y = i%min(perRow, 16)*s.w, i/min(perRow, 16)%(barHeight/s.h)*s.h
				w.W, w.H = s.w, s.h
				if w.Type == "text" {
					w.Size = float64(min(maxFontSize, maxSizePerHeight*s.h))
				}
				if w.Type == "icon" {
					w.Icon = kinds[i%len(kinds)]
				}
				ws = append(ws, w)
			}
			b.Run(t.name+"/"+s.name, func(b *testing.B) { benchFace(b, ws) })
		}
	}

	// few uniform cells with type as large as the area limit lets it be
	for name, f := range map[string]func(*lcd.Widget){
		"value-uniform-one-number": func(w *lcd.Widget) { w.ValueSize, w.Size = maxFontSize, 1 },
		"value-uniform-one-label":  func(w *lcd.Widget) { w.ValueSize, w.Size, w.Label = 1, 309, wide },
	} {
		w := lcd.Widget{Type: "value", Align: "center", Uniform: true, W: 1, H: 480, Source: "a", Decimals: maxDecimals}
		f(&w)
		b.Run(name, func(b *testing.B) { benchFace(b, []lcd.Widget{w}) })
	}

	// value cells with all three inline icons
	var ws []lcd.Widget
	for i := range maxWidgets / 4 {
		ws = append(ws, with(func(w *lcd.Widget) {
			w.Type, w.Align, w.X, w.W, w.H = "value", "center", i*120, 120, 480
		}))
		for j, target := range []string{"main", "sub", "label"} {
			ws = append(ws, lcd.Widget{Type: "icon", Icon: kinds[(i+j)%len(kinds)], Style: "neon", Inline: target, Source: "a"})
		}
	}
	b.Run("value-inline-icons", func(b *testing.B) { benchFace(b, ws) })
}

// benchFace registers ws as a face, so only what is allowed is measured, and
// draws it as the app would.
func benchFace(b *testing.B, ws []lcd.Widget) {
	m, _ := setup()
	f, err := m.Put("p1", Spec{ID: "a", Name: "Example", Bar: &lcd.Layout{
		Width: barWidth, Height: barHeight, HistorySize: maxHistory, Panel: "#10141c", Widgets: ws}})
	if err != nil {
		b.Fatal(err)
	}
	r, err := lcd.NewRenderer(*f.Bar)
	if err != nil {
		b.Fatal(err)
	}
	p := &swing{}
	for range maxHistory {
		r.Sample(p)
	}
	r.Render(p) // fonts
	for b.Loop() {
		r.Render(p)
	}
}
