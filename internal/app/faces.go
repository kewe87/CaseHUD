package app

// Faces.
//
// A program such as a game or a launcher registers a temporary design (a
// "face") and sends values for it; package face keeps them in memory with a
// lease. Here the engine decides which face each display shows. The worker of
// the display then draws the face instead of the display's own content. That
// content is not drawn meanwhile, but it is kept up to date: scenes,
// automation, rotation and settings still change what it is, and it is back
// with the next frame after the face. A display whose content is "off" shows no
// face. Nothing of a face is saved, only the user's consent for a program.
//
// Lock order: (rescanMu ->) fc.mu -> e.mu -> worker.mu. fc.brokenMu and the
// lock of the face manager are leaves. Drawing a face holds none of them, and a
// worker never takes fc.mu.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/kewe87/casehud/internal/face"
	"github.com/kewe87/casehud/internal/lcd"
	"github.com/kewe87/casehud/internal/metrics"
)

// FaceConsent is what the user decided about the faces of one program.
type FaceConsent struct {
	Name    string   `json:"name"`
	Allowed bool     `json:"allowed"`
	Panels  []string `json:"panels,omitempty"` // empty = every bar display
}

// States and reasons of a face.
const (
	faceWaiting = "waiting_consent"
	faceShown   = "shown"
	faceHidden  = "hidden"

	faceOff         = "off"
	faceAlarmed     = "alarm"
	faceByUser      = "user"
	faceDisplaysOff = "displays_off"
	faceNoDisplay   = "no_display"
	faceOtherFace   = "other_face"
	faceRenderError = "render_error"
)

// FaceState is a face as the window and the API see it.
type FaceState struct {
	Owner, OwnerName, ID, Name, Game string
	State                            string    // waiting_consent | shown | hidden
	Reason                           string    // of hidden: off | alarm | user | displays_off | no_display | other_face | render_error
	Panels                           []string  // displays that show it now
	Until                            time.Time // end of the lease
}

// FaceDisplay is a display a program may show faces on.
type FaceDisplay struct {
	ID, Name, Shape string // shape: "bar" or "round"
	W, H            int
}

// Limits of the stored consents.
const (
	maxFaceConsents  = 64
	maxFaceOwnerName = 40
	maxFacePanels    = 32
	maxFacePanelID   = 64
)

// faceTick is how often the choice is looked at while faces exist: leases,
// processes, the cooling alarm and sleeping displays change by themselves.
const faceTick = 500 * time.Millisecond

// A face whose drawing is this slow is taken off the displays: two frames in a
// row over faceSlowFrame, or one over faceStuckFrame.
const (
	faceSlowFrame  = time.Second
	faceStuckFrame = 3 * time.Second
	// faceBrakePause is how long no face of that program is shown then.
	faceBrakePause = 10 * time.Second
	// faceLogPause is the time between two log lines about one program.
	faceLogPause = 10 * time.Second
)

// Seams for tests.
var (
	faceAlarm       = (*Engine).coolingHidesFaces
	processAlive    = osProcessAlive
	faceElapsed     = func(owner string, since time.Time) time.Duration { return time.Since(since) }
	newFaceRenderer = lcd.NewRenderer
)

// faceState is what the engine keeps about faces.
type faceState struct {
	once    sync.Once
	manager *face.Manager
	kick    chan struct{} // a worker gave up on a face

	mu      sync.Mutex        // one choice at a time; guards the next three
	names   map[string]string // name of each program that put a face
	running bool              // the ticker
	stopped bool              // the engine stops: no ticker any more
	wg      sync.WaitGroup

	brokenMu sync.Mutex
	broken   map[string]uint64    // owner -> Rev of the face that cannot be drawn
	braked   map[string]time.Time // owner -> when it may show a face again
	logged   map[string]time.Time // owner -> last log line about its face
}

func (e *Engine) faceManager() *face.Manager {
	e.fc.once.Do(func() {
		e.fc.manager = face.New(e.Clock)
		e.fc.kick = make(chan struct{}, 1)
		e.fc.names = map[string]string{}
		e.fc.broken = map[string]uint64{}
		e.fc.braked, e.fc.logged = map[string]time.Time{}, map[string]time.Time{}
	})
	return e.fc.manager
}

