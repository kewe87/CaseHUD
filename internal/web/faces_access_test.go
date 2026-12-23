package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/access"
	"github.com/kewe87/casehud/internal/app"
	"github.com/kewe87/casehud/internal/face"
	"github.com/kewe87/casehud/internal/lcd"
)

// clientID is the id of the paired program with this name.
func clientID(t *testing.T, s *Server, name string) string {
	t.Helper()
	for _, c := range s.acc().List() {
		if c.Name == name {
			return c.ID
		}
	}
	t.Fatalf("no program %q", name)
	return ""
}

func putFace(t *testing.T, s *Server, owner string) {
	t.Helper()
	spec := face.Spec{ID: "a", Name: "Example", Lease: 30 * time.Second,
		Bar: &lcd.Layout{Width: 1920, Height: 480, Background: "#ff0000", IntervalMS: 250,
			Widgets: []lcd.Widget{{Type: "text", W: 100, H: 40, Text: "x", Size: 20}}}}
	if _, err := s.Engine.PutFace(owner, owner, spec); err != nil {
		t.Fatal(err)
	}
}

func hasFace(s *Server, owner string) bool { return len(s.Engine.Faces(owner)) > 0 }

// status sends a request with a token; an open stream is given up after 2 s.
func status(t *testing.T, ts *httptest.Server, method, path, tok string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, method, ts.URL+path, strings.NewReader(`{}`))
	req.Header.Set("X-Token", tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Errorf("%s %s: %v", method, path, err)
		return 0, ""
	}
	defer resp.Body.Close()
	var e apiError
	if resp.StatusCode != http.StatusOK {
		_ = json.NewDecoder(resp.Body).Decode(&e)
	}
	return resp.StatusCode, e.Error.Code + ": " + e.Error.Message
}

// A token for faces reaches the face routes and its own token, nothing else.
// Runs over the real table, so it covers every route added later.
func TestFacesTokenReachesOnlyFaces(t *testing.T) {
	s, ts := testServer(t)
	tok := pairedToken(t, s, ts, "Launcher", "faces", false)
	for _, r := range s.v1Routes() {
		method, path, _ := strings.Cut(r.Pattern, " ")
		path = strings.ReplaceAll(path, "{id}", "nope")
		if r.Scope == scopePublic || r.Pattern == "DELETE /api/v1/token" {
			continue // public needs no token; DELETE comes last
		}
		code, msg := status(t, ts, method, path, tok)
		if r.Scope == scopeFaces || r.Pattern == "GET /api/v1/token" {
			if code == http.StatusForbidden {
				t.Errorf("%s with a faces token: %d %s", r.Pattern, code, msg)
			}
		} else if code != http.StatusForbidden || !strings.HasPrefix(msg, "insufficient_scope:") ||
			strings.Contains(msg, "read access only") {
			t.Errorf("%s with a faces token: %d %s", r.Pattern, code, msg)
		}
	}
	// HEAD reaches what GET reaches, no more.
	if code, _ := status(t, ts, "HEAD", "/api/v1/status", tok); code != http.StatusForbidden {
		t.Errorf("HEAD status: %d", code)
	}
	// A path that is no route tells nothing about the areas.
	m := s.Engine.Modules()
	m.Display = false
	if err := s.Engine.SetModules(m); err != nil {
		t.Fatal(err)
	}
	if code, msg := status(t, ts, "PATCH", "/api/v1/panels/x/y", tok); code != http.StatusNotFound {
		t.Errorf("unknown path: %d %s", code, msg)
	}
	_, body, _ := raw(t, ts, "GET", "/api/v1/token", "", withTok(tok))
	if !strings.Contains(body, `"scope":"faces"`) || !strings.Contains(body, `"system":false`) {
		t.Errorf("token info: %s", body)
	}
	if code, msg := status(t, ts, "DELETE", "/api/v1/token", tok); code != http.StatusNoContent {
		t.Errorf("giving the access up: %d %s", code, msg)
	}
}

