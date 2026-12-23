package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/kewe87/casehud/internal/access"
	"github.com/kewe87/casehud/internal/app"
	"github.com/kewe87/casehud/internal/face"
	"github.com/kewe87/casehud/internal/lcd"
)

// exampleSpec is a face as the engine takes it.
func exampleSpec() face.Spec {
	return face.Spec{ID: "a", Name: "Example", Lease: 30 * time.Second,
		Bar: &lcd.Layout{Width: 1920, Height: 480, Widgets: []lcd.Widget{{Type: "text", W: 100, H: 40, Text: "x"}}}}
}

// faceRig is a demo server with a bar display and a clock the test moves.
type faceRig struct {
	t      *testing.T
	s      *Server
	ts     *httptest.Server
	offset atomic.Int64
}

func (r *faceRig) now() time.Time {
	return time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC).Add(time.Duration(r.offset.Load()))
}

// tick moves past the limit of one PUT per second.
func (r *faceRig) tick() { r.offset.Add(int64(1100 * time.Millisecond)) }

func newFaceAPI(t *testing.T) *faceRig {
	t.Helper()
	t.Setenv("CASEHUD_DEMO_BAR", "1")
	r := &faceRig{t: t}
	r.s, r.ts = testServerWith(t, func(e *app.Engine) { e.Now = r.now })
	return r
}

// program pairs a program and returns its id and token. A program with scope
// faces has the user's consent from the start.
func (r *faceRig) program(name, scope string) (id, tok string) {
	r.t.Helper()
	tok = pairedToken(r.t, r.s, r.ts, name, scope, false)
	return clientID(r.t, r.s, name), tok
}

func (r *faceRig) do(tok, method, path, body string) (int, string) {
	r.t.Helper()
	code, b, _ := raw(r.t, r.ts, method, path, body, withTok(tok))
	return code, b
}

// wantErr checks status and code of an error and returns its message.
func (r *faceRig) wantErr(tok, method, path, body string, status int, code string) string {
	r.t.Helper()
	got, b := r.do(tok, method, path, body)
	var e apiError
	if err := json.Unmarshal([]byte(b), &e); err != nil || got != status || e.Error.Code != code {
		r.t.Fatalf("%s %s %.100s: %d %.300s, want %d %s", method, path, body, got, b, status, code)
	}
	return e.Error.Message
}

const barLayout = `{"width":1920,"height":480,"background":"#000000","widgets":[` +
	`{"type":"value","x":0,"y":0,"w":400,"h":200,"label":"FPS","source":"Face/real_fps"},` +
	`{"type":"text","x":400,"y":0,"w":400,"h":100,"source":"Face/dlss_mode","text":"-"}]}`

const (
	faceBody     = `{"name":"Example","layouts":{"bar":` + barLayout + `}}`
	sampleValues = `{"values":[{"id":"real_fps","value":38.8,"unit":"fps"},{"id":"dlss_mode","text":"Balanced"}]}`
)

// withBackground is a PUT body with this background.
func withBackground(b64 string) string {
	return `{"name":"Example","layouts":{"bar":` + barLayout + `},"background":"` + b64 + `"}`
}

// faceState reads the answer of PUT and POST and checks its exact fields.
func faceState(t *testing.T, body string) v1FaceState {
	t.Helper()
	var keys map[string]json.RawMessage
	var st v1FaceState
	if err := json.Unmarshal([]byte(body), &keys); err != nil {
		t.Fatalf("state %s: %v", body, err)
	}
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatalf("state %s: %v", body, err)
	}
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	slices.Sort(names)
	if want := []string{"expiresInMs", "id", "panels", "reason", "state"}; !slices.Equal(names, want) {
		t.Fatalf("state fields %v, want %v", names, want)
	}
	if string(keys["panels"]) == "null" || st.ExpiresInMs < 0 {
		t.Fatalf("state %s", body)
	}
	return st
}

func TestFaceLifecycle(t *testing.T) {
	r := newFaceAPI(t)
	id, tok := r.program("Launcher", "control") // control: the user is still asked

	code, body := r.do(tok, "PUT", "/api/v1/faces/game", faceBody)
	st := faceState(t, body)
	if code != 200 || st.ID != "game" || st.State != "waiting_consent" || st.Reason != "" || len(st.Panels) != 0 || st.ExpiresInMs != 5000 {
		t.Fatalf("put: %d %s", code, body)
	}
	if err := r.s.Engine.SetFaceConsent(id, app.FaceConsent{Name: "Launcher", Allowed: true}); err != nil {
		t.Fatal(err)
	}
	code, body = r.do(tok, "POST", "/api/v1/faces/game/values", sampleValues)
	st = faceState(t, body)
	if code != 200 || st.State != "shown" || st.Reason != "" || !slices.Equal(st.Panels, []string{"us88-0"}) || st.ExpiresInMs != 5000 {
		t.Fatalf("values: %d %s", code, body)
	}

	code, body = r.do(tok, "GET", "/api/v1/faces", "")
	var list v1FaceList
	if err := json.Unmarshal([]byte(body), &list); err != nil || code != 200 || len(list.Faces) != 1 || list.Faces[0].State != "shown" {
		t.Fatalf("list: %d %s", code, body)
	}
	if want := (v1FaceDisplay{ID: "us88-0", Shape: "bar", W: 1920, H: 480}); len(list.Displays) != 1 || list.Displays[0].Name == "" ||
		list.Displays[0].ID != want.ID || list.Displays[0].Shape != want.Shape || list.Displays[0].W != want.W || list.Displays[0].H != want.H {
		t.Fatalf("displays: %s", body)
	}

	// The lease runs out by itself: time never goes below zero.
	r.offset.Add(int64(4 * time.Second))
	_, body = r.do(tok, "GET", "/api/v1/faces", "")
	if !strings.Contains(body, `"expiresInMs":1000`) {
		t.Fatalf("remaining: %s", body)
	}

	if code, body := r.do(tok, "DELETE", "/api/v1/faces/game", ""); code != 204 || body != "" {
		t.Fatalf("delete: %d %s", code, body)
	}
	r.wantErr(tok, "POST", "/api/v1/faces/game/values", sampleValues, 404, "not_found")
	if code, _ := r.do(tok, "DELETE", "/api/v1/faces/game", ""); code != 204 {
		t.Fatalf("delete again: %d", code)
	}
	_, body = r.do(tok, "GET", "/api/v1/faces", "")
	if !strings.Contains(body, `"faces":[]`) {
		t.Fatalf("after delete: %s", body)
	}
}

func TestFaceLease(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	code, body := r.do(tok, "PUT", "/api/v1/faces/a", `{"name":"A","game":"G","pid":0,"leaseSeconds":30,"layouts":{"bar":`+barLayout+`}}`)
	if st := faceState(t, body); code != 200 || st.ExpiresInMs != 30000 || st.State != "shown" {
		t.Fatalf("put: %d %s", code, body)
	}
	r.tick()
	for _, n := range []string{"0", "1", "31", "-5", "9223372036854775807"} {
		msg := r.wantErr(tok, "PUT", "/api/v1/faces/a", `{"name":"A","leaseSeconds":`+n+`,"layouts":{"bar":`+barLayout+`}}`, 400, "invalid_face")
		if !strings.HasPrefix(msg, "leaseSeconds: ") {
			t.Errorf("lease %s: %q", n, msg)
		}
		r.tick()
	}
}