// ErrDisplayOff means that the display area is switched off.
var ErrDisplayOff = errors.New("the display area is switched off in the CaseHUD settings")

// PutFace registers s as the face of the program owner and shows it at once if
// it may be shown.
func (e *Engine) PutFace(owner, ownerName string, s face.Spec) (FaceState, error) {
	m := e.faceManager()
	// Refused before it replaces anything. A process that ends from here on
	// ends its face, see applyFaces.
	if s.PID > 0 && !processAlive(s.PID) {
		return FaceState{}, face.InvalidError{Field: "pid", Reason: "no process with this id is running"}
	}
	// Under fc.mu, so that a choice in progress cannot end the new face for the
	// ended process of the one it replaces, and so that switching the display
	// area off either comes first and refuses it or comes after and drops it.
	e.fc.mu.Lock()
	var f face.Face
	err := ErrDisplayOff
	if e.displayOn() {
		f, err = m.Put(owner, s)
	}
	if err == nil {
		e.fc.names[owner] = cutRunes(ownerName, maxFaceOwnerName)
	}
	e.fc.mu.Unlock()
	if err != nil {
		return FaceState{}, err
	}
	for _, st := range e.applyFaces(e.Clock()) {
		if st.Owner == owner {
			return st, nil
		}
	}
	// Ended already: the process it names is gone.
	return FaceState{Owner: owner, OwnerName: cutRunes(ownerName, maxFaceOwnerName), ID: f.ID, Name: f.Name, Game: f.Game, State: faceHidden, Until: f.Until}, nil
}

// FacePutTooSoon reports whether PutFace would refuse owner for coming too
// soon; see face.Manager.PutTooSoon.
func (e *Engine) FacePutTooSoon(owner string) bool { return e.faceManager().PutTooSoon(owner) }

// FaceValues sets values of a face and extends its lease.
func (e *Engine) FaceValues(owner, id string, vs []face.Value) error {
	return e.faceManager().Values(owner, id, vs)
}

// RemoveFace ends the face id of owner.
func (e *Engine) RemoveFace(owner, id string) error {
	if !e.faceManager().Remove(owner, id) {
		return face.ErrNotFound
	}
	e.syncFaces(e.Clock())
	return nil
}

// DropFaces ends the face of owner, or all faces if owner is "".
func (e *Engine) DropFaces(owner string) {
	m := e.faceManager()
	e.fc.mu.Lock() // a PutFace in progress is done first
	if owner != "" {
		m.RemoveOwner(owner)
	} else {
		for _, f := range m.List() {
			m.RemoveOwner(f.Owner)
		}
	}
	e.fc.mu.Unlock()
	e.syncFaces(e.Clock())
}

// HideFace takes the face off the displays for as long as it exists.
func (e *Engine) HideFace(owner, id string) error {
	if !e.faceManager().Hide(owner, id) {
		return face.ErrNotFound
	}
	e.syncFaces(e.Clock())
	return nil
}

// Faces lists the faces of owner, or all if owner is "", the newest first.
func (e *Engine) Faces(owner string) []FaceState {
	m := e.faceManager()
	alarm := e.faceAlarmNow()
	e.fc.mu.Lock()
	e.mu.Lock()
	_, states := e.planFacesLocked(m.List(), alarm)
	e.mu.Unlock()
	e.fc.mu.Unlock()
	if owner != "" {
		states = slices.DeleteFunc(states, func(s FaceState) bool { return s.Owner != owner })
	}
	return states
}

// FaceDisplays lists the connected displays the program may show faces on.
// Without a decision of the user it lists what allowing it would give.
func (e *Engine) FaceDisplays(owner string) []FaceDisplay {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, decided := e.cfg.Faces[owner]
	out := []FaceDisplay{}
	for _, id := range e.order {
		w := e.workers[id]
		shape := w.faceShape()
		if (decided && !c.Allowed) || !c.allows(id, shape) {
			continue
		}
		sz := w.sizeFor(e.cfg.Panels[id].Rotation)
		out = append(out, FaceDisplay{ID: id, Name: w.p.Name(), Shape: shape, W: sz.X, H: sz.Y})
	}
	return out
}

