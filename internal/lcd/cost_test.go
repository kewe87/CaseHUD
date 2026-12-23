package lcd

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/kewe87/casehud/internal/metrics"
)

// oddNumbers are ranges and values whose position on the scale is no number.
var oddNumbers = []struct {
	name        string
	min, max, v float64
}{
	{"range overflows", -1e308, 1e308, 1e308},
	{"NaN value", 0, 100, math.NaN()},
	{"Inf value and max", 0, math.Inf(1), math.Inf(1)},
	{"-Inf value and min", math.Inf(-1), 100, math.Inf(-1)},
	{"NaN min", math.NaN(), 100, 50},
}

func TestFractionIsAlwaysANumber(t *testing.T) {
	r, err := NewRenderer(DefaultLayout())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range oddNumbers {
		got := r.fraction(Widget{Min: c.min, Max: c.max}, c.v)
		if math.IsNaN(got) || got < 0 || got > 1 {
			t.Errorf("%s: fraction = %v", c.name, got)
		}
	}
}

// constant reads the same value from every source.
type constant float64

func (f constant) Refresh() error         { return nil }
func (f constant) All() []metrics.Reading { return nil }
func (f constant) Get(source string) (metrics.Reading, bool) {
	return metrics.Reading{Key: source, Path: source, Value: float64(f)}, true
}

// A graph, gauge or bar must draw whatever the sensors say. Without the guard
// in fraction the graph fill loops for ages: run with -timeout.
func TestWidgetsSurviveOddNumbers(t *testing.T) {
	for _, c := range oddNumbers {
		var ws []Widget
		for i, typ := range []string{"graph", "gauge", "bar", "icon"} {
			ws = append(ws, Widget{Type: typ, X: i * 120, W: 120, H: 120, Label: "A", Icon: "fan",
				Source: "a", Min: c.min, Max: c.max, Warn: 50, Crit: 90, Smooth: true, Glow: true})
		}
		// combined sources overflow to Inf, or to NaN
		ws = append(ws, Widget{Type: "graph", Y: 120, W: 480, H: 120, Source: "a + b"},
			Widget{Type: "graph", Y: 240, W: 480, H: 120, Source: "a - b"})
		r, err := NewRenderer(Layout{Width: 480, Height: 480, HistorySize: 4, Widgets: ws})
		if err != nil {
			t.Fatal(err)
		}
		for range 3 {
			r.Sample(constant(c.v))
		}
		r.Render(constant(c.v))
		r.SetAnimation(1)
		r.Frame(constant(c.v))
		r.Frame(constant(c.v))
	}
}