func TestFaceValueNeedsOneKind(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	if code, body := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatal(code, body)
	}
	for _, v := range []string{
		`{"id":"x","value":1,"text":"a"}`,
		`{"id":"x","value":1,"text":""}`,
		`{"id":"x"}`,
		`{"id":"x","value":null}`,
		`{"id":"x","text":null}`,
		`{"id":"x","text":""}`,
		`{"id":"x","text":"a","unit":"fps"}`,
		`{"id":"x","text":"a","unit":""}`,
		`{"id":"x","unit":"fps"}`,
		`{"id":"x","value":1,"extra":2}`,
		`{"value":1}`,
		`{"id":"X","value":1}`,
		`{"id":"x","value":"1"}`,
		`{"id":"x","value":1e13}`,
		`{"id":"x","value":1e400}`,
		`null`,
		`7`,
	} {
		// a good value first: the call is taken as a whole or not at all
		msg := r.wantErr(tok, "POST", "/api/v1/faces/a/values", `{"values":[{"id":"ok","value":1},`+v+`]}`, 400, "invalid_face")
		if !strings.HasPrefix(msg, "values") {
			t.Errorf("%s: %q", v, msg)
		}
	}
	for _, body := range []string{``, `{}`, `{"values":null}`, `{"values":{}}`, `[]`, `nope`, `{"values":[],"x":1}`, `{"values":[]}{}`, `{"values":[]}]`, `null`} {
		r.wantErr(tok, "POST", "/api/v1/faces/a/values", body, 400, "invalid_face")
	}
	// An empty list only extends the lease; 0 is a value, "unit" may be left out.
	for _, body := range []string{`{"values":[]}`, `{"values":[{"id":"x","value":0}]}`} {
		if code, b := r.do(tok, "POST", "/api/v1/faces/a/values", body); code != 200 {
			t.Errorf("%s: %d %s", body, code, b)
		}
	}
	// 64 different ids and no more.
	var vs []string
	for i := range 65 {
		vs = append(vs, `{"id":"v`+strings.Repeat("a", i%25+1)+`_`+string(rune('a'+i/25))+`","value":1}`)
	}
	if msg := r.wantErr(tok, "POST", "/api/v1/faces/a/values", `{"values":[`+strings.Join(vs, ",")+`]}`, 400, "invalid_face"); !strings.HasPrefix(msg, "values") {
		t.Errorf("too many: %q", msg)
	}
	// An unknown face is 404 with good values; a malformed body is 400 first.
	r.wantErr(tok, "POST", "/api/v1/faces/other/values", sampleValues, 404, "not_found")
	r.wantErr(tok, "POST", "/api/v1/faces/other/values", `{`, 400, "invalid_face")
}

func pngB64(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.White)
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// hugePNG is a PNG of a few bytes that claims 50000x50000 pixels.
func hugePNG() string {
	chunk := func(name string, data []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
		body := append([]byte(name), data...)
		out = append(out, body...)
		return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(body))
	}
	ihdr := binary.BigEndian.AppendUint32(nil, 50000)
	ihdr = binary.BigEndian.AppendUint32(ihdr, 50000)
	ihdr = append(ihdr, 8, 6, 0, 0, 0)
	b := []byte("\x89PNG\r\n\x1a\n")
	b = append(b, chunk("IHDR", ihdr)...)
	b = append(b, chunk("IDAT", []byte{0x78, 0x9c})...)
	b = append(b, chunk("IEND", nil)...)
	return base64.StdEncoding.EncodeToString(b)
}

func TestFaceBackground(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	var jb, gb bytes.Buffer
	if err := jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 1920, 480)), nil); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gb, image.NewPaletted(image.Rect(0, 0, 4, 4), palette.Plan9), nil); err != nil {
		t.Fatal(err)
	}
	good := pngB64(t, 1920, 480)
	for name, bg := range map[string]string{
		"png":        good,
		"small png":  pngB64(t, 1, 1),
		"jpeg":       base64.StdEncoding.EncodeToString(jb.Bytes()),
		"empty=none": "",
	} {
		r.tick()
		if code, body := r.do(tok, "PUT", "/api/v1/faces/a", withBackground(bg)); code != 200 {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	over := base64.StdEncoding.EncodeToString(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 4<<20)...))
	truncated, _ := base64.StdEncoding.DecodeString(good)
	for _, tc := range []struct{ name, bg, says string }{
		{"gif", base64.StdEncoding.EncodeToString(gb.Bytes()), "PNG or JPEG"},
		{"broken base64", "!!!!", "base64"},
		{"data URL", "data:image/png;base64," + good, "data:"},
		{"no image", base64.StdEncoding.EncodeToString([]byte("hello")), "PNG or JPEG"},
		{"cut off", base64.StdEncoding.EncodeToString(truncated[:len(truncated)/2]), "damaged"},
		{"too wide", pngB64(t, 1921, 480), "1920x480"},
		{"too high", pngB64(t, 1920, 481), "1920x480"},
		{"huge header", hugePNG(), "1920x480"},
		{"over 4 MiB", over, "4 MiB"},
	} {
		r.tick()
		msg := r.wantErr(tok, "PUT", "/api/v1/faces/a", withBackground(tc.bg), 400, "invalid_face")
		if !strings.HasPrefix(msg, "background: ") || !strings.Contains(msg, tc.says) {
			t.Errorf("%s: %q", tc.name, msg)
		}
	}
}

// A second PUT within a second is refused before its background is decoded.
func TestFacePutRate(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	if code, body := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatal(code, body)
	}
	for _, body := range []string{faceBody, withBackground("!!!!")} {
		code, b, hdr := raw(t, r.ts, "PUT", "/api/v1/faces/a", body, withTok(tok))
		if code != 429 || !strings.Contains(b, `"too_fast"`) || hdr.Get("Retry-After") != "1" {
			t.Errorf("%.40s: %d %s %q", body, code, b, hdr.Get("Retry-After"))
		}
	}
	r.tick()
	r.wantErr(tok, "PUT", "/api/v1/faces/a", withBackground("!!!!"), 400, "invalid_face")
}

func TestFaceRate(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	if code, body := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatal(code, body)
	}
	for i := range 4 {
		if code, body := r.do(tok, "POST", "/api/v1/faces/a/values", sampleValues); code != 200 {
			t.Fatalf("call %d: %d %s", i+1, code, body)
		}
	}
	code, body, hdr := raw(t, r.ts, "POST", "/api/v1/faces/a/values", sampleValues, withTok(tok))
	if code != 429 || !strings.Contains(body, `"too_fast"`) || hdr.Get("Retry-After") != "1" {
		t.Fatalf("5th call: %d %s %q", code, body, hdr.Get("Retry-After"))
	}
	r.tick()
	if code, _ := r.do(tok, "POST", "/api/v1/faces/a/values", sampleValues); code != 200 {
		t.Fatalf("a second later: %d", code)
	}
}