// FaceConsents returns the stored decisions by program.
func (e *Engine) FaceConsents() map[string]FaceConsent {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]FaceConsent{}
	for owner, c := range e.cfg.Faces {
		c.Panels = slices.Clone(c.Panels)
		out[owner] = c
	}
	return out
}

// SetFaceConsent stores the user's decision about the program owner. A display
// that is not connected may be named.
func (e *Engine) SetFaceConsent(owner string, c FaceConsent) error {
	if owner == "" {
		return face.InvalidError{Field: "owner", Reason: "missing"}
	}
	if len(c.Panels) > maxFacePanels {
		return face.InvalidError{Field: "panels", Reason: "more than 32 displays"}
	}
	for _, id := range c.Panels {
		if len([]rune(id)) > maxFacePanelID {
			return face.InvalidError{Field: "panels", Reason: "a display id longer than 64 characters"}
		}
	}
	c.Name = cutRunes(c.Name, maxFaceOwnerName)
	c.Panels = slices.Clone(c.Panels)
	e.mu.Lock()
	if _, ok := e.cfg.Faces[owner]; !ok && len(e.cfg.Faces) >= maxFaceConsents {
		e.mu.Unlock()
		return face.InvalidError{Field: "consents", Reason: "more than 64 programs"}
	}
	if e.cfg.Faces == nil {
		e.cfg.Faces = map[string]FaceConsent{}
	}
	e.cfg.Faces[owner] = c
	e.mu.Unlock()
	e.syncFaces(e.Clock())
	return e.persist()
}

// DeleteFaceConsent drops the decision about the program owner, if there is one.
func (e *Engine) DeleteFaceConsent(owner string) error {
	e.mu.Lock()
	_, ok := e.cfg.Faces[owner]
	delete(e.cfg.Faces, owner)
	e.mu.Unlock()
	if !ok {
		return nil
	}
	e.syncFaces(e.Clock())
	return e.persist()
}

