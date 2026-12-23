package face

import (
	"errors"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/lcd"
)

func wantInvalid(t *testing.T, name string, err error, field string) {
	t.Helper()
	var ie InvalidError
	if !errors.As(err, &ie) {
		t.Errorf("%s: error %v, want InvalidError for %q", name, err, field)
		return
	}
	if ie.Field != field || ie.Reason == "" || ie.Error() == "" {
		t.Errorf("%s: %+v, want field %q and a reason", name, ie, field)
	}
}

// long is n characters of two bytes each.
func long(n int) string { return strings.Repeat("ä", n) }

func TestSpecIsChecked(t *testing.T) {
	widget := func(f func(*lcd.Widget)) func(*Spec) {
		return func(s *Spec) { f(&s.Bar.Widgets[0]) }
	}
	bar := func(f func(*lcd.Layout)) func(*Spec) {
		return func(s *Spec) { f(s.Bar) }
	}
	nan, inf := math.NaN(), math.Inf(1)
	cases := []struct {
		name, field string
		change      func(*Spec)
	}{
		{"empty id", "id", func(s *Spec) { s.ID = "" }},
		{"upper case id", "id", func(s *Spec) { s.ID = "A" }},
		{"slash in id", "id", func(s *Spec) { s.ID = "a/b" }},
		{"long id", "id", func(s *Spec) { s.ID = strings.Repeat("a", 33) }},
		{"newline after id", "id", func(s *Spec) { s.ID = "a\n" }},
		{"no name", "name", func(s *Spec) { s.Name = "" }},
		{"long name", "name", func(s *Spec) { s.Name = long(41) }},
		{"control in name", "name", func(s *Spec) { s.Name = "a\tb" }},
		{"format in name", "name", func(s *Spec) { s.Name = "a\u202eb" }},
		{"long game", "game", func(s *Spec) { s.Game = long(65) }},
		{"control in game", "game", func(s *Spec) { s.Game = "a\x00" }},
		{"negative pid", "pid", func(s *Spec) { s.PID = -1 }},
		{"no layout", "layouts", func(s *Spec) { s.Bar, s.Round = nil, nil }},
		{"bar width", "layouts.bar", bar(func(l *lcd.Layout) { l.Width = 1919 })},
		{"bar height", "layouts.bar", bar(func(l *lcd.Layout) { l.Height = 481 })},
		{"round size", "layouts.round", func(s *Spec) { s.Round = roundLayout(); s.Round.Width = 1920 }},
		{"round height", "layouts.round", func(s *Spec) { s.Round = roundLayout(); s.Round.Height = 400 }},
		{"no widgets", "layouts.bar", bar(func(l *lcd.Layout) { l.Widgets = nil })},
		{"65 widgets", "layouts.bar", bar(func(l *lcd.Layout) { l.Widgets = make65(l.Widgets[0]) })},
		{"history", "layouts.bar", bar(func(l *lcd.Layout) { l.HistorySize = 601 })},
		{"negative history", "layouts.bar", bar(func(l *lcd.Layout) { l.HistorySize = -1 })},
		{"interval low", "layouts.bar", bar(func(l *lcd.Layout) { l.IntervalMS = 249 })},
		{"interval high", "layouts.bar", bar(func(l *lcd.Layout) { l.IntervalMS = 10001 })},
		{"interval negative", "layouts.bar", bar(func(l *lcd.Layout) { l.IntervalMS = -1 })},
		{"layout name", "layouts.bar", bar(func(l *lcd.Layout) { l.Name = long(65) })},
		{"layout name control", "layouts.bar", bar(func(l *lcd.Layout) { l.Name = "a\n" })},
		{"negative x", "layouts.bar", widget(func(w *lcd.Widget) { w.X = -1 })},
		{"negative y", "layouts.bar", widget(func(w *lcd.Widget) { w.Y = -1 })},
		{"no width", "layouts.bar", widget(func(w *lcd.Widget) { w.W = 0 })},
		{"no height", "layouts.bar", widget(func(w *lcd.Widget) { w.H = 0 })},
		{"past the right edge", "layouts.bar", widget(func(w *lcd.Widget) { w.X, w.W = 1441, 480 })},
		{"past the lower edge", "layouts.bar", widget(func(w *lcd.Widget) { w.Y, w.H = 361, 120 })},
		{"huge width", "layouts.bar", widget(func(w *lcd.Widget) { w.X, w.W = 1, math.MaxInt })},
		{"size", "layouts.bar", widget(func(w *lcd.Widget) { w.Size = 481 })},
		{"negative size", "layouts.bar", widget(func(w *lcd.Widget) { w.Size = -1 })},
		{"value size", "layouts.bar", widget(func(w *lcd.Widget) { w.ValueSize = 481 })},
		{"segments", "layouts.bar", widget(func(w *lcd.Widget) { w.Segments = 101 })},
		{"ticks", "layouts.bar", widget(func(w *lcd.Widget) { w.Ticks = 101 })},
		{"speed", "layouts.bar", widget(func(w *lcd.Widget) { w.Speed = 4.1 })},
		// what lcd.Sanitize would change silently is refused
		{"size for the height", "layouts.bar", widget(func(w *lcd.Widget) { w.Size = 241 })},
		{"value size for the height", "layouts.bar", widget(func(w *lcd.Widget) { w.H, w.ValueSize = 100, 401 })},
		{"inline on a value widget", "layouts.bar", widget(func(w *lcd.Widget) { w.Inline = "main" })},
		{"unknown inline on an icon", "layouts.bar", widget(func(w *lcd.Widget) { w.Type, w.Inline = "icon", "left" })},
		{"icon name", "layouts.bar", widget(func(w *lcd.Widget) { w.Icon = long(257) })},
		{"style", "layouts.bar", widget(func(w *lcd.Widget) { w.Style = long(257) })},
		{"color2", "layouts.bar", widget(func(w *lcd.Widget) { w.Color2 = long(257) })},
		{"NaN min", "layouts.bar", widget(func(w *lcd.Widget) { w.Min = nan })},
		{"Inf max", "layouts.bar", widget(func(w *lcd.Widget) { w.Max = inf })},
		{"NaN warn", "layouts.bar", widget(func(w *lcd.Widget) { w.Warn = nan })},
		{"Inf crit", "layouts.bar", widget(func(w *lcd.Widget) { w.Crit = -inf })},
		{"NaN thickness", "layouts.bar", widget(func(w *lcd.Widget) { w.Thickness = nan })},
		{"NaN size", "layouts.bar", widget(func(w *lcd.Widget) { w.Size = nan })},
		{"NaN value size", "layouts.bar", widget(func(w *lcd.Widget) { w.ValueSize = nan })},
		{"NaN speed", "layouts.bar", widget(func(w *lcd.Widget) { w.Speed = nan })},
		{"source", "layouts.bar", widget(func(w *lcd.Widget) { w.Source = long(201) })},
		{"sub source", "layouts.bar", widget(func(w *lcd.Widget) { w.SubSource = long(201) })},
		{"label", "layouts.bar", widget(func(w *lcd.Widget) { w.Label = long(65) })},
		{"label control", "layouts.bar", widget(func(w *lcd.Widget) { w.Label = "a\r" })},
		{"text", "layouts.bar", widget(func(w *lcd.Widget) { w.Text = long(65) })},
		{"text format", "layouts.bar", widget(func(w *lcd.Widget) { w.Text = "a\u200bb" })},
		{"unit", "layouts.bar", widget(func(w *lcd.Widget) { w.Unit = long(65) })},
		{"sub unit", "layouts.bar", widget(func(w *lcd.Widget) { w.SubUnit = "\x1b" })},
		{"inline icon outside", "layouts.bar", widget(func(w *lcd.Widget) { *w = lcd.Widget{Type: "icon", Inline: "main", X: 1921} })},
		{"inline icon negative", "layouts.bar", widget(func(w *lcd.Widget) { *w = lcd.Widget{Type: "icon", Inline: "main", W: -1} })},
		{"inline icon too big", "layouts.bar", widget(func(w *lcd.Widget) { *w = lcd.Widget{Type: "icon", Inline: "main", H: 481} })},
		{"inline on a value", "layouts.bar", widget(func(w *lcd.Widget) { w.Inline, w.W = "main", 0 })},
		{"unknown inline", "layouts.bar", widget(func(w *lcd.Widget) { *w = lcd.Widget{Type: "icon", Inline: "left"} })},
		{"huge min", "layouts.bar", widget(func(w *lcd.Widget) { w.Min = -1.1e12 })},
		{"huge max", "layouts.bar", widget(func(w *lcd.Widget) { w.Max = 1e308 })},
		{"huge warn", "layouts.bar", widget(func(w *lcd.Widget) { w.Warn = 1.1e12 })},
		{"huge crit", "layouts.bar", widget(func(w *lcd.Widget) { w.Crit = -1.1e12 })},
		{"decimals", "layouts.bar", widget(func(w *lcd.Widget) { w.Decimals = 7 })},
		{"negative decimals", "layouts.bar", widget(func(w *lcd.Widget) { w.Decimals = -1 })},
		{"sub decimals", "layouts.bar", widget(func(w *lcd.Widget) { w.SubDecimals = math.MaxInt })},
		{"negative sub decimals", "layouts.bar", widget(func(w *lcd.Widget) { w.SubDecimals = -1 })},
		{"thickness", "layouts.bar", widget(func(w *lcd.Widget) { w.Thickness = 0.51 })},
		{"negative thickness", "layouts.bar", widget(func(w *lcd.Widget) { w.Thickness = -0.1 })},
		{"sweep", "layouts.bar", widget(func(w *lcd.Widget) { w.Sweep = 361 })},
		{"negative sweep", "layouts.bar", widget(func(w *lcd.Widget) { w.Sweep = -1 })},
		{"area", "layouts.bar", bar(func(l *lcd.Layout) { l.Widgets = append(full(4, 1920, 480), dot) })},
		{"area of a round layout", "layouts.round", func(s *Spec) {
			s.Round = roundLayout()
			s.Round.Widgets = append(full(4, 480, 480), dot)
		}},
		{"area of inline icons", "layouts.bar", bar(func(l *lcd.Layout) {
			l.Widgets = append(full(4, 1920, 480), lcd.Widget{Type: "icon", Inline: "main", W: 1, H: 1})
		})},
		{"background width", "background", func(s *Spec) { s.Background = image.NewRGBA(image.Rect(0, 0, 1921, 1)) }},
		{"background height", "background", func(s *Spec) { s.Background = image.NewRGBA(image.Rect(0, 0, 1, 481)) }},
		{"empty background", "background", func(s *Spec) { s.Background = &image.RGBA{} }},
	}
	for _, c := range cases {
		m, _ := setup()
		s := spec("a")
		c.change(&s)
		_, err := m.Put("p1", s)
		wantInvalid(t, c.name, err, c.field)
		if len(m.List()) != 0 {
			t.Errorf("%s: face stored", c.name)
			continue // the accepted Put counts against the rate
		}
		// an invalid call does not count against the rate
		mustPut(t, m, "p1", spec("a"))
	}
}