// The gate with a table of its own: it refuses whatever is not granted.
func TestGateRefusesByDefault(t *testing.T) {
	s, _ := testServer(t)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	h := s.apiHandler([]v1Route{
		{"GET /api/v1/faces", scopeFaces, ok},
		{"PUT /api/v1/faces/{id}", scopeFaces, ok},
		{"GET /api/v1/other", scopeRead, ok},
		{"POST /api/v1/other", scopeControl, ok},
		{"GET /api/v1/forgotten", "", ok},
		{"POST /api/v1/token", scopeRead, ok}, // only GET and DELETE are open to faces
		{"POST /api/v1/sys", scopeSystem, ok},
	})
	call := func(sc access.Scope, method, path string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		id := v1Identity{ID: "p", Name: "p", Scope: sc, Kind: kindPaired, Interface: access.API}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, id)))
		var e apiError
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		return w.Code, e.Error.Message
	}
	const (
		faceOnly = "this program may only show faces; "
		readOnly = "this program has read access only; "
		grant    = " (the user can grant it in CaseHUD > Settings > Access)"
	)
	for _, tc := range []struct {
		scope        access.Scope
		method, path string
		code         int
		msg          string
	}{
		{access.Faces, "GET", "/api/v1/faces", 204, ""},
		{access.Faces, "PUT", "/api/v1/faces/x", 204, ""},
		{access.Control, "GET", "/api/v1/faces", 204, ""},
		{access.Control, "PUT", "/api/v1/faces/x", 204, ""},
		{access.Read, "GET", "/api/v1/faces", 403, readOnly + "the faces or control right is needed for GET /api/v1/faces" + grant},
		{access.Read, "PUT", "/api/v1/faces/x", 403, readOnly + "the faces or control right is needed for PUT /api/v1/faces/x" + grant},
		{access.Faces, "GET", "/api/v1/other", 403, faceOnly + "read access is needed for GET /api/v1/other" + grant},
		{access.Faces, "POST", "/api/v1/other", 403, faceOnly + "control access is needed for POST /api/v1/other" + grant},
		{access.Read, "POST", "/api/v1/other", 403, readOnly + "control access is needed for POST /api/v1/other" + grant},
		{access.Faces, "POST", "/api/v1/token", 403, faceOnly + "read access is needed for POST /api/v1/token" + grant},
		// A system route names control too when that is missing as well.
		{access.Faces, "POST", "/api/v1/sys", 403, "this program lacks the system right (quit, update) and control access, which that right needs too; the user can grant both in CaseHUD > Settings > Access for POST /api/v1/sys"},
		{access.Read, "POST", "/api/v1/sys", 403, "this program lacks the system right (quit, update) and control access, which that right needs too; the user can grant both in CaseHUD > Settings > Access for POST /api/v1/sys"},
		{access.Control, "POST", "/api/v1/sys", 403, "this program lacks the system right (quit, update); the user can grant it in CaseHUD > Settings > Access for POST /api/v1/sys"},
		// Nobody can grant a route without a scope.
		{access.Faces, "GET", "/api/v1/forgotten", 403, "this route is not open to programs: GET /api/v1/forgotten"},
		{access.Control, "GET", "/api/v1/forgotten", 403, "this route is not open to programs: GET /api/v1/forgotten"},
	} {
		if code, msg := call(tc.scope, tc.method, tc.path); code != tc.code || msg != tc.msg {
			t.Errorf("%s %s %s: %d %q", tc.scope, tc.method, tc.path, code, msg)
		}
	}
	// A route without a scope is reachable by nobody.
	for _, sc := range []access.Scope{access.Read, access.Control, access.Faces} {
		if code, _ := call(sc, "GET", "/api/v1/forgotten"); code != 403 {
			t.Errorf("%s reaches a route without a scope: %d", sc, code)
		}
	}
}

// What a program gets for the scopes it names.
func TestPairingForFaces(t *testing.T) {
	s, ts := testServer(t)
	setMCP(t, s, true)
	for _, tc := range []struct {
		scopes []string
		via    string
		want   access.Scope // "" = refused with 400
		msg    string
	}{
		{[]string{"faces"}, "", access.Faces, ""},
		{[]string{"faces", "control"}, "", access.Control, ""},
		{[]string{"control", "faces", "system"}, "", access.Control, ""},
		{[]string{"read", "faces"}, "", "", "ask for faces alone, or for control"},
		{[]string{"faces", "read"}, "", "", "ask for faces alone, or for control"},
		{[]string{"faces", "system"}, "", "", "ask for faces alone, or for control"},
		{[]string{"faces"}, "mcp", "", "API interface"},
		{[]string{"root"}, "", "", "read, control, faces and system"},
	} {
		skipRateLimit(s)
		b, _ := json.Marshal(map[string]any{"name": "P", "scopes": tc.scopes, "interface": tc.via})
		code, body, _ := raw(t, ts, "POST", "/api/v1/pair", string(b), jsonHdr)
		if tc.want == "" {
			if code != 400 || !strings.Contains(body, tc.msg) || len(s.acc().Pending()) != 0 {
				t.Errorf("%v %s: %d %s", tc.scopes, tc.via, code, body)
			}
			continue
		}
		p := s.acc().Pending()
		if code != 202 || len(p) != 1 || p[0].Scope != tc.want {
			t.Errorf("%v: %d %s %+v", tc.scopes, code, body, p)
		}
		for _, r := range p {
			decide(t, ts, r.ID, false, "", false)
		}
	}
}

