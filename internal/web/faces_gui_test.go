package web

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kewe87/casehud/internal/face"
	"github.com/kewe87/casehud/internal/lcd"
)

// windowFaces reads what the window gets about faces.
func windowFaces(t *testing.T, body string) (v faceWindowView) {
	t.Helper()
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return v
}

// The window reads the faces, decides about a program and hides a face.
func TestFaceGUIRoutes(t *testing.T) {
	t.Setenv("CASEHUD_DEMO_BAR", "1")
	s, ts := testServer(t)
	pairedToken(t, s, ts, "Demo Launcher", "control", false) // no consent yet
	id := clientID(t, s, "Demo Launcher")
	spec := face.Spec{ID: "a", Name: "Status", Lease: 30 * time.Second,
		Bar: &lcd.Layout{Width: 1920, Height: 480, Background: "#000000",
			Widgets: []lcd.Widget{{Type: "text", W: 100, H: 40, Text: "x", Size: 20}}}}
	if _, err := s.Engine.PutFace(id, "Demo Launcher", spec); err != nil {
		t.Fatal(err)
	}

	read := func() faceWindowView {
		t.Helper()
		code, body := gui(t, ts, "GET", "/api/faces", "", nil)
		if code != 200 {
			t.Fatalf("GET /api/faces: %d %s", code, body)
		}
		return windowFaces(t, body)
	}
	v := read()
	if len(v.Faces) != 1 || v.Faces[0].Owner != id || v.Faces[0].OwnerName != "Demo Launcher" || v.Faces[0].ID != "a" ||
		v.Faces[0].State != "waiting_consent" || len(v.Consents) != 0 {
		t.Fatalf("waiting: %+v", v)
	}
	// The window polls /api/access; the faces come with it.
	_, body := gui(t, ts, "GET", "/api/access", "", nil)
	var acc struct {
		Faces faceWindowView `json:"faces"`
	}
	if err := json.Unmarshal([]byte(body), &acc); err != nil || len(acc.Faces.Faces) != 1 {
		t.Fatalf("faces in /api/access: %v %s", err, body)
	}

	code, body := gui(t, ts, "PUT", "/api/faces/consents/"+id, `{"allowed":true,"panels":[]}`, nil)
	if code != 200 {
		t.Fatalf("consent: %d %s", code, body)
	}
	v = windowFaces(t, body)
	// The name is the server's, not the caller's.
	if c := v.Consents[id]; !c.Allowed || c.Name != "Demo Launcher" || len(c.Panels) != 0 {
		t.Fatalf("consent: %+v", v.Consents)
	}
	if f := v.Faces[0]; f.State != "shown" || !slices.Equal(f.Panels, []string{"us88-0"}) {
		t.Fatalf("after allowing: %+v", f)
	}

	code, body = gui(t, ts, "PUT", "/api/faces/consents/"+id, `{"allowed":true,"panels":["tllcd-p1-i0","gone"]}`, nil)
	if code != 200 || !slices.Equal(windowFaces(t, body).Consents[id].Panels, []string{"tllcd-p1-i0", "gone"}) {
		t.Fatalf("chosen displays: %d %s", code, body)
	}
	gui(t, ts, "PUT", "/api/faces/consents/"+id, `{"allowed":true}`, nil)

	code, body = gui(t, ts, "POST", "/api/faces/"+id+"/a/hide", "", nil)
	if code != 200 {
		t.Fatalf("hide: %d %s", code, body)
	}
	if f := windowFaces(t, body).Faces[0]; f.State != "hidden" || f.Reason != "user" || len(f.Panels) != 0 {
		t.Fatalf("after hiding: %+v", f)
	}
	for _, path := range []string{"/api/faces/" + id + "/other/hide", "/api/faces/nobody/a/hide"} {
		if code, body := gui(t, ts, "POST", path, "", nil); code != 404 {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}

	// The standard access is a program too.
	code, body = gui(t, ts, "PUT", "/api/faces/consents/default", `{"allowed":false}`, nil)
	c, ok := s.Engine.FaceConsents()[defaultClientID]
	if code != 200 || !ok || c.Allowed || c.Name != defaultClientName {
		t.Errorf("default: %d %+v %s", code, c, body)
	}
}

// No decision is stored for a program that is not there, and none from a body
// that does not say what it is.
func TestFaceGUIConsentRefused(t *testing.T) {
	s, ts := testServer(t)
	pairedToken(t, s, ts, "Demo Launcher", "faces", false)
	id := clientID(t, s, "Demo Launcher")
	before := s.Engine.FaceConsents()
	for _, tc := range []struct {
		owner, body string
		code        int
	}{
		{"nobody", `{"allowed":true}`, 404},
		{"gui", `{"allowed":true}`, 404},
		{id, `{}`, 400},
		{id, `{"panels":[]}`, 400},
		{id, `{"allowed":false,"name":"Other"}`, 400},
		{id, `not json`, 400},
		{id, `{"allowed":false,"panels":[` + strings.Repeat(`"x",`, 32) + `"x"]}`, 400},
		{id, `{"allowed":false,"panels":["` + strings.Repeat("x", 65) + `"]}`, 400},
	} {
		if code, body := gui(t, ts, "PUT", "/api/faces/consents/"+tc.owner, tc.body, nil); code != tc.code {
			t.Errorf("%s %.60s: %d %s", tc.owner, tc.body, code, body)
		}
	}
	after := s.Engine.FaceConsents()
	if len(after) != len(before) || after[id].Allowed != before[id].Allowed || len(after[id].Panels) != 0 {
		t.Errorf("stored: %+v", after)
	}
}

// A program can never decide about faces: not its own and not those of others.
func TestFaceGUIRoutesRefusePrograms(t *testing.T) {
	s, ts := testServer(t)
	faces := pairedToken(t, s, ts, "Faces", "faces", false)
	control := pairedToken(t, s, ts, "Controller", "control", false)
	id := clientID(t, s, "Faces")
	putFace(t, s, id)
	for _, tok := range []string{faces, control, "client" /* api.json */, "", "wrong"} {
		for _, r := range []struct{ method, path string }{
			{"GET", "/api/faces"},
			{"PUT", "/api/faces/consents/" + id},
			{"POST", "/api/faces/" + id + "/a/hide"},
		} {
			for _, path := range []string{r.path, r.path + "?t=" + tok} {
				if code, body, _ := raw(t, ts, r.method, path, `{"allowed":false}`, withTok(tok)); code != 403 {
					t.Errorf("%s %s with a program's token: %d %s", r.method, path, code, body)
				}
			}
		}
	}
	// Nothing changed.
	if c := s.Engine.FaceConsents()[id]; !c.Allowed {
		t.Error("the consent was changed")
	}
	if f := s.Engine.Faces(id); len(f) != 1 || f[0].Reason == "user" {
		t.Errorf("the face was hidden: %+v", f)
	}
}
