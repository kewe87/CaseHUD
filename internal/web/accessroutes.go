package web

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/kewe87/casehud/internal/access"
	"github.com/kewe87/casehud/internal/app"
	"github.com/kewe87/casehud/internal/face"
)

// accessClientView is a program in the list of the settings.
type accessClientView struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Scope     access.Scope     `json:"scope"`
	System    bool             `json:"system"`
	Interface access.Interface `json:"interface"`
	Remember  bool             `json:"remember"`
	// Waiting: the user allowed the request with "remember", the program has
	// not collected its token yet. Revoking the entry cancels the request.
	Waiting bool `json:"waiting,omitempty"`
	// Builtin marks the token of api.json: it cannot be revoked, only renewed.
	Builtin  bool       `json:"builtin"`
	Created  *time.Time `json:"created"`
	LastUsed *time.Time `json:"lastUsed"`
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// accessView is what the settings show: the paired programs, and the requests
// that wait for an answer. It carries the faces too: the window polls it.
type accessView struct {
	Clients []accessClientView `json:"clients"`
	Pending []access.Request   `json:"pending"`
	API     bool               `json:"api"`
	MCP     bool               `json:"mcp"`
	Faces   faceWindowView     `json:"faces"`
}

// faceWindowView is what the window knows about faces: the live ones and the
// user's decisions by program.
type faceWindowView struct {
	Faces    []faceWindowState          `json:"faces"`
	Consents map[string]app.FaceConsent `json:"consents"`
}

// faceWindowState is a live face in the window.
type faceWindowState struct {
	Owner     string   `json:"owner"`
	OwnerName string   `json:"ownerName"`
	ID        string   `json:"id"`
	State     string   `json:"state"`
	Reason    string   `json:"reason,omitempty"`
	Panels    []string `json:"panels,omitempty"`
}

func (s *Server) faceView() faceWindowView {
	v := faceWindowView{Faces: []faceWindowState{}, Consents: s.Engine.FaceConsents()}
	for _, f := range s.Engine.Faces("") {
		v.Faces = append(v.Faces, faceWindowState{Owner: f.Owner, OwnerName: f.OwnerName, ID: f.ID, State: f.State, Reason: f.Reason, Panels: f.Panels})
	}
	return v
}

// programName is the name of a program a decision about faces can be stored
// for: a paired one (or one that has yet to collect its token) or the standard
// access.
func (s *Server) programName(id string) (string, bool) {
	if id == defaultClientID {
		return defaultClientName, true
	}
	for _, c := range append(s.acc().List(), s.acc().Waiting()...) {
		if c.ID == id {
			return c.Name, true
		}
	}
	return "", false
}

func (s *Server) accessView() accessView {
	v := accessView{Clients: []accessClientView{}, Pending: s.acc().Pending(), API: s.Engine.APIEnabled(), MCP: s.Engine.MCPEnabled(), Faces: s.faceView()}
	if v.API {
		c := accessClientView{ID: defaultClientID, Name: defaultClientName, Scope: access.Control, System: true, Interface: access.API, Remember: true, Builtin: true}
		if n := s.defaultUse.Load(); n > 0 {
			c.LastUsed = timePtr(time.Unix(0, n))
		}
		v.Clients = append(v.Clients, c)
	}
	for _, c := range s.acc().List() {
		v.Clients = append(v.Clients, accessClientView{ID: c.ID, Name: c.Name, Scope: c.Scope, System: c.System, Interface: c.Interface,
			Remember: c.Remember, Created: timePtr(c.Created), LastUsed: timePtr(c.LastUsed)})
	}
	for _, c := range s.acc().Waiting() {
		v.Clients = append(v.Clients, accessClientView{ID: c.ID, Name: c.Name, Scope: c.Scope, System: c.System, Interface: c.Interface,
			Remember: true, Waiting: true, Created: timePtr(c.Created)})
	}
	return v
}

// faceRoutes are the routes of the window for faces.
func (s *Server) faceRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/faces", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, s.faceView())
	})
	api.HandleFunc("PUT /api/faces/consents/{owner}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Allowed *bool    `json:"allowed"`
			Panels  []string `json:"panels"`
		}
		// 32 display ids of 64 characters fit.
		if !decodeGUIMax(w, r, &body, 4<<10) {
			return
		}
		if body.Allowed == nil {
			fail(w, http.StatusBadRequest, errors.New("allowed is required"))
			return
		}
		owner := r.PathValue("owner")
		name, ok := s.programName(owner)
		if !ok {
			fail(w, http.StatusNotFound, access.ErrNotFound)
			return
		}
		if err := s.Engine.SetFaceConsent(owner, app.FaceConsent{Name: name, Allowed: *body.Allowed, Panels: body.Panels}); err != nil {
			code := http.StatusInternalServerError // it could not be saved
			var invalid face.InvalidError
			if errors.As(err, &invalid) {
				code = http.StatusBadRequest
			}
			fail(w, code, err)
			return
		}
		log.Printf("access: faces of %q allowed: %t (chosen displays: %d)", name, *body.Allowed, len(body.Panels))
		writeJSON(w, s.faceView())
	})
	api.HandleFunc("POST /api/faces/{owner}/{id}/hide", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Engine.HideFace(r.PathValue("owner"), r.PathValue("id")); err != nil {
			fail(w, http.StatusNotFound, err)
			return
		}
		writeJSON(w, s.faceView())
	})
}