// The window cannot turn a request or a program into something it must not be.
func TestWindowCannotWidenFaces(t *testing.T) {
	s, ts, _ := aiServer(t)
	id := pairRequest(t, s, ts, "Launcher", "faces")
	for _, sc := range []string{"read", "control"} {
		if code, body := gui(t, ts, "POST", "/api/access/requests/"+id, `{"allow":true,"scope":"`+sc+`"}`, nil); code != 400 {
			t.Errorf("a faces request given %s: %d %s", sc, code, body)
		}
	}
	mcpID, _, err := s.acc().Mint("AI", access.Control, false, access.MCP, false)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := gui(t, ts, "PUT", "/api/access/clients/"+mcpID, `{"scope":"faces"}`, nil); code != 400 {
		t.Errorf("faces for an MCP client: %d %s", code, body)
	}
	if code, body := guiDo(t, ts, "POST", "/api/ai/claude-desktop/connect", `{"scope":"faces"}`); code != 400 {
		t.Errorf("connecting an AI app with faces: %d %s", code, body)
	}
}

// Allowing a pairing for faces is the user's consent: no second question.
func TestPairingForFacesIsConsent(t *testing.T) {
	s, ts := testServer(t)
	tok := pairedToken(t, s, ts, "Launcher", "faces", true)
	id := clientID(t, s, "Launcher")
	pairedToken(t, s, ts, "Reader", "read", false)
	pairedToken(t, s, ts, "Controller", "control", false)
	got := s.Engine.FaceConsents()
	if len(got) != 1 || got[id].Name != "Launcher" || !got[id].Allowed || len(got[id].Panels) != 0 {
		t.Fatalf("consents: %+v", got)
	}
	_, body, _ := raw(t, ts, "GET", "/api/v1/token", "", withTok(tok))
	if !strings.Contains(body, `"id":"`+id+`"`) {
		t.Fatalf("the consent is not under the id of the token: %s", body)
	}
	putFace(t, s, id)
	if st := s.Engine.Faces(id); len(st) != 1 || st[0].State == "waiting_consent" {
		t.Fatalf("asked a second time: %+v", st)
	}
	// Refused: nothing is stored.
	rid := pairRequest(t, s, ts, "Refused", "faces")
	decide(t, ts, rid, false, "", false)
	if len(s.Engine.FaceConsents()) != 1 {
		t.Fatal("a refusal stored a consent")
	}
}

// A consent that cannot be stored does not undo the pairing.
func TestPairingStandsWithoutStoredConsent(t *testing.T) {
	s, ts := testServer(t)
	for i := range 64 {
		if err := s.Engine.SetFaceConsent("other"+strings.Repeat("x", i), app.FaceConsent{}); err != nil {
			t.Fatal(err)
		}
	}
	logs := capturedLog(t)
	pairedToken(t, s, ts, "Launcher", "faces", false)
	if !strings.Contains(logs.String(), "consent") {
		t.Errorf("not logged: %s", logs.String())
	}
}