// PruneFaceConsents drops the decisions about programs that are not in known.
func (e *Engine) PruneFaceConsents(known []string) error {
	e.mu.Lock()
	n := len(e.cfg.Faces)
	maps.DeleteFunc(e.cfg.Faces, func(owner string, _ FaceConsent) bool { return !slices.Contains(known, owner) })
	changed := len(e.cfg.Faces) != n
	e.mu.Unlock()
	if !changed {
		return nil
	}
	e.syncFaces(e.Clock())
	return e.persist()
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// --- choice ---

// faceAlarmNow asks for the cooling alarm, only while there are faces. It takes
// other locks, so no lock of the engine may be held.
func (e *Engine) faceAlarmNow() bool {
	return len(e.faceManager().List()) > 0 && faceAlarm(e)
}

// syncFaces brings the displays in line with the faces: it ends those of ended
// processes and gives every worker the face it shows, if any.
func (e *Engine) syncFaces(now time.Time) { e.applyFaces(now) }

// applyFaces is syncFaces that also returns the states of the faces.
func (e *Engine) applyFaces(now time.Time) []FaceState {
	alarm := e.faceAlarmNow()
	e.fc.mu.Lock()
	defer e.fc.mu.Unlock()
	states, _ := e.applyFacesLocked(now, alarm)
	return states
}

// applyFacesLocked is applyFaces with fc.mu held; n is how many faces there are.
func (e *Engine) applyFacesLocked(now time.Time, alarm bool) (states []FaceState, n int) {
	m := e.faceManager()
	faces := slices.DeleteFunc(m.List(), func(f face.Face) bool {
		if f.PID > 0 && !processAlive(f.PID) {
			m.RemoveOwner(f.Owner)
			return true
		}
		return !now.Before(f.Until)
	})
	e.mu.Lock()
	views, states := e.planFacesLocked(faces, alarm)
	for _, w := range e.workers {
		w.setFace(views[w])
	}
	e.mu.Unlock()
	if len(faces) > 0 {
		e.startFaceTickerLocked()
	}
	return states, len(faces)
}

// faceShape is "bar", "round" or "" for a display that never shows a face.
func (w *worker) faceShape() string {
	switch sz := w.p.Size(); {
	case w.round:
		return "round"
	case IsBar(sz.X, sz.Y):
		return "bar"
	}
	return ""
}

// allows says whether the user's choice of displays includes this one.
func (c FaceConsent) allows(id, shape string) bool {
	if shape == "" {
		return false
	}
	if len(c.Panels) == 0 {
		return shape == "bar"
	}
	return slices.Contains(c.Panels, id)
}

// planFacesLocked decides for every face its state and for every worker the
// face it shows: the first in faces that fits. e.mu is held.
func (e *Engine) planFacesLocked(faces []face.Face, alarm bool) (map[*worker]*faceView, []FaceState) {
	views := map[*worker]*faceView{}
	states := make([]FaceState, 0, len(faces))
	for _, f := range faces {
		st := FaceState{Owner: f.Owner, OwnerName: e.fc.names[f.Owner], ID: f.ID, Name: f.Name, Game: f.Game,
			State: faceHidden, Until: f.Until}
		consent, decided := e.cfg.Faces[f.Owner]
		off := e.idleOff || e.powerOff
		switch {
		case !decided:
			st.State = faceWaiting
		case !consent.Allowed:
			st.Reason = faceOff
		case alarm:
			st.Reason = faceAlarmed
		case f.Hidden:
			st.Reason = faceByUser
		default:
			broken := e.faceBroken(f.Owner, f.Rev)
			if off {
				st.Reason = faceDisplaysOff
			} else if broken {
				st.Reason = faceRenderError
			}
			if broken {
				break
			}
			// While the displays sleep the workers keep their face, so that
			// they wake with it; the sleep lies above it.
			fits, switchedOff := false, false
			for _, id := range e.order {
				w := e.workers[id]
				shape := w.faceShape()
				layout, bg := f.Bar, f.Background
				if shape == "round" {
					layout, bg = f.Round, nil
				}
				if layout == nil || !consent.allows(id, shape) {
					continue
				}
				if w.current().Mode == "off" { // the user's choice wins
					switchedOff = true
					continue
				}
				fits = true
				if views[w] != nil {
					continue
				}
				views[w] = &faceView{owner: f.Owner, id: f.ID, rev: f.Rev, layout: *layout, background: bg}
				if !off {
					st.Panels = append(st.Panels, id)
				}
			}
			switch {
			case off:
			case len(st.Panels) > 0:
				st.State = faceShown
			case fits:
				st.Reason = faceOtherFace
			case switchedOff:
				st.Reason = faceDisplaysOff
			default:
				st.Reason = faceNoDisplay
			}
		}
		states = append(states, st)
	}
	return views, states
}

// startFaceTickerLocked starts the ticker unless it runs. fc.mu is held.
func (e *Engine) startFaceTickerLocked() {
	if e.fc.running || e.fc.stopped || e.ctx == nil || e.ctx.Err() != nil {
		return
	}
	e.fc.running = true
	e.fc.wg.Add(1)
	go e.runFaces(e.ctx)
}

// runFaces looks at the choice until the last face is gone or the engine stops.
func (e *Engine) runFaces(ctx context.Context) {
	defer e.fc.wg.Done()
	t := time.NewTicker(faceTick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-e.fc.kick:
		}
		alarm := e.faceAlarmNow()
		e.fc.mu.Lock()
		_, n := e.applyFacesLocked(e.Clock(), alarm)
		if n == 0 {
			e.fc.running = false
		}
		e.fc.mu.Unlock()
		if n == 0 {
			return
		}
	}
}

// stopFaces waits for the ticker; the engine's context has ended.
func (e *Engine) stopFaces() {
	e.fc.mu.Lock()
	e.fc.stopped = true // nobody starts it from here on
	e.fc.mu.Unlock()
	e.fc.wg.Wait()
}

// faceBroken reports whether the face rev of owner is not to be drawn: it was
// given up, or the brake holds every face of owner off for now.
func (e *Engine) faceBroken(owner string, rev uint64) bool {
	now := e.Clock()
	e.fc.brokenMu.Lock()
	defer e.fc.brokenMu.Unlock()
	return e.fc.broken[owner] == rev || now.Before(e.fc.braked[owner])
}