func make65(w lcd.Widget) []lcd.Widget {
	ws := make([]lcd.Widget, 65)
	for i := range ws {
		ws[i] = w
	}
	return ws
}

var dot = lcd.Widget{Type: "box", W: 1, H: 1}

// full is n widgets of w x h.
func full(n, w, h int) []lcd.Widget {
	ws := make([]lcd.Widget, n)
	for i := range ws {
		ws[i] = lcd.Widget{Type: "box", W: w, H: h}
	}
	return ws
}

func TestAreaUpToFourTimesTheCanvas(t *testing.T) {
	m, _ := setup()
	s := spec("a")
	s.Bar.Widgets = append(full(4, 1920, 480),
		lcd.Widget{Type: "icon", Inline: "main"},
		lcd.Widget{Type: "icon", Inline: "sub", W: 1920},
		lcd.Widget{Type: "icon", Inline: "label", H: 480})
	s.Round = roundLayout()
	s.Round.Widgets = full(4, 480, 480)
	mustPut(t, m, "p1", s)
}

func TestSpecLimitsAreAllowed(t *testing.T) {
	m, _ := setup()
	s := Spec{
		ID: strings.Repeat("a-_9", 8), Name: long(40), Game: long(64), PID: 4242,
		Bar: barLayout(), Round: roundLayout(),
		Background: image.NewRGBA(image.Rect(0, 0, 1920, 480)),
	}
	s.Bar.Name = long(64)
	s.Bar.IntervalMS, s.Bar.HistorySize = 10000, 600
	s.Round.IntervalMS = 250
	s.Bar.Widgets = make65(dot)[:64]
	s.Bar.Widgets[0] = lcd.Widget{
		Type: "value", X: 1440, Y: 0, W: 480, H: 480, Source: long(200), SubSource: long(200),
		Label: long(64), Text: long(64), Unit: long(64), SubUnit: long(64),
		Size: 480, ValueSize: 480, Segments: 100, Ticks: 100, Speed: 4,
		Icon: long(256), Style: long(256), Color2: long(256),
		Min: -1e12, Max: 1e12, Warn: -1e12, Crit: 1e12,
		Decimals: 6, SubDecimals: 6, Thickness: 0.5, Sweep: 360,
	}
	s.Bar.Widgets[1] = lcd.Widget{Type: "icon", Inline: "label"}
	s.Bar.Widgets[2] = lcd.Widget{Type: "icon", Inline: "sub", X: 1920, Y: 480, W: 1920, H: 480}
	f := mustPut(t, m, "p1", s)
	// what is accepted is kept as it is: Sanitize changes nothing
	for i, w := range f.Bar.Widgets {
		if w != s.Bar.Widgets[i] {
			t.Errorf("widget %d changed: %+v", i, w)
		}
	}
}