// accessRoutes are the routes of the window for the paired programs and their
// faces. They answer to the token of the window only: a program can never
// decide about its own access.
func (s *Server) accessRoutes(api *http.ServeMux) {
	s.faceRoutes(api)
	api.HandleFunc("GET /api/access", func(w http.ResponseWriter, r *http.Request) {
		s.guiPolled.Store(time.Now().UnixNano())
		writeJSON(w, s.accessView())
	})
	api.HandleFunc("POST /api/access/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Allow    bool         `json:"allow"`
			Scope    access.Scope `json:"scope"`
			System   bool         `json:"system"`
			Remember bool         `json:"remember"`
		}
		if !decodeGUI(w, r, &body) {
			return
		}
		var name string
		for _, p := range s.acc().Pending() {
			if p.ID == r.PathValue("id") {
				name = p.Name
			}
		}
		if err := s.acc().Decide(r.PathValue("id"), body.Allow, body.Scope, body.System, body.Remember); err != nil {
			accessFail(w, err)
			return
		}
		// Letting a program in for faces is the consent for its faces too, so
		// the user is asked once.
		if body.Allow && body.Scope == access.Faces {
			if err := s.Engine.SetFaceConsent(r.PathValue("id"), app.FaceConsent{Name: name, Allowed: true}); err != nil {
				// The pairing stands; the user is asked at the first face.
				log.Printf("access: the consent for faces of %q could not be stored: %v", name, err)
			}
		}
		if body.Allow {
			log.Printf("access: %q allowed with %s access (system: %t, remembered: %t)", name, body.Scope, body.System, body.Remember)
		} else {
			log.Printf("access: %q refused", name)
		}
		writeJSON(w, s.accessView())
	})
	api.HandleFunc("PUT /api/access/clients/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Scope  access.Scope `json:"scope"`
			System *bool        `json:"system"`
		}
		if !decodeGUI(w, r, &body) {
			return
		}
		if r.PathValue("id") == defaultClientID {
			fail(w, http.StatusBadRequest, errors.New("the standard access always has full rights; renew it instead"))
			return
		}
		if body.Scope == "" && body.System == nil {
			fail(w, http.StatusBadRequest, errors.New("scope or system is required"))
			return
		}
		if body.Scope != "" {
			if err := s.acc().SetScope(r.PathValue("id"), body.Scope); err != nil {
				accessFail(w, err)
				return
			}
			if body.Scope == access.Read {
				s.Engine.DropFaces(r.PathValue("id")) // SetScope found it, so it is not ""
			}
		}
		if body.System != nil {
			if err := s.acc().SetSystem(r.PathValue("id"), *body.System); err != nil {
				accessFail(w, err)
				return
			}
		}
		log.Printf("access: rights of %q changed (scope %q, system %v)", s.clientName(r.PathValue("id")), body.Scope, body.System != nil && *body.System)
		writeJSON(w, s.accessView())
	})
	api.HandleFunc("DELETE /api/access/clients/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if id == defaultClientID {
			if err := s.RenewClientToken(); err != nil {
				fail(w, http.StatusConflict, err)
				return
			}
			log.Printf("access: the standard access was renewed")
			writeJSON(w, s.accessView())
			return
		}
		name := s.clientName(id)
		if err := s.revoke(id); err != nil {
			accessFail(w, err)
			return
		}
		log.Printf("access: %q revoked", name)
		writeJSON(w, s.accessView())
	})
}

func (s *Server) clientName(id string) string {
	for _, c := range s.acc().List() {
		if c.ID == id {
			return c.Name
		}
	}
	return id
}

func accessFail(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, access.ErrNotFound) {
		code = http.StatusNotFound
	}
	fail(w, code, err)
}

// decodeGUI reads a small JSON body of the window's own routes.
func decodeGUI(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeGUIMax(w, r, v, 1<<10)
}

// decodeGUIMax is decodeGUI for a body of up to limit bytes.
func decodeGUIMax(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, err)
		return false
	}
	return true
}
