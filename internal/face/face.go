// Package face holds the temporary designs ("faces") a program shows on the
// case displays and the values it sends for them. A face lives in memory only
// and ends when its program stops sending: the lease runs out.
package face

import (
	"cmp"
	"errors"
	"image"
	"slices"
	"sync"
	"time"

	"github.com/kewe87/casehud/internal/lcd"
)

const (
	defaultLease = 5 * time.Second
	minLease     = 2 * time.Second
	maxLease     = 30 * time.Second

	maxFaces  = 8  // one per program
	maxValues = 64 // different ids of one face

	rateWindow = time.Second
	maxCalls   = 4 // Values calls of one face within rateWindow
)

// Value is one value of a face.
type Value struct {
	ID   string
	Num  float64
	Unit string
	Text string // set = a text value
}

// Spec is what a program registers.
type Spec struct {
	ID, Name, Game string
	PID            int           // 0 = none
	Lease          time.Duration // 0 = 5 s
	Bar, Round     *lcd.Layout   // at least one
	// Background belongs to the bar layout only, nil = none. It is not copied:
	// nobody may change it after Put.
	Background *image.RGBA
}

// Face is a registered face.
type Face struct {
	Spec
	Owner  string // id of the program
	Rev    uint64 // new with every Put
	Until  time.Time
	Hidden bool // the user hid it
}

var (
	// ErrNotFound means the program has no live face with that id.
	ErrNotFound = errors.New("no such face")
	// ErrFull means that no more programs can register a face.
	ErrFull = errors.New("too many faces")
	// ErrTooFast means that the call came too soon after the ones before.
	ErrTooFast = errors.New("too many calls")
)

// entry is the state of one face.
type entry struct {
	face   Face
	values map[string]Value
	calls  []time.Time // accepted Values calls within rateWindow
	first  uint64      // Rev of the first Put, the place in List
}

// Manager holds the faces. It is safe for concurrent use.
type Manager struct {
	now func() time.Time

	mu    sync.Mutex
	faces map[string]*entry    // by owner
	puts  map[string]time.Time // last accepted Put by owner; outlives the face
	rev   uint64
}

// New returns an empty Manager that reads the time from now. The times should
// carry a monotonic reading, as those of time.Now do.
func New(now func() time.Time) *Manager {
	return &Manager{now: now, faces: map[string]*entry{}, puts: map[string]time.Time{}}
}

// Put registers s as the face of owner. It replaces the face owner had and
// starts without values.
func (m *Manager) Put(owner string, s Spec) (Face, error) {
	if s.Lease == 0 {
		s.Lease = defaultLease
	}
	if err := checkSpec(s); err != nil {
		return Face{}, err
	}
	s.Bar, s.Round = ownLayout(s.Bar), ownLayout(s.Round)

	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.expire(now)
	for o, t := range m.puts {
		if now.Sub(t) >= rateWindow {
			delete(m.puts, o)
		}
	}
	if _, ok := m.puts[owner]; ok {
		return Face{}, ErrTooFast
	}
	old := m.faces[owner]
	if old == nil && len(m.faces) >= maxFaces {
		return Face{}, ErrFull
	}
	m.puts[owner] = now
	m.rev++
	e := &entry{
		face:   Face{Spec: s, Owner: owner, Rev: m.rev, Until: now.Add(s.Lease)},
		values: map[string]Value{},
		first:  m.rev,
	}
	if old != nil && old.face.ID == s.ID {
		e.face.Hidden, e.first, e.calls = old.face.Hidden, old.first, old.calls
	}
	m.faces[owner] = e
	return e.snapshot(), nil
}

// PutTooSoon reports whether Put would refuse owner for coming too soon. It
// changes nothing: a caller asks before it does costly work for a Put.
func (m *Manager) PutTooSoon(owner string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.puts[owner]
	return ok && m.now().Sub(t) < rateWindow
}

// Values sets the given values of a face and extends its lease; values that are
// not named keep what they had. A call is taken as a whole or not at all.
func (m *Manager) Values(owner, id string, vs []Value) error {
	if err := checkValues(vs); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.expire(now)
	e := m.find(owner, id)
	if e == nil {
		return ErrNotFound
	}
	added := map[string]bool{}
	for _, v := range vs {
		if _, ok := e.values[v.ID]; !ok {
			added[v.ID] = true
		}
	}
	if len(e.values)+len(added) > maxValues {
		return InvalidError{"values", "more than 64 different values"}
	}
	e.calls = slices.DeleteFunc(e.calls, func(t time.Time) bool { return now.Sub(t) >= rateWindow })
	if len(e.calls) >= maxCalls {
		return ErrTooFast
	}
	e.calls = append(e.calls, now)
	for _, v := range vs {
		e.values[v.ID] = v
	}
	e.face.Until = now.Add(e.face.Lease)
	return nil
}

// Remove ends the face id of owner and reports whether there was one.
func (m *Manager) Remove(owner, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire(m.now())
	if m.find(owner, id) == nil {
		return false
	}
	delete(m.faces, owner)
	return true
}

// RemoveOwner ends the face of owner, if it has one.
func (m *Manager) RemoveOwner(owner string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.faces, owner)
}

// Hide marks the face id of owner as hidden by the user and reports whether
// there is one. It stays hidden until it ends.
func (m *Manager) Hide(owner, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire(m.now())
	e := m.find(owner, id)
	if e == nil {
		return false
	}
	e.face.Hidden = true
	return true
}

// List returns the live faces, the one with the latest first Put first.
// Replacing a face does not move it.
func (m *Manager) List() []Face {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire(m.now())
	es := make([]*entry, 0, len(m.faces))
	for _, e := range m.faces {
		es = append(es, e)
	}
	slices.SortFunc(es, func(a, b *entry) int { return cmp.Compare(b.first, a.first) })
	out := make([]Face, len(es))
	for i, e := range es {
		out[i] = e.snapshot()
	}
	return out
}

// value returns the value name of the live face id of owner.
func (m *Manager) value(owner, id, name string) (Value, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire(m.now())
	e := m.find(owner, id)
	if e == nil {
		return Value{}, false
	}
	v, ok := e.values[name]
	return v, ok
}

// expire drops the faces whose lease is over. m.mu must be held.
func (m *Manager) expire(now time.Time) {
	for owner, e := range m.faces {
		if !now.Before(e.face.Until) {
			delete(m.faces, owner)
		}
	}
}

// find returns the face id of owner, or nil. m.mu must be held.
func (m *Manager) find(owner, id string) *entry {
	if e := m.faces[owner]; e != nil && e.face.ID == id {
		return e
	}
	return nil
}

// snapshot is a copy of the face that the caller may change.
func (e *entry) snapshot() Face {
	f := e.face
	f.Bar, f.Round = cloneLayout(f.Bar), cloneLayout(f.Round)
	return f
}

// cloneLayout copies l; widgets hold no references.
func cloneLayout(l *lcd.Layout) *lcd.Layout {
	if l == nil {
		return nil
	}
	c := *l
	c.Widgets = slices.Clone(l.Widgets)
	return &c
}

// ownLayout is the copy of a checked layout that is kept, with the defaults
// filled in and the renderer's limits applied.
func ownLayout(l *lcd.Layout) *lcd.Layout {
	c := cloneLayout(l)
	if c == nil {
		return nil
	}
	if c.IntervalMS == 0 {
		c.IntervalMS = 1000
	}
	if c.HistorySize < 2 {
		c.HistorySize = 90 // a graph needs samples
	}
	c.LHMURL = "" // a program must not point the app at another server
	lcd.Sanitize(c)
	return c
}