// Uniform text does not keep to its rectangle, so such a widget counts with the
// room its type needs where that is more: 0.6 x (label x size² + 24 x
// value_size² + unit x (value_size/2)² + (24 + sub unit) x size²), the last
// term with a second value only. 25 bare values of size 100 leave 86400 of the
// 3686400 allowed.
func TestUniformTypeCountsAsArea(t *testing.T) {
	bare := lcd.Widget{Type: "value", Align: "center", Uniform: true, W: 1, H: 480, Size: 1, ValueSize: 100}
	cases := []struct {
		name string
		ok   bool
		last func(*lcd.Widget) // changes the 25th widget
		more int               // further bare widgets
	}{
		{"25 values", true, nil, 0},
		{"26 values", false, nil, 1},
		{"label fits", true, func(w *lcd.Widget) { w.Label, w.Size = long(10), 120 }, 0},
		{"label too long", false, func(w *lcd.Widget) { w.Label, w.Size = long(11), 120 }, 0},
		{"unit fits", true, func(w *lcd.Widget) { w.Unit = long(57) }, 0},
		{"unit too long", false, func(w *lcd.Widget) { w.Unit = long(58) }, 0},
		{"second value fits", true, func(w *lcd.Widget) { w.SubSource, w.SubUnit, w.Size = "a", long(16), 60 }, 0},
		{"second value too big", false, func(w *lcd.Widget) { w.SubSource, w.SubUnit, w.Size = "a", long(17), 60 }, 0},
	}
	for _, c := range cases {
		m, _ := setup()
		s := spec("a")
		s.Bar.Widgets = nil
		for range 25 + c.more {
			s.Bar.Widgets = append(s.Bar.Widgets, bare)
		}
		if c.last != nil {
			c.last(&s.Bar.Widgets[24])
		}
		_, err := m.Put("p1", s)
		if c.ok && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if !c.ok {
			wantInvalid(t, c.name, err, "layouts.bar")
		}
	}
}

