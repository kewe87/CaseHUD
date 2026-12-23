package face

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

// Limits of what a program may send. Text lengths count characters.
const (
	maxName   = 40
	maxText   = 64
	maxUnit   = 8
	maxSource = 200

	// Every alternative of every term is a search through all sensors.
	maxTerms        = 4 // terms of a source, joined by " + " or " - "
	maxAlternatives = 8 // names of a term, separated by "|"

	maxWidgets   = 64
	maxHistory   = 600
	minInterval  = 250
	maxInterval  = 10000
	maxFontSize  = 480
	maxDivisions = 100 // segments and ticks
	maxDecimals  = 6
	maxNumber    = 1e12 // magnitude of values and of min, max, warn and crit
	maxCover     = 4    // area of all widgets together, in canvases

	// Beyond these lcd.Sanitize would change a layout without a word, so it
	// is refused instead.
	maxSpeed         = 4
	maxThickness     = 0.5
	maxSizePerHeight = 2   // size, in widget heights
	maxValuePerH     = 4   // value_size, in widget heights
	maxLook          = 256 // characters of icon, style and color2

	barWidth, barHeight = 1920, 480
	roundSize           = 480
)

var (
	faceID  = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
	valueID = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

// ValidID reports whether id can name a face.
func ValidID(id string) bool { return faceID.MatchString(id) }

// InvalidError reports input that breaks a rule. Field is the name of the field
// in the API.
type InvalidError struct{ Field, Reason string }

func (e InvalidError) Error() string { return e.Field + ": " + e.Reason }

// checkText rejects a text that is longer than n characters or holds control
// or format characters.
func checkText(s string, n int) error {
	if utf8.RuneCountInString(s) > n {
		return fmt.Errorf("longer than %d characters", n)
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return fmt.Errorf("control or format character %U", r)
		}
	}
	return nil
}

// checkSpec checks a Spec whose lease has its default filled in.
func checkSpec(s Spec) error {
	if !faceID.MatchString(s.ID) {
		return InvalidError{"id", "must be 1 to 32 of a-z, 0-9, _ and -"}
	}
	if s.Name == "" {
		return InvalidError{"name", "missing"}
	}
	if err := checkText(s.Name, maxName); err != nil {
		return InvalidError{"name", err.Error()}
	}
	if err := checkText(s.Game, maxText); err != nil {
		return InvalidError{"game", err.Error()}
	}
	if s.PID < 0 {
		return InvalidError{"pid", "negative"}
	}
	if s.Lease < minLease || s.Lease > maxLease {
		return InvalidError{"leaseSeconds", "must be 2 to 30"}
	}
	if s.Bar == nil && s.Round == nil {
		return InvalidError{"layouts", "at least one layout is needed"}
	}
	if s.Bar != nil {
		if err := checkLayout(s.Bar, barWidth, barHeight); err != nil {
			return InvalidError{"layouts.bar", err.Error()}
		}
	}
	if s.Round != nil {
		if err := checkLayout(s.Round, roundSize, roundSize); err != nil {
			return InvalidError{"layouts.round", err.Error()}
		}
	}
	if b := s.Background; b != nil {
		if d := b.Bounds().Size(); d.X < 1 || d.Y < 1 || d.X > barWidth || d.Y > barHeight {
			return InvalidError{"background", "must be 1x1 to 1920x480 pixels"}
		}
	}
	return nil
}

func checkLayout(l *lcd.Layout, width, height int) error {
	switch {
	case l.Width != width || l.Height != height:
		return fmt.Errorf("must be %dx%d", width, height)
	case len(l.Widgets) < 1 || len(l.Widgets) > maxWidgets:
		return fmt.Errorf("needs 1 to %d widgets", maxWidgets)
	case l.HistorySize < 0 || l.HistorySize > maxHistory:
		return fmt.Errorf("history_size must be 0 to %d", maxHistory)
	case l.IntervalMS != 0 && (l.IntervalMS < minInterval || l.IntervalMS > maxInterval):
		return fmt.Errorf("interval_ms must be %d to %d", minInterval, maxInterval)
	}
	if err := checkText(l.Name, maxText); err != nil {
		return fmt.Errorf("name: %w", err)
	}
	area := 0.0
	for i := range l.Widgets {
		w := &l.Widgets[i]
		if err := checkWidget(w, width, height); err != nil {
			return fmt.Errorf("widget %d: %w", i, err)
		}
		area += drawnArea(w)
	}
	// drawing costs grow with the area, so layers over layers are limited
	if area > float64(maxCover*width*height) {
		return fmt.Errorf("widgets and large type cover more than %d times the canvas", maxCover)
	}
	return nil
}

