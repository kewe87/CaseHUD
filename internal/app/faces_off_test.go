package app

import (
	"image"
	"sync"
	"testing"
	"time"
)

// keepsPicture is a bar display that keeps what it was sent last when it is
// closed, and takes an exit picture, as the 8.8" does.
type keepsPicture struct {
	demoBar
	mu     sync.Mutex
	last   string
	exit   bool
	closed bool
}

func (p *keepsPicture) ShowImage(img image.Image) error {
	b := img.Bounds()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last = colorName(img.At(b.Dx()/2, b.Dy()/2))
	return nil
}

func (p *keepsPicture) SetExitImage(image.Image) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.exit = true
}

func (p *keepsPicture) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.exit {
		p.last = "logo"
	}
	p.closed = true
	return nil
}

func (p *keepsPicture) shows() (last string, closed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last, p.closed
}

// keepingBar puts a display that keeps its picture in the place of the bar.
func (r *faceRig) keepingBar() *keepsPicture {
	r.t.Helper()
	p := &keepsPicture{demoBar: demoBar{demoPanel{id: barID, name: "bar", size: image.Pt(1920, 480)}}}
	r.e.mu.Lock()
	old := r.e.workers[barID]
	w := &worker{e: r.e, p: p, wake: make(chan struct{}, 1), switchCh: make(chan switchReq, 1)}
	r.e.workers[barID] = w
	cfg := r.e.cfg.Panels[barID].Clone()
	r.e.mu.Unlock()
	old.stop()
	w.start(r.e.ctx, cfg)
	return p
}

func (p *keepsPicture) wait(t *testing.T, want string) {
	t.Helper()
	waitFaces(t, func() string { last, _ := p.shows(); return "the display shows " + last + ", want " + want },
		func() bool { last, _ := p.shows(); return last == want })
}

func (r *faceRig) off(id string) {
	r.t.Helper()
	c := r.e.cfgOf(id)
	c.Mode = "off"
	if err := r.e.SetPanelConfig(id, c); err != nil {
		r.t.Fatal(err)
	}
}

// A display the user switched off shows no face; switching it off and on works
// at once while a face is there.
func TestOffDisplayTakesNoFace(t *testing.T) {
	r := newFaceRig(t)
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	r.waitColor(barID, "red")

	r.off(barID)
	r.wantState("p1", "hidden", "displays_off") // without waiting for the ticker
	r.waitColor(barID, "black")
	r.stays(barID, "black")
	r.advance(time.Second)
	if st := r.put("p1", faceSpec("a")); st.State != "hidden" || st.Reason != "displays_off" {
		t.Fatalf("put while off: %+v", st)
	}
	r.stays(barID, "black")

	start := time.Now()
	r.normal(barID, "yellow.png")
	r.wantState("p1", "shown", "", barID)
	r.waitColor(barID, "red")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the face came back after %v", d)
	}
}

// The worker does not wait for the ticker to take the face away: quitting in
// between would leave the face on the display.
func TestOffDisplayIsDarkBeforeTheTicker(t *testing.T) {
	r := newFaceRig(t)
	p := r.keepingBar()
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	p.wait(t, "red")
	r.e.fc.mu.Lock() // no choice from here on
	r.off(barID)
	var got []string
	for range 30 {
		last, _ := p.shows()
		got = append(got, last)
		time.Sleep(20 * time.Millisecond)
	}
	r.e.fc.mu.Unlock()
	if got[len(got)-1] != "black" {
		t.Fatalf("the display shows %v, want black", got)
	}
}

func TestFaceSkipsTheOffDisplayOnly(t *testing.T) {
	r := newFaceRig(t)
	r.off(barID)
	r.waitColor(barID, "black")
	s := faceSpec("a")
	s.Round = colorLayout(480, 480, "#00ff00")
	r.allow("p1", barID, fanID)
	r.put("p1", s)
	r.wantState("p1", "shown", "", fanID)
	r.waitColor(fanID, "green")
	r.stays(barID, "black")

	// The fan is taken by a later face, the bar is off: the other face is in the way.
	r.allow("p2", fanID)
	r.put("p2", s)
	r.wantState("p1", "hidden", "other_face")
	r.off(fanID)
	r.wantState("p1", "hidden", "displays_off")
	r.wantState("p2", "hidden", "displays_off")
	// No display of that kind stays no display.
	r.allow("p3", aioID)
	r.put("p3", s)
	r.wantState("p3", "hidden", "no_display")
}

// A scene that switches the display off counts like the user's own setting.
func TestSceneThatSwitchesOffHidesTheFace(t *testing.T) {
	r := newFaceRig(t)
	r.allow("p1")
	r.put("p1", faceSpec("a"))
	r.waitColor(barID, "red")
	r.e.mu.Lock()
	w := r.e.workers[barID]
	r.e.mu.Unlock()
	w.switchTo(PanelConfig{Mode: "off"}, "none", 0)
	r.waitReason("p1", "displays_off")
	r.waitColor(barID, "black")
	w.switchTo(PanelConfig{Mode: "media", Media: "yellow.png", Brightness: 50}, "none", 0)
	r.waitColor(barID, "red")
	r.wantState("p1", "shown", "", barID)
}

// However it ends, no display that keeps its last picture is left with a face.
func TestNoFaceStaysOnADisplayAfterTheEnd(t *testing.T) {
	quit := func(r *faceRig) { r.e.Stop() }
	area := func(r *faceRig) {
		m := r.e.Modules()
		m.Display = false
		if err := r.e.SetModules(m); err != nil {
			r.t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		off  bool
		end  func(*faceRig)
		want string
	}{
		"quit during a face":                 {false, quit, "logo"},
		"quit with the display off":          {true, quit, "black"},
		"display area off during a face":     {false, area, "logo"},
		"display area off, the display off":  {true, area, "black"},
		"display area off, then quit":        {false, func(r *faceRig) { area(r); quit(r) }, "logo"},
		"display off, area off, then quit":   {true, func(r *faceRig) { area(r); quit(r) }, "black"},
		"end of the session during a face":   {false, func(r *faceRig) { r.e.StopUnplanned() }, "logo"},
		"switched off right before quitting": {false, func(r *faceRig) { r.off(barID); quit(r) }, "black"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFaceRig(t)
			p := r.keepingBar()
			r.allow("p1")
			r.put("p1", faceSpec("a"))
			p.wait(t, "red")
			if tc.off {
				r.off(barID)
				time.Sleep(700 * time.Millisecond) // a tick of the choice, too
			}
			tc.end(r)
			if last, closed := p.shows(); !closed || last != tc.want {
				t.Fatalf("closed %v, the display keeps %s, want %s", closed, last, tc.want)
			}
		})
	}
}