func TestFaceTooMany(t *testing.T) {
	r := newFaceAPI(t)
	for i := range 8 {
		if _, err := r.s.Engine.PutFace("p"+string(rune('a'+i)), "p", exampleSpec()); err != nil {
			t.Fatal(err)
		}
	}
	_, tok := r.program("Launcher", "faces")
	r.wantErr(tok, "PUT", "/api/v1/faces/a", faceBody, 409, "too_many_faces")
}

func TestFaceBodyLimits(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "control")
	pad := func(body string, n int) string { return body + strings.Repeat(" ", n-len(body)) }
	// PUT may be larger than the rest, up to 6 MiB.
	if code, body := r.do(tok, "PUT", "/api/v1/faces/a", pad(faceBody, 6<<20)); code != 200 {
		t.Fatalf("6 MiB: %d %.200s", code, body)
	}
	r.tick()
	for _, n := range []int{6<<20 + 1, 7 << 20} {
		r.wantErr(tok, "PUT", "/api/v1/faces/a", pad(faceBody, n), 413, "payload_too_large")
		r.tick()
	}
	// A body that is too large in its first value, not only behind it.
	r.wantErr(tok, "PUT", "/api/v1/faces/a", withBackground(strings.Repeat("A", 7<<20)), 413, "payload_too_large")
	big := 1100 << 10
	r.wantErr(tok, "POST", "/api/v1/faces/a/values", pad(sampleValues, 64<<10+1), 413, "payload_too_large")
	r.wantErr(tok, "PATCH", "/api/v1/panels/us88-0", `{"design":"`+strings.Repeat("x", big)+`"}`, 413, "payload_too_large")

	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{"PUT", "/api/v1/faces/a", true},
		{"POST", "/api/v1/faces/a", false},
		{"DELETE", "/api/v1/faces/a", false},
		{"PUT", "/api/v1/faces", false},
		{"PUT", "/api/v1/faces/", false},
		{"PUT", "/api/v1/faces/a/values", false},
		{"PUT", "/api/v1/facesx/a", false},
		{"PUT", "/api/faces/a", false},
		{"PUT", "/api/v1/designs/faces", false},
	} {
		if got := isFacePut(tc.method, tc.path); got != tc.want {
			t.Errorf("%s %s: %t", tc.method, tc.path, got)
		}
	}
}

func TestFaceStrictJSON(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	layout := func(extra, widget string) string {
		return `{"width":1920,"height":480` + extra + `,"widgets":[{"type":"text","x":0,"y":0,"w":10,"h":10` + widget + `}]}`
	}
	for _, tc := range []struct{ body, field string }{
		{`{"name":"A","nmae":"B","layouts":{"bar":` + barLayout + `}}`, "body"},
		{`{"id":"a","name":"A","layouts":{"bar":` + barLayout + `}}`, "body"},
		{`{"name":"A","layouts":{"bar":` + barLayout + `,"square":{}}}`, "layouts"},
		{`{"name":"A","layouts":{"bar":` + layout(`,"colour":"#fff"`, "") + `}}`, "layouts.bar"},
		{`{"name":"A","layouts":{"bar":` + layout("", `,"file":"x"`) + `}}`, "layouts.bar"},
		{`{"name":"A","layouts":{"round":` + layout("", `,"file":"x"`) + `}}`, "layouts.round"},
		{`{"name":"A","layouts":{"bar":` + layout("", `,"size":"big"`) + `}}`, "layouts.bar"},
		{`{"name":"A","layouts":{"bar":[1]}}`, "layouts.bar"},
		{`{"name":"A","layouts":7}`, "layouts"},
		{`{"name":"A","layouts":{}}`, "layouts"},
		{`{"name":"A"}`, "layouts"},
		{`{"name":7,"layouts":{"bar":` + barLayout + `}}`, "name"},
		{`{"layouts":{"bar":` + barLayout + `}}`, "name"},
		{`{"name":"A","pid":-1,"layouts":{"bar":` + barLayout + `}}`, "pid"},
		{`{"name":"A","pid":1.5,"layouts":{"bar":` + barLayout + `}}`, "pid"},
		{`{"name":"A","game":"a\u0000","layouts":{"bar":` + barLayout + `}}`, "game"},
		{`{"name":"A","layouts":{"bar":{"width":100,"height":100,"widgets":[]}}}`, "layouts.bar"},
		{faceBody + `{}`, "body"},
		{faceBody + `x`, "body"},
		{faceBody + `}`, "body"},
		{``, "body"},
		{`[]`, "body"},
		{`{`, "body"},
	} {
		r.tick()
		msg := r.wantErr(tok, "PUT", "/api/v1/faces/a", tc.body, 400, "invalid_face")
		if !strings.HasPrefix(msg, tc.field+": ") || strings.Contains(msg, "Go ") {
			t.Errorf("%.120s: %q, want field %s", tc.body, msg, tc.field)
		}
	}
	// The 6 MiB are for the background: a layout expands in memory.
	r.tick()
	big := `{"name":"A","layouts":{"bar":{` + strings.Repeat(" ", maxFaceLayout) + `}}}`
	if msg := r.wantErr(tok, "PUT", "/api/v1/faces/a", big, 400, "invalid_face"); msg != "layouts: larger than 1 MiB" {
		t.Errorf("big layouts: %q", msg)
	}
	// Ids in the path, on every route that has one.
	for _, id := range []string{"A", "a.b", strings.Repeat("a", 33), "a%2Fb"} {
		r.tick()
		for _, tc := range [][3]string{{"PUT", "", faceBody}, {"POST", "/values", sampleValues}, {"DELETE", "", ""}} {
			if msg := r.wantErr(tok, tc[0], "/api/v1/faces/"+id+tc[1], tc[2], 400, "invalid_face"); !strings.HasPrefix(msg, "id: ") {
				t.Errorf("%s %s: %q", tc[0], id, msg)
			}
		}
	}
}

// What the app itself saves and exports is a valid face layout: the strictness
// does not break the design format.
func TestFaceAcceptsAppDesigns(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	n := map[string]int{}
	for _, d := range r.s.Engine.Store.Designs() {
		l, err := r.s.Engine.Store.Design(d.ID)
		if err != nil {
			t.Fatal(err)
		}
		shape := ""
		switch {
		case l.Width == 1920 && l.Height == 480:
			shape = "bar"
		case l.Width == 480 && l.Height == 480:
			shape = "round"
		default:
			continue
		}
		// GET of the API is what the editor works on and exports; saving
		// writes the same fields.
		code, exported, _ := raw(t, r.ts, "GET", "/api/v1/designs/"+d.ID, "", withTok("client"))
		if code != 200 {
			t.Fatal(code, exported)
		}
		r.tick()
		if code, body := r.do(tok, "PUT", "/api/v1/faces/a", `{"name":"A","layouts":{"`+shape+`":`+exported+`}}`); code != 200 {
			t.Errorf("design %s (%s): %d %s", d.ID, shape, code, body)
		}
		n[shape]++
	}
	if n["bar"] == 0 || n["round"] == 0 {
		t.Fatalf("checked %v", n)
	}
	// Every field of the format, filled.
	full := `{"name":"n","round":false,"lang":"de","set":"neon","scanlines":true,"width":1920,"height":480,"interval_ms":1000,` +
		`"history_size":90,"lhm_url":"http://example.invalid/data.json","background":"#000000","panel":"#111111","foreground":"#ffffff",` +
		`"muted":"#888888","accent":"#00ffff","widgets":[{"type":"gauge","x":0,"y":0,"w":400,"h":400,"label":"l","source":"Face/a",` +
		`"unit":"u","decimals":1,"min":0,"max":100,"warn":80,"crit":90,"invert":true,"color":"#ff0000","thickness":0.1,"glow":true,` +
		`"smooth":true,"ring_only":false,"tint":true,"segments":10,"ticks":10,"sweep":270,"align":"center","uniform":false,"value_size":40,` +
		`"auto_decimals":true,"sub_source":"Face/b","sub_unit":"u","sub_decimals":1,"icon":"fan","style":"clean","color2":"#00ff00",` +
		`"speed":1,"inline":"","text":"t","size":20}]}`
	r.tick()
	if code, body := r.do(tok, "PUT", "/api/v1/faces/a", `{"name":"A","layouts":{"bar":`+full+`}}`); code != 200 {
		t.Errorf("all fields: %d %s", code, body)
	}
}