// breakFace takes a face that cannot be drawn off all displays until the
// program puts it again, but for pause at least. A worker calls it; the ticker
// does the rest. first says that no worker had given up on this Rev or a newer
// one.
func (e *Engine) breakFace(owner string, rev uint64, pause time.Duration) (first bool) {
	now := e.Clock()
	e.fc.brokenMu.Lock()
	// Never back: a late frame of an older face must not free a newer one.
	if first = rev > e.fc.broken[owner]; first {
		e.fc.broken[owner] = rev
		if pause > 0 {
			e.fc.braked[owner] = now.Add(pause)
		}
	}
	e.fc.brokenMu.Unlock()
	e.kickFaces()
	return first
}

// kickFaces makes the ticker, if it runs, look at the choice now.
func (e *Engine) kickFaces() {
	e.faceManager() // makes the channel
	select {
	case e.fc.kick <- struct{}{}:
	default:
	}
}

// logFace logs why a face was given up, one line per program and faceLogPause.
// Not with the face's name or anything else it holds: that is text of the
// program.
func (e *Engine) logFace(v *faceView, format string, args ...any) {
	now := e.Clock()
	e.fc.brokenMu.Lock()
	last, ok := e.fc.logged[v.owner]
	due := !ok || now.Sub(last) >= faceLogPause
	if due {
		e.fc.logged[v.owner] = now
	}
	e.fc.brokenMu.Unlock()
	if due {
		log.Printf("face %q of %q %s", v.id, v.owner, fmt.Sprintf(format, args...))
	}
}

// --- layer in the worker ---

// faceView is the face a worker is to show. It is not changed after it is made.
type faceView struct {
	owner, id  string
	rev        uint64
	layout     lcd.Layout // of the display's shape, as the program sent it
	background *image.RGBA
}