// drawnArea is what a checked widget counts towards maxCover: its rectangle.
// Uniform type is not shrunk to the rectangle, so such a widget counts with the
// room its texts need at their nominal size where that is more; a character is
// taken as 0.6 x size², and 24 of them as a number. A size of 0 counts as the
// widget's height.
func drawnArea(w *lcd.Widget) float64 {
	rect := float64(w.W * w.H)
	if !w.Uniform {
		return rect
	}
	size, valueSize := w.Size, w.ValueSize
	if size == 0 {
		size = float64(w.H)
	}
	if valueSize == 0 {
		valueSize = float64(w.H)
	}
	chars := func(s string) float64 { return float64(utf8.RuneCountInString(s)) }
	// label, number, and the unit at half the size of the number
	em := chars(w.Label)*size*size + 24*valueSize*valueSize + chars(w.Unit)*valueSize*valueSize/4
	if w.SubSource != "" { // second value and its unit
		em += (24 + chars(w.SubUnit)) * size * size
	}
	return max(rect, 3*em/5)
}

func checkWidget(w *lcd.Widget, width, height int) error {
	// the position of an inline icon is ignored, its size may be 0 (= auto)
	if w.Inline != "" {
		if w.Type != "icon" || (w.Inline != "main" && w.Inline != "sub" && w.Inline != "label") {
			return fmt.Errorf("inline must be main, sub or label, on an icon")
		}
		if w.X < 0 || w.X > width || w.Y < 0 || w.Y > height || w.W < 0 || w.W > width || w.H < 0 || w.H > height {
			return fmt.Errorf("inline icon outside %dx%d", width, height)
		}
	} else if w.X < 0 || w.Y < 0 || w.W < 1 || w.H < 1 || w.W > width-w.X || w.H > height-w.Y {
		return fmt.Errorf("rectangle outside %dx%d", width, height)
	}
	for _, f := range []float64{w.Min, w.Max, w.Warn, w.Crit, w.Thickness, w.Speed, w.Size, w.ValueSize} {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("number is not finite")
		}
	}
	for _, f := range []float64{w.Min, w.Max, w.Warn, w.Crit} {
		if math.Abs(f) > maxNumber {
			return fmt.Errorf("min, max, warn and crit must be within %g", float64(maxNumber))
		}
	}
	switch {
	case w.Decimals < 0 || w.Decimals > maxDecimals || w.SubDecimals < 0 || w.SubDecimals > maxDecimals:
		return fmt.Errorf("decimals and sub_decimals must be 0 to %d", maxDecimals)
	case w.Thickness < 0 || w.Thickness > maxThickness:
		return fmt.Errorf("thickness must be 0 to %g", maxThickness)
	case w.Sweep < 0 || w.Sweep > 360:
		return fmt.Errorf("sweep must be 0 to 360")
	case w.Size < 0 || w.Size > maxFontSize || w.ValueSize < 0 || w.ValueSize > maxFontSize:
		return fmt.Errorf("size and value_size must be 0 to %d", maxFontSize)
	case w.Size > float64(maxSizePerHeight*max(w.H, 1)) || w.ValueSize > float64(maxValuePerH*max(w.H, 1)):
		return fmt.Errorf("size may be %d and value_size %d times the height", maxSizePerHeight, maxValuePerH)
	case utf8.RuneCountInString(w.Icon) > maxLook || utf8.RuneCountInString(w.Style) > maxLook || utf8.RuneCountInString(w.Color2) > maxLook:
		return fmt.Errorf("icon, style and color2 may have %d characters", maxLook)
	case w.Segments < 0 || w.Segments > maxDivisions || w.Ticks < 0 || w.Ticks > maxDivisions:
		return fmt.Errorf("segments and ticks must be 0 to %d", maxDivisions)
	case w.Speed < 0 || w.Speed > maxSpeed:
		return fmt.Errorf("speed must be 0 to %d", maxSpeed)
	case utf8.RuneCountInString(w.Source) > maxSource || utf8.RuneCountInString(w.SubSource) > maxSource:
		return fmt.Errorf("source longer than %d characters", maxSource)
	}
	for _, s := range []string{w.Source, w.SubSource} {
		if err := checkSource(s); err != nil {
			return err
		}
	}
	for _, s := range []string{w.Label, w.Text, w.Unit, w.SubUnit} {
		if err := checkText(s, maxText); err != nil {
			return err
		}
	}
	return nil
}

// checkSource limits how many names a source makes the app look for. It splits
// as metrics.Eval does, so a sign inside a name counts as part of the name.
func checkSource(s string) error {
	terms := metrics.Terms(s)
	if len(terms) > maxTerms {
		return fmt.Errorf("a source may combine %d terms with + and -", maxTerms)
	}
	for _, term := range terms {
		if strings.Count(term, "|") >= maxAlternatives {
			return fmt.Errorf("a source may list %d alternatives with |", maxAlternatives)
		}
	}
	return nil
}

func checkValues(vs []Value) error {
	for _, v := range vs {
		if !valueID.MatchString(v.ID) {
			return InvalidError{"values", "an id must be 1 to 32 of a-z, 0-9 and _"}
		}
		if math.IsNaN(v.Num) || math.Abs(v.Num) > maxNumber {
			return InvalidError{"values", fmt.Sprintf("%s: number must be within %g", v.ID, float64(maxNumber))}
		}
		if err := checkText(v.Unit, maxUnit); err != nil {
			return InvalidError{"values", v.ID + ": unit: " + err.Error()}
		}
		if err := checkText(v.Text, maxText); err != nil {
			return InvalidError{"values", v.ID + ": text: " + err.Error()}
		}
	}
	return nil
}