func TestFacesAreSeparate(t *testing.T) {
	r := newFaceAPI(t)
	a, tokA := r.program("A", "faces")
	_, tokB := r.program("B", "faces")
	if code, body := r.do(tokA, "PUT", "/api/v1/faces/game", faceBody); code != 200 {
		t.Fatal(code, body)
	}
	if _, body := r.do(tokB, "GET", "/api/v1/faces", ""); !strings.Contains(body, `"faces":[]`) {
		t.Errorf("B sees: %s", body)
	}
	r.wantErr(tokB, "POST", "/api/v1/faces/game/values", sampleValues, 404, "not_found")
	if code, _ := r.do(tokB, "DELETE", "/api/v1/faces/game", ""); code != 204 || !hasFace(r.s, a) {
		t.Errorf("B deleting: %d, face of A %t", code, hasFace(r.s, a))
	}
	// The window's token is no program.
	for _, tc := range [][3]string{{"PUT", "/api/v1/faces/game", faceBody}, {"POST", "/api/v1/faces/game/values", sampleValues}, {"DELETE", "/api/v1/faces/game", ""}} {
		r.wantErr("secret", tc[0], tc[1], tc[2], 403, "forbidden")
	}
	if code, body := r.do("secret", "GET", "/api/v1/faces", ""); code != 200 || strings.TrimSpace(body) != `{"faces":[],"displays":[]}` {
		t.Errorf("window list: %d %s", code, body)
	}
	if !hasFace(r.s, a) || hasFace(r.s, "gui") {
		t.Error("the window changed a face")
	}
}

// A program the user allowed no display, or refused, sees no display.
func TestFaceDisplaysOfTheProgram(t *testing.T) {
	r := newFaceAPI(t)
	id, tok := r.program("A", "faces")
	if err := r.s.Engine.SetFaceConsent(id, app.FaceConsent{Name: "A", Allowed: false}); err != nil {
		t.Fatal(err)
	}
	if _, body := r.do(tok, "GET", "/api/v1/faces", ""); !strings.Contains(body, `"displays":[]`) {
		t.Errorf("refused: %s", body)
	}
	code, body := r.do(tok, "PUT", "/api/v1/faces/game", faceBody)
	if st := faceState(t, body); code != 200 || st.State != "hidden" || st.Reason != "off" {
		t.Errorf("refused put: %d %s", code, body)
	}
}

func TestFacesNotForMCP(t *testing.T) {
	r := newFaceAPI(t)
	setMCP(t, r.s, true)
	_, tok, err := r.s.acc().Mint("AI", access.Control, false, access.MCP, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][3]string{{"GET", "/api/v1/faces", ""}, {"PUT", "/api/v1/faces/a", faceBody},
		{"POST", "/api/v1/faces/a/values", sampleValues}, {"DELETE", "/api/v1/faces/a", ""}} {
		r.wantErr(tok, tc[0], tc[1], tc[2], 403, "not_for_mcp")
	}
	if len(r.s.Engine.Faces("")) != 0 {
		t.Error("a face got through")
	}
}

func TestFaceAreaOff(t *testing.T) {
	r := newFaceAPI(t)
	id, tok := r.program("A", "faces")
	if code, body := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatal(code, body)
	}
	display := func(on bool) {
		t.Helper()
		m := r.s.Engine.Modules()
		m.Display = on
		if err := r.s.Engine.SetModules(m); err != nil {
			t.Fatal(err)
		}
	}
	display(false)
	if hasFace(r.s, id) {
		t.Error("the face stays while the area is off")
	}
	r.tick()
	r.wantErr(tok, "PUT", "/api/v1/faces/a", faceBody, 409, "area_off")
	r.wantErr(tok, "POST", "/api/v1/faces/a/values", sampleValues, 409, "area_off")
	if code, body := r.do(tok, "GET", "/api/v1/faces", ""); code != 200 || strings.TrimSpace(body) != `{"faces":[],"displays":[]}` {
		t.Errorf("list: %d %s", code, body)
	}
	if code, _ := r.do(tok, "DELETE", "/api/v1/faces/a", ""); code != 204 {
		t.Errorf("delete: %d", code)
	}
	display(true)
	if hasFace(r.s, id) {
		t.Error("the face came back by itself")
	}
	if code, body := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Errorf("after switching on: %d %s", code, body)
	}
	// The area is switched off between the gate and the engine: no face.
	r.tick()
	r.s.faceSeam = func(after bool) {
		if !after {
			display(false)
		}
	}
	r.wantErr(tok, "PUT", "/api/v1/faces/a", faceBody, 409, "area_off")
	if hasFace(r.s, id) {
		t.Error("a face got past the switch")
	}
}

// A right that is lost while a request runs: the face is dropped and the answer
// is the one of the gate. "before" is the moment between the gate and the
// engine, where the change has already dropped what there was; "after" is
// between the engine and the second check.
func TestFaceRightLostDuringTheRequest(t *testing.T) {
	for _, tc := range []struct {
		name, scope string // scope "" = the standard access
		lose        func(r *faceRig, id string)
		code        string
	}{
		{"revoked", "faces", func(r *faceRig, id string) {
			if err := r.s.revoke(id); err != nil {
				t.Error(err)
			}
		}, "revoked"},
		{"control to read", "control", func(r *faceRig, id string) {
			if code, body := gui(t, r.ts, "PUT", "/api/access/clients/"+id, `{"scope":"read"}`, nil); code != 200 {
				t.Error(code, body)
			}
		}, "insufficient_scope"},
		{"standard access renewed", "", func(r *faceRig, _ string) {
			if err := r.s.RenewClientToken(); err != nil {
				t.Error(err)
			}
		}, "unauthorized"},
		{"API off", "faces", func(r *faceRig, _ string) { setAPI(t, r.s, false) }, "api_disabled"},
		{"API off, standard access", "", func(r *faceRig, _ string) { setAPI(t, r.s, false) }, "api_disabled"},
	} {
		for _, call := range []struct {
			name  string
			after bool
			post  bool
		}{{"put/before", false, false}, {"put/after", true, false}, {"values/before", false, true}, {"values/after", true, true}} {
			t.Run(tc.name+"/"+call.name, func(t *testing.T) {
				r := newFaceAPI(t)
				id, tok := defaultClientID, "client"
				if tc.scope != "" {
					id, tok = r.program("A", tc.scope)
				}
				if err := r.s.Engine.SetFaceConsent(id, app.FaceConsent{Allowed: true}); err != nil {
					t.Fatal(err)
				}
				method, path, body := "PUT", "/api/v1/faces/a", faceBody
				if call.post {
					if code, b := r.do(tok, method, path, body); code != 200 {
						t.Fatal(code, b)
					}
					method, path, body = "POST", path+"/values", sampleValues
				}
				lost := false
				r.s.faceSeam = func(after bool) {
					if after == call.after && !lost {
						lost = true
						tc.lose(r, id)
					}
				}
				r.wantErr(tok, method, path, body, 403, tc.code)
				if !lost || hasFace(r.s, id) {
					t.Errorf("seam reached %t, face left %t", lost, hasFace(r.s, id))
				}
			})
		}
	}
}

