package lcd

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/metrics"
)

// faceReadings provides "Face/mode" with the text *mode and "Face/fps" as a
// plain number.
func faceReadings(mode *string) *metrics.Func {
	p := &metrics.Func{Fn: func() []metrics.Reading {
		return []metrics.Reading{
			{Key: "Face/mode", Path: "Face/mode", Text: *mode},
			{Key: "Face/fps", Path: "Face/fps", Value: 144},
		}
	}}
	p.Refresh()
	return p
}

// textRenderer draws a single text widget with the given source and fixed text.
func textRenderer(t *testing.T, source, text string) *Renderer {
	t.Helper()
	r, err := NewRenderer(Layout{
		Width: 240, Height: 80, HistorySize: 4,
		Background: "#000000", Foreground: "#ffffff",
		Widgets: []Widget{{Type: "text", W: 240, H: 80, Source: source, Text: text}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func samePixels(a, b *image.RGBA) bool { return a.Rect == b.Rect && bytes.Equal(a.Pix, b.Pix) }

func TestTextWidgetShowsSourceText(t *testing.T) {
	mode := "Balanced"
	p := faceReadings(&mode)
	want := textRenderer(t, "", "Balanced").Render(p)
	if got := textRenderer(t, "Face/mode", "–").Render(p); !samePixels(got, want) {
		t.Error("the text reading is not drawn")
	}
}

func TestTextWidgetFallsBack(t *testing.T) {
	mode := "Balanced"
	p := faceReadings(&mode)
	want := textRenderer(t, "", "–").Render(p)
	for _, src := range []string{"Face/unknown", "Face/fps"} {
		if got := textRenderer(t, src, "–").Render(p); !samePixels(got, want) {
			t.Errorf("source %q: the fixed text is not drawn", src)
		}
	}
}

// A renderer that stays on a display must show a new text in its next frame.
func TestTextWidgetFollowsTheReading(t *testing.T) {
	mode := "Balanced"
	p := faceReadings(&mode)
	first := textRenderer(t, "", "Balanced").Render(p)
	second := textRenderer(t, "", "Turbo").Render(p)
	draws := map[string]func(*Renderer) *image.RGBA{
		"Render": func(r *Renderer) *image.RGBA { return r.Render(p) },
		"Frame": func(r *Renderer) *image.RGBA {
			img, _ := r.Frame(p)
			return img
		},
	}
	for name, draw := range draws {
		mode = "Balanced"
		p.Refresh()
		r := textRenderer(t, "Face/mode", "–")
		r.SetAnimation(200 * time.Millisecond) // the panels animate
		if !samePixels(draw(r), first) {
			t.Errorf("%s: first frame does not show the first text", name)
		}
		mode = "Turbo"
		p.Refresh()
		if !samePixels(draw(r), second) {
			t.Errorf("%s: second frame does not show the new text", name)
		}
	}
}

// A text reading has no number, so there is nothing to record for graphs.
func TestTextWidgetKeepsNoHistory(t *testing.T) {
	mode := "Balanced"
	p := faceReadings(&mode)
	r := textRenderer(t, "Face/mode", "–")
	r.Sample(p)
	if h := r.hist.Get("Face/mode"); len(h) != 0 {
		t.Errorf("history = %v, want none", h)
	}
}