// A size of 0 counts as the height of the widget, and a rectangle that is
// larger than the type counts as itself.
func TestUniformAreaDefaults(t *testing.T) {
	m, c := setup()
	s := spec("a")
	auto := lcd.Widget{Type: "value", Align: "center", Uniform: true, W: 1, H: 480}
	s.Bar.Widgets = []lcd.Widget{auto} // 0.6 x 24 x 480² = 3.3 million
	mustPut(t, m, "p1", s)
	s.Bar.Widgets = []lcd.Widget{auto, auto}
	_, err := m.Put("p1", s)
	wantInvalid(t, "two automatic values", err, "layouts.bar")

	c.add(time.Second)
	auto.Label = long(3) // 27 x 480² is more than the limit
	s.Bar.Widgets = []lcd.Widget{auto}
	_, err = m.Put("p1", s)
	wantInvalid(t, "automatic label", err, "layouts.bar")

	whole := lcd.Widget{Type: "value", Align: "center", Uniform: true, W: 1920, H: 480, Size: 1, ValueSize: 1}
	s.Bar.Widgets = []lcd.Widget{whole, whole, whole, whole}
	mustPut(t, m, "p1", s)
	c.add(time.Second)
	s.Bar.Widgets = append(s.Bar.Widgets, dot)
	_, err = m.Put("p1", s)
	wantInvalid(t, "large rectangles", err, "layouts.bar")
}