// The log has the program and the id, never the name of a face: one line when a
// face is registered or ended, and at most one per program in 10 s.
func TestFaceLogging(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	logs := capturedLog(t)
	body := strings.Replace(faceBody, `{"name":"Example"`, `{"name":"Secretname","leaseSeconds":30`, 1)
	put := func(body string) {
		t.Helper()
		r.tick()
		if code, b := r.do(tok, "PUT", "/api/v1/faces/a", body); code != 200 {
			t.Fatal(code, b)
		}
	}
	remove := func() {
		t.Helper()
		if code, b := r.do(tok, "DELETE", "/api/v1/faces/a", ""); code != 204 {
			t.Fatal(code, b)
		}
	}
	later := func() { r.offset.Add(int64(10 * time.Second)) }
	lines := func(want int, what string) {
		t.Helper()
		if n := strings.Count(logs.String(), "api: "); n != want {
			t.Fatalf("%s: %d lines, want %d:\n%s", what, n, want, logs.String())
		}
	}

	for range 3 {
		put(body)
	}
	if code, b := r.do(tok, "POST", "/api/v1/faces/a/values", sampleValues); code != 200 {
		t.Fatal(code, b)
	}
	r.do(tok, "GET", "/api/v1/faces", "")
	lines(1, "first put and repeats")
	if !strings.Contains(logs.String(), `api: PUT /api/v1/faces/a by "Launcher" (paired)`) {
		t.Fatalf("line: %s", logs.String())
	}
	later()
	put(strings.Replace(body, "Secretname", "Othername", 1))
	lines(1, "another name")
	later()
	remove()
	lines(2, "delete")
	if !strings.Contains(logs.String(), `api: DELETE /api/v1/faces/a by "Launcher" (paired)`) {
		t.Fatalf("line: %s", logs.String())
	}
	later()
	remove()
	lines(2, "delete of nothing")
	put(body)
	lines(3, "a new face")
	for range 5 {
		remove()
		put(body)
	}
	lines(3, "putting and ending within 10 s")
	later()
	remove()
	lines(4, "10 s later")
	for _, content := range []string{"Secretname", "Othername", "Balanced", "38.8", "real_fps", "widgets", "Face/"} {
		if strings.Contains(logs.String(), content) {
			t.Errorf("%q in the log", content)
		}
	}
}

// slow is a request whose body stops after one byte until finish sends the rest.
type slow struct {
	t    *testing.T
	conn net.Conn
	rest string
}

func (r *faceRig) slow(tok, method, path, body string) *slow {
	r.t.Helper()
	addr := r.ts.Listener.Addr().String()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: %s\r\nX-Token: %s\r\nContent-Length: %d\r\n\r\n%s",
		method, path, addr, tok, len(body), body[:1]); err != nil {
		r.t.Fatal(err)
	}
	return &slow{r.t, conn, body[1:]}
}

// answer reads the response without sending more.
func (s *slow) answer() (int, string) {
	s.t.Helper()
	resp, err := http.ReadResponse(bufio.NewReader(s.conn), nil)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func (s *slow) finish() (int, string) {
	s.t.Helper()
	if _, err := io.WriteString(s.conn, s.rest); err != nil {
		s.t.Fatal(err)
	}
	return s.answer()
}

// eventually waits for something the server does on its own.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("never: " + what)
		}
	}
}

// busy waits until n PUTs hold a place.
func (r *faceRig) busy(n int) {
	r.t.Helper()
	eventually(r.t, fmt.Sprintf("%d PUTs in work", n), func() bool { return r.s.facePutsBusy() == n })
}

// One PUT of a program at a time and four in all; the others are refused
// before their body is read.
func TestFacePutPlaces(t *testing.T) {
	r := newFaceAPI(t)
	var toks []string
	for _, name := range []string{"A", "B", "C", "D", "E"} {
		_, tok := r.program(name, "faces")
		toks = append(toks, tok)
	}
	first := r.slow(toks[0], "PUT", "/api/v1/faces/a", faceBody)
	r.busy(1)
	r.tick() // not the rate: the place
	refused := func(tok string) {
		t.Helper()
		// Nothing of the body is sent beyond one byte: the answer does not wait
		// for it.
		code, b := r.slow(tok, "PUT", "/api/v1/faces/a", faceBody).answer()
		if code != 429 || !strings.Contains(b, `"too_fast"`) {
			t.Errorf("%d %s", code, b)
		}
		code, b, hdr := raw(t, r.ts, "PUT", "/api/v1/faces/a", faceBody, withTok(tok))
		if code != 429 || hdr.Get("Retry-After") != "1" {
			t.Errorf("%d %s %q", code, b, hdr.Get("Retry-After"))
		}
	}
	refused(toks[0])
	held := []*slow{first}
	for _, tok := range toks[1:4] {
		held = append(held, r.slow(tok, "PUT", "/api/v1/faces/a", faceBody))
	}
	r.busy(4)
	refused(toks[4])
	if code, b := held[0].finish(); code != 200 {
		t.Fatalf("the first: %d %s", code, b)
	}
	r.busy(3)
	// The refusals did not count for E.
	if code, b := r.do(toks[4], "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Errorf("a free place: %d %s", code, b)
	}
	for _, h := range held[1:] {
		if code, b := h.finish(); code != 200 {
			t.Errorf("held: %d %s", code, b)
		}
	}
	r.busy(0)
}

// A PUT that was refused counts for the rate; one refused for the rate does
// not, so a program that tries again is let in after a second.
func TestFaceRefusedPutCounts(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	_, other := r.program("Other", "faces")
	r.wantErr(tok, "PUT", "/api/v1/faces/a", `{`, 400, "invalid_face")
	for range 3 {
		r.offset.Add(int64(300 * time.Millisecond))
		r.wantErr(tok, "PUT", "/api/v1/faces/a", faceBody, 429, "too_fast")
	}
	r.offset.Add(int64(100 * time.Millisecond))
	if code, b := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatalf("a second after the refused body: %d %s", code, b)
	}
	// A launcher whose face is gone puts it again once.
	if code, _ := r.do(tok, "DELETE", "/api/v1/faces/a", ""); code != 204 {
		t.Fatal(code)
	}
	r.wantErr(tok, "POST", "/api/v1/faces/a/values", sampleValues, 404, "not_found")
	r.wantErr(tok, "PUT", "/api/v1/faces/a", faceBody, 429, "too_fast")
	r.tick()
	if code, b := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatalf("put again: %d %s", code, b)
	}
	// What is kept per program goes again.
	r.tick()
	if code, b := r.do(other, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatal(code, b)
	}
	if n := r.s.facePutsKept(); n != 1 {
		t.Errorf("%d programs kept", n)
	}
}