// polylineAllSegments is the plain way to draw a polyline: every pixel of its
// bounding box against every segment. It is the reference for polyline.
func polylineAllSegments(dst draw.Image, pts []image.Point, thickness float64, c color.Color) {
	if len(pts) < 2 {
		return
	}
	r := image.Rectangle{Min: pts[0], Max: pts[0]}
	for _, p := range pts {
		r = r.Union(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
	}
	pad := int(thickness) + 2
	r = r.Inset(-pad)
	half := thickness / 2
	fillMask(dst, r, c, func(x, y float64) float64 {
		best := math.MaxFloat64
		for i := 1; i < len(pts); i++ {
			ax, ay := float64(pts[i-1].X), float64(pts[i-1].Y)
			bx, by := float64(pts[i].X), float64(pts[i].Y)
			if x < math.Min(ax, bx)-half-1 || x > math.Max(ax, bx)+half+1 {
				continue
			}
			best = math.Min(best, segDist(x, y, ax, ay, bx, by))
		}
		return best - half
	})
}

func TestPolylineMatchesAllSegments(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	curve := func(n int, step float64, y func(int) int) []image.Point {
		pts := make([]image.Point, n)
		for i := range pts {
			pts[i] = image.Pt(10+int(math.Round(float64(i)*step)), y(i))
		}
		return pts
	}
	zigzag := func(i int) int { return 10 + 180*(i%2) }
	cases := map[string][]image.Point{
		"one point":  {{5, 5}},
		"dot":        {{50, 50}, {50, 50}},
		"two points": {{20, 30}, {260, 170}},
		"flat":       curve(40, 7, func(int) int { return 100 }),
		"zigzag":     curve(40, 7, zigzag),
		"dense":      curve(600, 0.45, zigzag),
		"noise":      curve(200, 1.4, func(int) int { return 10 + rnd.IntN(180) }),
		"vertical":   {{100, 10}, {100, 190}, {100, 40}, {101, 180}},
		"backwards":  {{280, 20}, {20, 60}, {200, 190}, {40, 10}, {40, 10}, {250, 100}},
		"off canvas": {{-40, -30}, {150, 260}, {340, -20}, {290, 100}},
		"outside":    {{-90, -90}, {-50, -60}},
	}
	for range 30 {
		pts := make([]image.Point, 2+rnd.IntN(12))
		for i := range pts {
			pts[i] = image.Pt(rnd.IntN(340)-20, rnd.IntN(240)-20)
		}
		cases["random "+string(rune('A'+len(cases)))] = pts
	}
	for name, pts := range cases {
		for _, thickness := range []float64{1, 1.6, 3.2, 6, 11.5} {
			for _, col := range []color.RGBA{{34, 211, 238, 255}, withAlpha(color.RGBA{138, 148, 168, 255}, 0.6)} {
				got, want := image.NewRGBA(image.Rect(0, 0, 300, 200)), image.NewRGBA(image.Rect(0, 0, 300, 200))
				for _, img := range []*image.RGBA{got, want} {
					draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{16, 20, 28, 255}), image.Point{}, draw.Src)
				}
				polyline(got, pts, thickness, col)
				polylineAllSegments(want, pts, thickness, col)
				if !bytes.Equal(got.Pix, want.Pix) {
					t.Errorf("%s, thickness %v: pixels differ", name, thickness)
				}
			}
		}
	}
}

// benchRender draws one full-quality frame of a 1920x480 layout of ws, with a
// full zigzag history for the source "a".
func benchRender(b *testing.B, ws []Widget) {
	r, err := NewRenderer(Layout{Width: 1920, Height: 480, HistorySize: 600, Panel: "#10141c", Widgets: ws})
	if err != nil {
		b.Fatal(err)
	}
	for i := range 600 {
		r.hist.Push("a", float64(100*(i%2)))
	}
	r.Render(constant(1e12)) // fonts
	for b.Loop() {
		r.Render(constant(1e12))
	}
}

func repeat(n int, w Widget) []Widget {
	ws := make([]Widget, n)
	for i := range ws {
		ws[i] = w
	}
	return ws
}

// Four graphs over the whole canvas: the most area a face may draw.
func BenchmarkRenderFullGraphs(b *testing.B) {
	benchRender(b, repeat(4, Widget{Type: "graph", W: 1920, H: 480, Label: "A", Source: "a"}))
}

// 64 graphs, 16 layers of four side by side: four times the canvas as well.
func BenchmarkRenderManyGraphs(b *testing.B) {
	var ws []Widget
	for i := range 64 {
		ws = append(ws, Widget{Type: "graph", X: i % 16 * 120, W: 120, H: 480, Label: "A", Source: "a"})
	}
	benchRender(b, ws)
}

// 64 graphs 1 px wide: next to no area, but the curve keeps a width.
func BenchmarkRenderNarrowGraphs(b *testing.B) {
	benchRender(b, repeat(64, Widget{Type: "graph", W: 1, H: 480, Source: "a"}))
}

// 64 narrow centred values with fixed type sizes, which nothing shrinks.
func BenchmarkRenderNarrowUniformValues(b *testing.B) {
	benchRender(b, repeat(64, Widget{Type: "value", Align: "center", Uniform: true, W: 1, H: 480,
		Label: "MMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMM", Source: "a", SubSource: "a",
		Size: 480, ValueSize: 480, Decimals: 6, SubDecimals: 6}))
}