// setFace gives the worker the face to show, nil for none.
func (w *worker) setFace(v *faceView) {
	w.mu.Lock()
	same := w.face == v || (w.face != nil && v != nil && w.face.owner == v.owner && w.face.rev == v.rev)
	if !same {
		w.face = v
	}
	w.mu.Unlock()
	if same {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// currentFace is the face to draw now, nil for none.
func (w *worker) currentFace() *faceView {
	w.mu.Lock()
	v := w.face
	w.mu.Unlock()
	if v != nil && w.e.faceBroken(v.owner, v.rev) {
		return nil // the ticker has not taken it away yet
	}
	return v
}

// faceRun is the running picture of a face; it belongs to the worker's loop.
type faceRun struct {
	view   *faceView
	size   image.Point
	src    *designSource
	start  time.Time
	img    *image.RGBA    // the last picture
	waited *time.Duration // for a refresh of the sensors, during the current frame
	slow   int            // frames in a row over faceSlowFrame, over every Rev
}

// waitedSensors notes how long a refresh in progress held the face up, which
// says nothing about the face. The search for its sources is the face's own
// cost and is not noted.
type waitedSensors struct {
	*SafeProvider
	waited *time.Duration
}

func (s waitedSensors) Get(source string) (metrics.Reading, bool) {
	r, ok, waited := s.getWaited(source)
	*s.waited += waited
	return r, ok
}

// faceNow is the face the worker draws in this frame, nil for its content c:
// none on a display that is off, whatever the ticker still thinks, and none
// after a slow frame if there is no picture of this face to leave on until the
// worker has rested.
func (w *worker) faceNow(run *faceRun, c PanelConfig, sz image.Point) *faceView {
	v := w.currentFace()
	if v == nil || c.Mode == "off" {
		return nil
	}
	same := run.img != nil && run.size == sz && run.view.owner == v.owner && run.view.id == v.id
	if !same && time.Now().Before(w.faceRest) {
		return nil
	}
	return v
}

// faceFrame draws the next frame of face v on a canvas of sz, building its
// source when the face or the canvas changed. ok is false when the face was
// given up: the normal content is to be shown. A panic while building or
// drawing gives the face up too and goes no further: a face must not end the
// program, and with it the control of the fans.
func (w *worker) faceFrame(run *faceRun, v *faceView, sz image.Point) (img *image.RGBA, wait time.Duration, ok bool) {
	defer func() {
		p := recover()
		if p == nil {
			return
		}
		if w.e.breakFace(v.owner, v.rev, 0) {
			w.e.logFace(v, "cannot be drawn: %.200q at %s", fmt.Sprint(p), panicPlace())
		}
		*run = faceRun{}
		img, wait, ok = nil, 0, false
	}()
	began := time.Now()
	if rest := w.faceRest.Sub(began); rest > 0 { // see faceNow: there is a picture
		return run.img, min(rest, time.Second), true
	}
	if run.view != v || run.size != sz {
		waited := new(time.Duration)
		src, err := w.newFaceSource(v, sz, waited)
		if err != nil {
			if w.e.breakFace(v.owner, v.rev, 0) {
				// Without err, which may quote the layout.
				w.e.logFace(v, "cannot be shown: its picture could not be built, given up after %v", time.Since(began).Round(time.Millisecond))
			}
			return nil, 0, false
		}
		slow := 0
		if run.view != nil && run.view.owner == v.owner {
			slow = run.slow // a new Put does not make up for a slow frame
		}
		*run = faceRun{view: v, size: sz, src: src, start: began, waited: waited, slow: slow}
	}
	*run.waited = 0
	hud := run.src.hud
	img, wait = run.src.frame(time.Since(run.start))
	run.img = img
	d := faceElapsed(v.owner, began.Add(*run.waited)) // without the waiting
	switch {
	case d > faceStuckFrame:
		run.slow = 2
	case d > faceSlowFrame:
		run.slow++
	case run.src.hud != hud: // a quick frame that drew; a kept one proves nothing
		run.slow = 0
	}
	if d > faceSlowFrame {
		w.faceRest = time.Now().Add(d) // half of the time at most goes into a slow face
	}
	if run.slow >= 2 {
		if w.e.breakFace(v.owner, v.rev, faceBrakePause) {
			w.e.logFace(v, "taken off the displays: drawing it took %v", d.Round(time.Millisecond))
		}
		*run = faceRun{}
		return nil, 0, false
	}
	// A still face is sent again like a still picture, so the display does not
	// fall back to its own demo.
	return img, min(wait, time.Second), true
}

// panicPlace names the first frames of this project below a panic, function and
// line, for the log. It is to be called while the panic is being recovered.
func panicPlace() string {
	const module = "github.com/kewe87/casehud/"
	pc := make([]uintptr, 64)
	frames := runtime.CallersFrames(pc[:runtime.Callers(1, pc)])
	var out []string
	panicked := false
	for {
		f, more := frames.Next()
		switch {
		case f.Function == "runtime.gopanic":
			panicked = true
		case panicked && strings.HasPrefix(f.Function, module):
			fn := strings.TrimPrefix(strings.TrimPrefix(f.Function, module), "internal/")
			out = append(out, fmt.Sprintf("%s:%d", fn, f.Line))
		}
		if !more || len(out) == 3 {
			return strings.Join(out, " <- ")
		}
	}
}

// newFaceSource builds the picture of a face. Values are not animated: they
// change about once a second and each change is one drawing.
func (w *worker) newFaceSource(v *faceView, sz image.Point, waited *time.Duration) (*designSource, error) {
	l := v.layout
	l.Lang = w.e.Language()
	r, err := newFaceRenderer(l.FitTo(sz.X, sz.Y))
	if err != nil {
		return nil, err
	}
	w.e.localize(r)
	s := &designSource{w: w, r: r, prov: w.e.faceManager().Provider(v.owner, v.id, waitedSensors{w.e.prov, waited}),
		interval: time.Duration(l.IntervalMS) * time.Millisecond,
		frameDur: time.Second / time.Duration(min(maxFPS(w.p), 30))}
	if v.background != nil {
		s.under = faceBackdrop(v.background, l, sz, r.BackgroundColor())
		r.Transparent = true
	}
	return s, nil
}

// faceBackdrop is the background picture of a face on a canvas of sz. It is
// scaled to where the layout l lands, the whole canvas on a display of the
// layout's shape; the rest has the layout's colour.
func faceBackdrop(pic *image.RGBA, l lcd.Layout, sz image.Point, fill color.RGBA) *image.RGBA {
	whole := l
	whole.Widgets = []lcd.Widget{{W: l.Width, H: l.Height}}
	at := whole.FitTo(sz.X, sz.Y).Widgets[0]
	out := solidImage(image.Rect(0, 0, sz.X, sz.Y), opaque(fill))
	xdraw.ApproxBiLinear.Scale(out, image.Rect(at.X, at.Y, at.X+at.W, at.Y+at.H), pic, pic.Bounds(), xdraw.Over, nil)
	return out
}