// The engine's own limit still spares the decoding: it counts from the moment a
// face was taken, which a slow upload puts later than the API's.
func TestFacePutRateOfTheEngine(t *testing.T) {
	r := newFaceAPI(t)
	id, tok := r.program("Launcher", "faces")
	if _, err := r.s.Engine.PutFace(id, "Launcher", exampleSpec()); err != nil {
		t.Fatal(err)
	}
	r.wantErr(tok, "PUT", "/api/v1/faces/a", withBackground("!!!!"), 429, "too_fast")
}

// A body that does not come does not hold a place for long, and the deadline
// does not outlive the request.
func TestFacePutReadDeadline(t *testing.T) {
	r := newFaceAPI(t)
	r.s.faceReadWait = 300 * time.Millisecond
	_, tok := r.program("Launcher", "faces")
	code, b := r.slow(tok, "PUT", "/api/v1/faces/a", faceBody).answer()
	if code != 400 || !strings.Contains(b, `"invalid_face"`) || !strings.Contains(b, "body: ") {
		t.Fatalf("slow body: %d %s", code, b)
	}
	r.busy(0)

	client := &http.Client{Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	call := func(method, path, body string) (reused bool) {
		t.Helper()
		ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
			GotConn: func(c httptrace.GotConnInfo) { reused = c.Reused },
		})
		req, _ := http.NewRequestWithContext(ctx, method, r.ts.URL+path, strings.NewReader(body))
		req.Header.Set("X-Token", tok)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", method, resp.StatusCode, out)
		}
		return reused
	}
	r.tick()
	call("PUT", "/api/v1/faces/a", faceBody)
	time.Sleep(600 * time.Millisecond)
	if !call("GET", "/api/v1/faces", "") {
		t.Error("the connection was not kept")
	}
}

// A request of the old standard access that is still being read when the token
// is renewed does not touch the face of the new one.
func TestFaceOldRequestKeepsTheNewFace(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{"PUT", "/api/v1/faces/a", faceBody},
		{"POST", "/api/v1/faces/new/values", sampleValues},
	} {
		t.Run(tc.method, func(t *testing.T) {
			r := newFaceAPI(t)
			if err := r.s.Engine.SetFaceConsent(defaultClientID, app.FaceConsent{Allowed: true}); err != nil {
				t.Fatal(err)
			}
			old := r.slow("client", tc.method, tc.path, tc.body)
			if tc.method == "PUT" {
				r.busy(1)
			} else {
				r.valuesBusy(1)
			}
			if err := r.s.RenewClientToken(); err != nil {
				t.Fatal(err)
			}
			spec := exampleSpec()
			spec.ID = "new"
			if _, err := r.s.Engine.PutFace(defaultClientID, "new", spec); err != nil {
				t.Fatal(err)
			}
			r.tick()
			code, b := old.finish()
			if code != 403 || !strings.Contains(b, `"unauthorized"`) {
				t.Errorf("old request: %d %s", code, b)
			}
			if fs := r.s.Engine.Faces(defaultClientID); len(fs) != 1 || fs[0].ID != "new" {
				t.Errorf("faces: %+v", fs)
			}
		})
	}
}

// putLater sends a PUT in the background and gives its status, 0 if the
// request was given up.
func (r *faceRig) putLater(ctx context.Context, tok, body string) <-chan int {
	done := make(chan int, 1)
	req, _ := http.NewRequestWithContext(ctx, "PUT", r.ts.URL+"/api/v1/faces/a", strings.NewReader(body))
	req.Header.Set("X-Token", tok)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- 0
			return
		}
		resp.Body.Close()
		done <- resp.StatusCode
	}()
	return done
}