// Faces and consents end with the access; those of other programs stay.
func TestRevokeEndsFaces(t *testing.T) {
	s, ts := testServer(t)
	setMCP(t, s, true)
	pair := func(name, scope string) (id, tok string) {
		tok = pairedToken(t, s, ts, name, scope, false)
		return clientID(t, s, name), tok
	}
	consent := func(owner string) {
		if err := s.Engine.SetFaceConsent(owner, app.FaceConsent{Name: owner, Allowed: true}); err != nil {
			t.Fatal(err)
		}
	}
	consented := func(owner string) bool { _, ok := s.Engine.FaceConsents()[owner]; return ok }
	gone := func(what, owner string, faceStays, consentStays bool) {
		t.Helper()
		if hasFace(s, owner) != faceStays || consented(owner) != consentStays {
			t.Errorf("%s: face %t, consent %t", what, hasFace(s, owner), consented(owner))
		}
	}

	byUser, _ := pair("ByUser", "faces")
	bySelf, selfTok := pair("BySelf", "faces")
	toRead, _ := pair("ToRead", "control")
	stays, _ := pair("Stays", "faces")
	mcpID, _, err := s.acc().Mint("AI", access.Control, false, access.MCP, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{toRead, mcpID, defaultClientID} {
		consent(owner)
	}
	for _, owner := range []string{byUser, bySelf, toRead, stays, mcpID, defaultClientID} {
		putFace(t, s, owner)
	}

	if code, body := gui(t, ts, "DELETE", "/api/access/clients/"+byUser, "", nil); code != 200 {
		t.Fatalf("revoke: %d %s", code, body)
	}
	gone("revoked by the user", byUser, false, false)
	if code, _ := status(t, ts, "DELETE", "/api/v1/token", selfTok); code != 204 {
		t.Fatalf("self revoke: %d", code)
	}
	gone("revoked by itself", bySelf, false, false)

	// Control keeps the face, read ends it.
	if code, _ := gui(t, ts, "PUT", "/api/access/clients/"+toRead, `{"scope":"faces"}`, nil); code != 200 {
		t.Fatal(code)
	}
	gone("changed to faces", toRead, true, true)
	if code, _ := gui(t, ts, "PUT", "/api/access/clients/"+toRead, `{"scope":"read"}`, nil); code != 200 {
		t.Fatal(code)
	}
	gone("changed to read", toRead, false, true)

	if code, body := gui(t, ts, "DELETE", "/api/access/clients/"+defaultClientID, "", nil); code != 200 {
		t.Fatalf("renew: %d %s", code, body)
	}
	gone("standard access renewed", defaultClientID, false, true)
	gone("another program", stays, true, true)
	gone("another program", mcpID, true, true)

	// The API goes off: its programs' faces end, consents and MCP faces stay.
	time.Sleep(1100 * time.Millisecond) // one face per second and program
	putFace(t, s, defaultClientID)
	setAPI(t, s, false)
	gone("API off", stays, false, true)
	gone("API off, standard access", defaultClientID, false, true)
	gone("API off, MCP program", mcpID, true, true)
}

// Cancelling an allowed request that was not collected drops its consent.
func TestCancelledRequestLosesItsConsent(t *testing.T) {
	s, ts := testServer(t)
	id := pairRequest(t, s, ts, "Launcher", "faces")
	decide(t, ts, id, true, "faces", true)
	if _, ok := s.Engine.FaceConsents()[id]; !ok {
		t.Fatal("no consent")
	}
	if code, body := gui(t, ts, "DELETE", "/api/access/clients/"+id, "", nil); code != 200 {
		t.Fatalf("cancel: %d %s", code, body)
	}
	if len(s.Engine.FaceConsents()) != 0 {
		t.Fatal("the consent stays")
	}
}

// At start the consents of programs that are gone are dropped, but never
// because the list of programs could not be read.
func TestPruneFaceConsentsAtStart(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	m, err := access.Open(good, WriteSecretFile)
	if err != nil {
		t.Fatal(err)
	}
	known, _, err := m.Mint("Launcher", access.Faces, false, access.API, true)
	if err != nil {
		t.Fatal(err)
	}
	damaged := filepath.Join(dir, "damaged.json")
	if err := os.WriteFile(damaged, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	unreadable := filepath.Join(dir, "folder.json")
	if err := os.Mkdir(unreadable, 0o700); err != nil {
		t.Fatal(err)
	}
	all := []string{defaultClientID, known, "gone"}
	slices.Sort(all)
	for _, tc := range []struct {
		name, file string
		want       []string
	}{
		{"known programs", good, []string{defaultClientID, known}},
		{"no file yet", filepath.Join(dir, "none.json"), []string{defaultClientID}},
		{"damaged", damaged, all},
		{"unreadable", unreadable, all},
		{"not kept on disk", "", all},
	} {
		s, _ := testServer(t)
		for _, owner := range all {
			if err := s.Engine.SetFaceConsent(owner, app.FaceConsent{Allowed: true}); err != nil {
				t.Fatal(err)
			}
		}
		s.AccessFile = tc.file
		capturedLog(t)
		s.PruneFaceConsents()
		var got []string
		for owner := range s.Engine.FaceConsents() {
			got = append(got, owner)
		}
		slices.Sort(got)
		want := slices.Clone(tc.want)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", tc.name, got, want)
		}
	}
}