func TestLayoutIsNormalised(t *testing.T) {
	m, _ := setup()
	s := spec("a")
	s.Bar.IntervalMS, s.Bar.HistorySize = 0, 0
	s.Bar.LHMURL = "http://example.invalid/data.json"
	s.Bar.HistorySize = 1
	f := mustPut(t, m, "p1", s)
	if f.Bar.IntervalMS != 1000 || f.Bar.HistorySize != 90 {
		t.Errorf("interval %d, history %d", f.Bar.IntervalMS, f.Bar.HistorySize)
	}
	if f.Bar.LHMURL != "" {
		t.Errorf("lhm_url %q kept", f.Bar.LHMURL)
	}
}

func TestValuesAreChecked(t *testing.T) {
	cases := map[string]Value{
		"empty id":        {ID: ""},
		"upper case id":   {ID: "A"},
		"dash in id":      {ID: "a-b"},
		"long id":         {ID: strings.Repeat("a", 33)},
		"newline id":      {ID: "a\n"},
		"NaN":             {ID: "x", Num: math.NaN()},
		"Inf":             {ID: "x", Num: math.Inf(1)},
		"-Inf":            {ID: "x", Num: math.Inf(-1)},
		"too big":         {ID: "x", Num: 1.1e12},
		"too small":       {ID: "x", Num: -1e308},
		"long unit":       {ID: "x", Unit: long(9)},
		"control in unit": {ID: "x", Unit: "\n"},
		"long text":       {ID: "x", Text: long(65)},
		"control in text": {ID: "x", Text: "a\x07"},
		"format in text":  {ID: "x", Text: "a\ufeff"},
	}
	m, _ := setup()
	mustPut(t, m, "p1", spec("a"))
	for name, v := range cases {
		wantInvalid(t, name, m.Values("p1", "a", []Value{v}), "values")
	}
	// none of them counted; the limits themselves are allowed
	for i := range 4 {
		num := 1e12
		if i%2 == 1 {
			num = -1e12
		}
		mustValues(t, m, "p1", "a", Value{ID: strings.Repeat("a_9a", 8), Num: num, Unit: long(8), Text: long(64)})
	}
}