// Backgrounds are decoded one at a time, and a request that is given up does
// not wait for its turn.
func TestFaceDecodeTurns(t *testing.T) {
	r := newFaceAPI(t)
	id, tok := r.program("Launcher", "faces")
	body := withBackground(pngB64(t, 8, 8))

	faceDecoding <- struct{}{} // another program's background is being decoded
	taken := true
	defer func() {
		if taken {
			<-faceDecoding
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	gone := r.putLater(ctx, tok, body)
	r.busy(1)
	select {
	case code := <-gone:
		t.Fatalf("answered while another decodes: %d", code)
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	<-gone
	r.busy(0) // the handler left while the turn is still taken

	r.tick()
	waiting := r.putLater(context.Background(), tok, body)
	select {
	case code := <-waiting:
		t.Fatalf("answered while another decodes: %d", code)
	case <-time.After(300 * time.Millisecond):
	}
	if hasFace(r.s, id) {
		t.Fatal("a face without its turn")
	}
	<-faceDecoding
	taken = false
	if code := <-waiting; code != 200 || !hasFace(r.s, id) {
		t.Fatalf("after its turn: %d", code)
	}
}

// A list is measured before it is unpacked into widgets, whatever the case of
// its name and however often it is given.
func TestFaceManyWidgets(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	list := func(n int, item string) string {
		return "[" + strings.TrimSuffix(strings.Repeat(item+",", n), ",") + "]"
	}
	const widget = `{"type":"text","x":0,"y":0,"w":10,"h":10}`
	layout := func(rest string) string {
		return `{"name":"A","layouts":{"bar":{"width":1920,"height":480,` + rest + `}}}`
	}
	if code, b := r.do(tok, "PUT", "/api/v1/faces/a", layout(`"widgets":`+list(64, widget))); code != 200 {
		t.Fatalf("64 widgets: %d %s", code, b)
	}
	for _, rest := range []string{
		`"widgets":` + list(65, `{"nope":1}`), // refused before the widgets are read
		`"Widgets":` + list(65, widget),
		`"widgets":` + list(65, widget) + `,"widgets":` + list(1, widget),
		`"widgets":` + list(1, widget) + `,"WIDGETS":` + list(65, `{}`),
		`"widgets":[{"type":` + list(65, `1`) + `}]`,
	} {
		r.tick()
		msg := r.wantErr(tok, "PUT", "/api/v1/faces/a", layout(rest), 400, "invalid_face")
		if !strings.HasPrefix(msg, "layouts.bar: ") || !strings.Contains(msg, "list of more than 64") {
			t.Errorf("%.60s: %q", rest, msg)
		}
	}
}

// scanJPEG is a progressive grey JPEG of 8x8 pixels with n scans. extra goes
// between the first marker and the rest.
func scanJPEG(n int, extra []byte) []byte {
	segment := func(marker byte, data ...byte) []byte {
		return append([]byte{0xff, marker, 0, byte(len(data) + 2)}, data...)
	}
	table := func(class byte) []byte { // one code of one bit for the symbol 0
		data := append([]byte{class, 1}, make([]byte, 15)...)
		return segment(0xc4, append(data, 0)...)
	}
	b := append([]byte{0xff, 0xd8}, extra...)
	b = append(b, segment(0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...)...)...)
	b = append(b, segment(0xc2, 8, 0, 8, 0, 8, 1, 1, 0x11, 0)...)
	b = append(b, table(0x00)...)
	b = append(b, table(0x10)...)
	for i := range n {
		spectrum := []byte{0, 0}
		if i > 0 {
			spectrum = []byte{1, 63}
		}
		b = append(b, segment(0xda, 1, 1, 0, spectrum[0], spectrum[1], 0)...)
		b = append(b, 0x7f)
	}
	return append(b, 0xff, 0xd9)
}

func TestFaceJpegScans(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	send := func(pic []byte) (int, string) {
		r.tick()
		return r.do(tok, "PUT", "/api/v1/faces/a", withBackground(base64.StdEncoding.EncodeToString(pic)))
	}
	markers := bytes.Repeat([]byte{0xff, 0xda, 0xff, 0x00}, 40)
	inSegment := append([]byte{0xff, 0xe1, 0, byte(len(markers) + 2)}, markers...)
	behind := append(scanJPEG(32, nil), bytes.Repeat([]byte{0xff, 0xda, 0, 2}, 40)...)
	for name, pic := range map[string][]byte{
		"32 scans":              scanJPEG(32, nil),
		"markers in a segment":  scanJPEG(32, inSegment),
		"markers behind it":     behind,
		"filled and stray data": scanJPEG(32, []byte{0x00, 0x12, 0xff, 0x00, 0xff, 0xff, 0xfe, 0, 4, 0xff, 0xda}),
	} {
		if _, err := jpeg.Decode(bytes.NewReader(pic)); err != nil {
			t.Fatalf("%s: the test picture does not decode: %v", name, err)
		}
		if code, b := send(pic); code != 200 {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
	// Fill bytes before a marker do not hide it.
	filled := bytes.ReplaceAll(scanJPEG(33, nil), []byte{0xff, 0xda}, []byte{0xff, 0xff, 0xff, 0xda})
	for name, pic := range map[string][]byte{"33 scans": scanJPEG(33, nil), "filled": filled, "stray": scanJPEG(33, []byte{0x12, 0x34})} {
		code, b := send(pic)
		if code != 400 || !strings.Contains(b, "background: a JPEG with more than 32 scans") {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
}

func TestFaceExpiry(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	if code, b := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatal(code, b)
	}
	r.offset.Add(int64(5*time.Second - time.Millisecond))
	if _, b := r.do(tok, "GET", "/api/v1/faces", ""); !strings.Contains(b, `"expiresInMs":1,`) && !strings.Contains(b, `"expiresInMs":1}`) {
		t.Errorf("just before the end: %s", b)
	}
	r.offset.Add(int64(time.Millisecond))
	if _, b := r.do(tok, "GET", "/api/v1/faces", ""); !strings.Contains(b, `"faces":[]`) {
		t.Errorf("at the end: %s", b)
	}
	// A state taken a moment before the end and answered after it.
	if st := r.s.toV1FaceState(app.FaceState{Until: r.now().Add(-time.Second)}); st.ExpiresInMs != 0 {
		t.Errorf("after the end: %d", st.ExpiresInMs)
	}
}

func TestFacePidMustRun(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows can tell")
	}
	r := newFaceAPI(t)
	id, tok := r.program("Launcher", "faces")
	with := func(pid int) string {
		return strings.Replace(faceBody, `{"name":"Example"`, `{"name":"Example","pid":`+strconv.Itoa(pid), 1)
	}
	if msg := r.wantErr(tok, "PUT", "/api/v1/faces/a", with(0x7ffffff0), 400, "invalid_face"); !strings.HasPrefix(msg, "pid: ") {
		t.Errorf("%q", msg)
	}
	if hasFace(r.s, id) {
		t.Error("a face of an ended process")
	}
	r.tick()
	if code, b := r.do(tok, "PUT", "/api/v1/faces/a", with(os.Getpid())); code != 200 {
		t.Errorf("a running process: %d %s", code, b)
	}
}

// Only the routes that are count as a change of the display area.
func TestFaceAreaOfTheRoutes(t *testing.T) {
	for _, tc := range []struct{ method, path, want string }{
		{"PUT", "/api/v1/faces/a", "display"},
		{"POST", "/api/v1/faces/a/values", "display"},
		{"DELETE", "/api/v1/faces/a", ""},
		{"GET", "/api/v1/faces", ""},
		{"PUT", "/api/v1/faces/a/nothing", ""},
		{"PUT", "/api/v1/faces/a/values", ""},
		{"POST", "/api/v1/faces/a", ""},
		{"POST", "/api/v1/faces/a/b/values", ""},
		{"PUT", "/api/v1/faces/", ""},
	} {
		if got := areaOf(tc.method, tc.path); got != tc.want {
			t.Errorf("%s %s: %q", tc.method, tc.path, got)
		}
	}
}

// A launcher takes 404 or 405 as "this version has no faces".
func TestFaceUnknownRoute(t *testing.T) {
	r := newFaceAPI(t)
	_, faces := r.program("A", "faces")
	_, control := r.program("B", "control")
	for _, tok := range []string{faces, control, "client"} {
		for _, path := range []string{"/api/v1/no-such-thing/a", "/api/v1/faces/a/nothing"} {
			if code, body := r.do(tok, "PUT", path, faceBody); code != 404 && code != 405 {
				t.Errorf("PUT %s: %d %s", path, code, body)
			}
		}
	}
}

// Every list is counted before anything is unpacked, whatever stands before it:
// the count must not end where the real reading goes on.
func TestFaceListsAreCountedBeforeUnpacking(t *testing.T) {
	many := func(entry string, n int) string { return "[" + strings.Repeat(entry+",", n-1) + entry + "]" }
	widgets := `"widgets":` + many("{}", 65)
	const long, broken = "a list of more than 64 entries", "not valid JSON"
	for _, tc := range []struct{ name, layout, want string }{
		{"plain", `{` + widgets + `}`, long},
		{"number too large for a float", `{"width":1e400,` + widgets + `}`, long},
		{"negative one", `{"width":-1e400,` + widgets + `}`, long},
		{"long integer", `{"width":1` + strings.Repeat("0", 400) + `,` + widgets + `}`, long},
		{"invalid UTF-8", `{"name":"` + "\xff\xfe" + `",` + widgets + `}`, long},
		{"lone surrogate", `{"name":"\ud800",` + widgets + `}`, long},
		{"given twice, long last", `{"widgets":[{}],` + widgets + `}`, long},
		{"given twice, long first", `{` + widgets + `,"widgets":[{}]}`, long},
		{"upper case", `{"WIDGETS":` + many("{}", 65) + `}`, long},
		{"mixed case", `{"Widgets":` + many("null", 65) + `}`, long},
		{"unknown name, deep", `{"a":{"b":[[` + many("0", 65) + `]]}}`, long},
		{"list in a widget", `{"widgets":[{"x":` + many("0", 65) + `}]}`, long},
		{"data after it", `{} {` + widgets + `}`, long},
		{"too deep", `{"a":` + strings.Repeat("[", 10001) + strings.Repeat("]", 10001) + `,` + widgets + `}`, broken},
		{"cut off", `{"widgets":[{},`, broken},
		{"cut off in a word", `{"widgets":[tru`, broken},
		{"broken before it", `{"width":+1,` + widgets + `}`, broken},
	} {
		_, err := faceLayout(json.RawMessage(tc.layout), "layouts.bar")
		if err == nil || !strings.HasPrefix(err.Error(), "layouts.bar: ") || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("layout, %s: %.90v, want %s", tc.name, err, tc.want)
		}
		body := strings.Replace(tc.layout, `"widgets"`, `"values"`, -1)
		_, err = readFaceValues([]byte(body))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("values, %s: %.90v, want %s", tc.name, err, tc.want)
		}
	}
	// 64 are not too many.
	if _, err := faceLayout(json.RawMessage(`{"widgets":`+many("{}", 64)+`}`), "layouts.bar"); err != nil {
		t.Errorf("64 widgets: %v", err)
	}
	if vs, err := readFaceValues([]byte(`{"values":` + many(`{"id":"a","value":1}`, 64) + `}`)); err != nil || len(vs) != 64 {
		t.Errorf("64 values: %d %v", len(vs), err)
	}
}

// valuesBusy waits until n value calls hold a place.
func (r *faceRig) valuesBusy(n int) {
	r.t.Helper()
	eventually(r.t, fmt.Sprintf("%d value calls in work", n), func() bool { return r.s.faceValuesBusy() == n })
}

// Two value calls of a program at a time and 16 in all, apart from the places of
// the PUTs; the others are refused before their body is read.
func TestFaceValuePlaces(t *testing.T) {
	r := newFaceAPI(t)
	const path = "/api/v1/faces/a/values"
	var toks []string
	for i := range 9 {
		_, tok := r.program(fmt.Sprintf("P%d", i), "faces")
		toks = append(toks, tok)
	}
	held := []*slow{r.slow(toks[0], "POST", path, sampleValues), r.slow(toks[0], "POST", path, sampleValues)}
	r.valuesBusy(2)
	refused := func(tok string) {
		t.Helper()
		code, b := r.slow(tok, "POST", path, sampleValues).answer()
		if code != 429 || !strings.Contains(b, `"too_fast"`) {
			t.Errorf("%d %s", code, b)
		}
		code, b, hdr := raw(t, r.ts, "POST", path, sampleValues, withTok(tok))
		if code != 429 || hdr.Get("Retry-After") != "1" {
			t.Errorf("%d %s %q", code, b, hdr.Get("Retry-After"))
		}
	}
	refused(toks[0])
	for _, tok := range toks[1:8] {
		held = append(held, r.slow(tok, "POST", path, sampleValues), r.slow(tok, "POST", path, sampleValues))
	}
	r.valuesBusy(16)
	refused(toks[8])
	// A PUT has places of its own.
	if code, b := r.do(toks[8], "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Errorf("PUT while the value places are taken: %d %s", code, b)
	}
	for _, h := range held {
		if code, b := h.finish(); code != 404 {
			t.Errorf("held call: %d %s", code, b)
		}
	}
	r.valuesBusy(0)
	if n := r.s.faceValuesKept(); n != 0 {
		t.Errorf("%d programs kept", n)
	}
	r.wantErr(toks[0], "POST", path, sampleValues, 404, "not_found")
}

// A body of values that does not come does not hold a place for long.
func TestFaceValuesReadDeadline(t *testing.T) {
	r := newFaceAPI(t)
	r.s.faceReadWait = 300 * time.Millisecond
	_, tok := r.program("Launcher", "faces")
	code, b := r.slow(tok, "POST", "/api/v1/faces/a/values", sampleValues).answer()
	if code != 400 || !strings.Contains(b, `"invalid_face"`) || !strings.Contains(b, "body: ") {
		t.Fatalf("slow body: %d %s", code, b)
	}
	r.valuesBusy(0)
}

// 64 KiB hold the most one call can say: 64 values with the longest ids and
// texts, every character written as a \u escape.
func TestFaceValuesBodyLimit(t *testing.T) {
	r := newFaceAPI(t)
	_, tok := r.program("Launcher", "faces")
	const path = "/api/v1/faces/a/values"
	if code, b := r.do(tok, "PUT", "/api/v1/faces/a", faceBody); code != 200 {
		t.Fatalf("PUT: %d %s", code, b)
	}
	esc := func(s string) string {
		var out strings.Builder
		for _, u := range utf16.Encode([]rune(s)) {
			fmt.Fprintf(&out, `\u%04x`, u)
		}
		return out.String()
	}
	var vs []string
	for i := range 64 {
		id := fmt.Sprintf("v%02d_%s", i, strings.Repeat("a", 28))
		vs = append(vs, `{"`+esc("id")+`":"`+esc(id)+`","`+esc("text")+`":"`+esc(strings.Repeat("\U0001F600", 64))+`"}`)
	}
	longest := `{"` + esc("values") + `":[` + strings.Join(vs, ",") + `]}`
	t.Logf("longest call: %d bytes", len(longest))
	if len(longest) > 64<<10 {
		t.Fatalf("%d bytes", len(longest))
	}
	if code, b := r.do(tok, "POST", path, longest); code != 200 {
		t.Fatalf("longest: %d %.200s", code, b)
	}
	pad := func(n int) string { return longest + strings.Repeat(" ", n-len(longest)) }
	if code, b := r.do(tok, "POST", path, pad(64<<10)); code != 200 {
		t.Fatalf("64 KiB: %d %.200s", code, b)
	}
	if msg := r.wantErr(tok, "POST", path, pad(64<<10+1), 413, "payload_too_large"); msg != "request body is larger than 64 KiB" {
		t.Errorf("message: %q", msg)
	}
}

// A request refused for want of a place does not keep its connection open for
// a body that is held back.
func TestRefusedFaceRequestDoesNotStayOpen(t *testing.T) {
	r := newFaceAPI(t)
	r.s.faceReadWait = 300 * time.Millisecond
	id, tok := r.program("Launcher", "faces")
	if _, ok := r.s.admitFacePut(id); !ok {
		t.Fatal("no place")
	}
	for range maxValueCallsEach {
		if _, ok := r.s.admitFaceValues(id); !ok {
			t.Fatal("no place")
		}
	}
	for _, tc := range []struct{ method, path, body string }{
		{"PUT", "/api/v1/faces/a", faceBody},
		{"POST", "/api/v1/faces/a/values", sampleValues},
	} {
		s := r.slow(tok, tc.method, tc.path, tc.body)
		if code, b := s.answer(); code != 429 {
			t.Fatalf("%s: %d %s", tc.method, code, b)
		}
		_ = s.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, err := s.conn.Read(make([]byte, 1))
		var ne net.Error
		if err == nil || errors.As(err, &ne) && ne.Timeout() {
			t.Errorf("%s: the connection stays open: %v", tc.method, err)
		}
	}
}
