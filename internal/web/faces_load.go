package web

// What bounds the cost of face requests. A program with the smallest right
// reaches them, and the process that serves them also controls fans and pump:
// memory and processor time must stay small whatever it sends.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"sync"
	"time"
)

const (
	maxFacePuts  = 4                // PUTs in work at once, one of each program
	facePutEvery = time.Second      // and one of each program in this time
	faceBodyWait = 10 * time.Second // for a body to arrive: faces and POST /pair

	maxValueCalls     = 16       // POSTs of values in work at once
	maxValueCallsEach = 2        // of them of one program
	maxValuesBody     = 64 << 10 // 64 values with the longest texts, all escaped
	maxPairBody       = 16 << 10 // POST /pair needs no token

	faceLogEvery = 10 * time.Second // one log line of each program in this time

	maxFaceList = 64 // entries of a list: the widgets of a layout, values
	maxScans    = 32 // of a JPEG background; each one goes over all blocks
)

// faceDecoding lets one background at a time be decoded.
var faceDecoding = make(chan struct{}, 1)

// faceLoad is what the server remembers of the face requests. Entries leave
// once their time is over, so it does not grow with the programs ever seen.
type faceLoad struct {
	mu         sync.Mutex
	puts       map[string]facePutSlot // by program
	busy       int                    // entries of puts in work
	values     map[string]int         // POSTs of values in work, by program
	valuesBusy int                    // and in all
	logged     map[string]time.Time   // the last log line, by program
}

// facePutSlot is the last PUT of a program that was let in.
type facePutSlot struct {
	busy bool
	at   time.Time
}

// admitFacePut takes a place for a PUT of the program owner, before its body
// is read; done gives it back. There is no waiting: ok is false while the
// program has a PUT in work or had one within the last second, and while four
// are in work. A PUT that was let in counts whatever becomes of it, one that
// was not does not: a program that tries again is let in a second later.
func (s *Server) admitFacePut(owner string) (done func(), ok bool) {
	l := &s.faceLoad
	l.mu.Lock()
	defer l.mu.Unlock()
	now := s.Engine.Clock()
	for o, p := range l.puts {
		if !p.busy && now.Sub(p.at) >= facePutEvery {
			delete(l.puts, o)
		}
	}
	if _, there := l.puts[owner]; there || l.busy >= maxFacePuts {
		return nil, false
	}
	if l.puts == nil {
		l.puts = map[string]facePutSlot{}
	}
	l.puts[owner] = facePutSlot{busy: true, at: now}
	l.busy++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.busy--
		l.puts[owner] = facePutSlot{at: now}
	}, true
}

// admitFaceValues takes a place for a POST of values of the program owner,
// before its body is read; done gives it back. The places are apart from those
// of the PUTs, and there is no waiting either. How often values may come is
// the engine's to say.
func (s *Server) admitFaceValues(owner string) (done func(), ok bool) {
	l := &s.faceLoad
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.values[owner] >= maxValueCallsEach || l.valuesBusy >= maxValueCalls {
		return nil, false
	}
	if l.values == nil {
		l.values = map[string]int{}
	}
	l.values[owner]++
	l.valuesBusy++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.valuesBusy--
		if l.values[owner]--; l.values[owner] == 0 {
			delete(l.values, owner)
		}
	}, true
}

// bodyDeadline gives what is read of the request from now on faceBodyWait to
// arrive; arrived takes the deadline away again, so that the connection stays
// usable. A request that is refused leaves it: the rest of its body is not
// waited for. A recorder of a test has no deadline.
func (s *Server) bodyDeadline(w http.ResponseWriter) (arrived func()) {
	wait := s.faceReadWait
	if wait == 0 {
		wait = faceBodyWait
	}
	conn := http.NewResponseController(w)
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	return func() { _ = conn.SetReadDeadline(time.Time{}) }
}

// facePutsBusy, facePutsKept and the two for values are for tests.
func (s *Server) facePutsBusy() int {
	s.faceLoad.mu.Lock()
	defer s.faceLoad.mu.Unlock()
	return s.faceLoad.busy
}

func (s *Server) facePutsKept() int {
	s.faceLoad.mu.Lock()
	defer s.faceLoad.mu.Unlock()
	return len(s.faceLoad.puts)
}

func (s *Server) faceValuesBusy() int {
	s.faceLoad.mu.Lock()
	defer s.faceLoad.mu.Unlock()
	return s.faceLoad.valuesBusy
}

func (s *Server) faceValuesKept() int {
	s.faceLoad.mu.Lock()
	defer s.faceLoad.mu.Unlock()
	return len(s.faceLoad.values)
}

// logFace logs a face that was registered or ended, at most one line of a
// program in 10 s. The line has the route with the id and the program, nothing
// a face holds.
func (s *Server) logFace(r *http.Request, who v1Identity) {
	l := &s.faceLoad
	l.mu.Lock()
	defer l.mu.Unlock()
	now := s.Engine.Clock()
	for o, t := range l.logged {
		if now.Sub(t) >= faceLogEvery {
			delete(l.logged, o)
		}
	}
	if _, ok := l.logged[who.ID]; ok {
		return
	}
	if l.logged == nil {
		l.logged = map[string]time.Time{}
	}
	l.logged[who.ID] = now
	log.Printf("api: %s %s by %q (%s)", r.Method, r.URL.EscapedPath(), who.Name, who.Kind)
}

// errLongList is a list with more entries than checkLists allows.
var errLongList = errors.New("a list of more than 64 entries")

// checkLists refuses data in which any list has more than maxFaceList entries.
// It reads token by token, before anything is unpacked: a few bytes make a
// widget of some hundred. Looking at every list covers each spelling of a name
// and each time it is given.
//
// The count must go at least as far as the real reading does, which goes on
// after some errors (a number too large for its field). So numbers stay text
// here, and whatever stops the count before the end of data refuses it.
func checkLists(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var open []int // per open list or object: its entries, -1 for an object
	for {
		t, err := dec.Token()
		if err == io.EOF && len(open) > 0 {
			err = io.ErrUnexpectedEOF
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if t == json.Delim(']') || t == json.Delim('}') {
			open = open[:len(open)-1]
			continue
		}
		if top := len(open) - 1; top >= 0 && open[top] >= 0 {
			if open[top]++; open[top] > maxFaceList {
				return errLongList
			}
		}
		switch t {
		case json.Delim('['):
			open = append(open, 0)
		case json.Delim('{'):
			open = append(open, -1)
		}
	}
}

// jpegScans counts the scans (SOS markers) of a JPEG the way the decoder of the
// standard library meets them: what a segment holds is skipped by its length,
// bytes between markers are passed over, and so are stuffed 0xFF00 and restart
// markers in the data of a scan. Nothing after the end marker counts.
func jpegScans(data []byte) (n int) {
	for i := 2; i+1 < len(data); { // behind the start marker
		if data[i] != 0xff {
			i++
			continue
		}
		switch m := data[i+1]; {
		case m == 0xff: // fill byte
			i++
		case m == 0 || m >= 0xd0 && m <= 0xd7:
			i += 2
		case m == 0xd9:
			return n
		default:
			if m == 0xda {
				n++
			}
			if i+3 >= len(data) {
				return n
			}
			i += 2 + max(2, int(data[i+2])<<8|int(data[i+3]))
		}
	}
	return n
}
