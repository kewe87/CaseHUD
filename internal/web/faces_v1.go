package web

// Faces: a program registers a temporary design for the displays and sends
// values for it; see internal/face and internal/app. A face belongs to the
// program whose token put it. Everything here is input of another program:
// unknown fields are refused, a background is checked before it is decoded,
// and no error text holds more than the caller's own words.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg" // formats of a background
	_ "image/png"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/kewe87/casehud/internal/access"
	"github.com/kewe87/casehud/internal/app"
	"github.com/kewe87/casehud/internal/face"
	"github.com/kewe87/casehud/internal/lcd"
)

const (
	maxFaceBody   = 6 << 20      // PUT /faces/{id}: it carries the background
	maxFaceLayout = maxBodyBytes // its layouts, as much as a design may have
	maxBackground = 4 << 20      // decoded from base64

	maxBackgroundW, maxBackgroundH = 1920, 480
)

func (s *Server) faceRoutesV1() []v1Route {
	return []v1Route{
		{"PUT /api/v1/faces/{id}", scopeFaces, s.v1PutFace},
		{"POST /api/v1/faces/{id}/values", scopeFaces, s.v1PostFaceValues},
		{"DELETE /api/v1/faces/{id}", scopeFaces, s.v1DeleteFace},
		{"GET /api/v1/faces", scopeFaces, s.v1Faces},
	}
}

// v1FaceHead is what PUT /faces/{id} takes besides the layouts.
type v1FaceHead struct {
	Name         string `json:"name"`
	Game         string `json:"game,omitempty"`
	PID          int    `json:"pid,omitempty"`
	LeaseSeconds *int   `json:"leaseSeconds,omitempty"` // 2 to 30, 5 without
	Background   string `json:"background,omitempty"`   // PNG or JPEG in base64
}

// v1FacePut is the body of PUT /faces/{id} as the description shows it. The
// layouts are read one by one, so that an error can name the one it is in.
type v1FacePut struct {
	v1FaceHead
	Layouts v1FaceLayouts `json:"layouts"`
}

type v1FaceLayouts struct {
	Bar   *lcd.Layout `json:"bar,omitempty"`   // 1920x480
	Round *lcd.Layout `json:"round,omitempty"` // 480x480
}

// v1FaceValue is one value of a face: a number or a text.
type v1FaceValue struct {
	ID    string   `json:"id"`
	Value *float64 `json:"value,omitempty"`
	Unit  *string  `json:"unit,omitempty"`
	Text  *string  `json:"text,omitempty"`
}

// v1FaceValues is the body of POST /faces/{id}/values.
type v1FaceValues struct {
	Values []v1FaceValue `json:"values"`
}

// v1FaceState is a face as its program sees it.
type v1FaceState struct {
	ID          string   `json:"id"`
	State       string   `json:"state"`
	Reason      string   `json:"reason"`
	Panels      []string `json:"panels"`
	ExpiresInMs int64    `json:"expiresInMs"`
}

// v1FaceDisplay is a display the program may show faces on.
type v1FaceDisplay struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Shape string `json:"shape"` // bar or round
	W     int    `json:"w"`
	H     int    `json:"h"`
}

// v1FaceList is the answer of GET /faces.
type v1FaceList struct {
	Faces    []v1FaceState   `json:"faces"`
	Displays []v1FaceDisplay `json:"displays"`
}

// isFaceWrite names the two requests that put something on the displays.
func isFaceWrite(method, path string) bool {
	return isFacePut(method, path) || isFaceValues(method, path)
}

// isFaceValues names POST /api/v1/faces/{id}/values, with a smaller body.
func isFaceValues(method, path string) bool {
	id, ok := strings.CutPrefix(path, "/api/v1/faces/")
	id, values := strings.CutSuffix(id, "/values")
	return method == http.MethodPost && ok && values && id != "" && !strings.Contains(id, "/")
}

// isFacePut names the one request with a larger body: PUT /api/v1/faces/{id}.
func isFacePut(method, path string) bool {
	id, ok := strings.CutPrefix(path, "/api/v1/faces/")
	return method == http.MethodPut && ok && id != "" && !strings.Contains(id, "/")
}

// --- reading ---

// readFaceBody reads the whole body; limitBody has capped it.
func readFaceBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			tooLarge(w, tooBig.Limit)
		} else {
			faceError(w, face.InvalidError{Field: "body", Reason: "could not be read"})
		}
		return nil, false
	}
	return b, true
}

// tooLarge answers a body above limit bytes.
func tooLarge(w http.ResponseWriter, limit int64) {
	size := fmt.Sprintf("%d MiB", limit>>20)
	if limit < 1<<20 {
		size = fmt.Sprintf("%d KiB", limit>>10)
	}
	apiFail(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is larger than "+size)
}

// strictObject reads the JSON object data into v: no unknown fields on any
// level, nothing after it. field names data in the error.
func strictObject(data []byte, field string, v any) error {
	invalid := func(f, reason string) error { return face.InvalidError{Field: f, Reason: reason} }
	if t := bytes.TrimLeft(data, " \t\r\n"); len(t) == 0 || t[0] != '{' {
		return invalid(field, "must be a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var wrong *json.UnmarshalTypeError
		if errors.As(err, &wrong) {
			at := strings.TrimPrefix(wrong.Field, "v1FaceHead.") // no name of the caller's
			reason := fmt.Sprintf("a %.40s is not allowed here", wrong.Value)
			switch {
			case at == "":
			case field == "body":
				field = at
			default:
				reason = at + ": " + reason
			}
			return invalid(field, reason)
		}
		if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return invalid(field, fmt.Sprintf("unknown field %.64s", name))
		}
		return invalid(field, "not valid JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalid(field, "data after the JSON object")
	}
	return nil
}

// faceLayout reads one of the layouts, nil if it is not given.
func faceLayout(raw json.RawMessage, field string) (*lcd.Layout, error) {
	if raw == nil || string(raw) == "null" {
		return nil, nil
	}
	switch err := checkLists(raw); {
	case errors.Is(err, errLongList):
		return nil, face.InvalidError{Field: field, Reason: err.Error() + "; a layout has 1 to 64 widgets"}
	case err != nil:
		return nil, face.InvalidError{Field: field, Reason: "not valid JSON"}
	}
	l := new(lcd.Layout)
	return l, strictObject(raw, field, l)
}

// readFacePut reads the body of PUT /faces/{id} into what the engine takes;
// the background is returned as it came.
func readFacePut(id string, body []byte) (face.Spec, string, error) {
	var in struct {
		v1FaceHead
		Layouts json.RawMessage `json:"layouts"`
	}
	s := face.Spec{ID: id}
	if err := strictObject(body, "body", &in); err != nil {
		return s, "", err
	}
	s.Name, s.Game, s.PID = in.Name, in.Game, in.PID
	if n := in.LeaseSeconds; n != nil {
		if *n < 2 || *n > 30 { // before it is turned into a duration
			return s, "", face.InvalidError{Field: "leaseSeconds", Reason: "must be 2 to 30"}
		}
		s.Lease = time.Duration(*n) * time.Second
	}
	// A layout expands to many times its size in memory.
	if len(in.Layouts) > maxFaceLayout {
		return s, "", face.InvalidError{Field: "layouts", Reason: "larger than 1 MiB"}
	}
	var layouts struct {
		Bar   json.RawMessage `json:"bar"`
		Round json.RawMessage `json:"round"`
	}
	if in.Layouts != nil {
		if err := strictObject(in.Layouts, "layouts", &layouts); err != nil {
			return s, "", err
		}
	}
	var err error
	if s.Bar, err = faceLayout(layouts.Bar, "layouts.bar"); err != nil {
		return s, "", err
	}
	if s.Round, err = faceLayout(layouts.Round, "layouts.round"); err != nil {
		return s, "", err
	}
	return s, in.Background, nil
}

// decodeBackground checks and decodes a background. The size of the picture is
// read from its head before the pixels are: a few bytes can claim a huge one.
func decodeBackground(b64 string) (*image.RGBA, error) {
	invalid := func(reason string) (*image.RGBA, error) {
		return nil, face.InvalidError{Field: "background", Reason: reason}
	}
	const tooLong = "more than 4 MiB"
	switch {
	case strings.HasPrefix(b64, "data:"):
		return invalid("send the base64 text alone, not a data: URL")
	case len(b64) > base64.StdEncoding.EncodedLen(maxBackground):
		return invalid(tooLong)
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return invalid("not valid base64")
	}
	if len(data) > maxBackground {
		return invalid(tooLong)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return invalid("must be a PNG or JPEG picture")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxBackgroundW || cfg.Height > maxBackgroundH {
		return invalid("must be 1x1 to 1920x480 pixels")
	}
	// The decoder has no limit of its own.
	if format == "jpeg" && jpegScans(data) > maxScans {
		return invalid("a JPEG with more than 32 scans")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return invalid("the picture is damaged")
	}
	out := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(out, out.Bounds(), src, src.Bounds().Min, draw.Src)
	return out, nil
}

// readFaceValues reads the body of POST /faces/{id}/values.
func readFaceValues(body []byte) ([]face.Value, error) {
	var in struct {
		Values []json.RawMessage `json:"values"`
	}
	// An entry of two bytes takes many times that once unpacked.
	switch err := checkLists(body); {
	case errors.Is(err, errLongList):
		return nil, face.InvalidError{Field: "values", Reason: err.Error()}
	case err != nil:
		return nil, face.InvalidError{Field: "body", Reason: "not valid JSON"}
	}
	if err := strictObject(body, "body", &in); err != nil {
		return nil, err
	}
	if in.Values == nil {
		return nil, face.InvalidError{Field: "values", Reason: "missing"}
	}
	out := make([]face.Value, 0, len(in.Values))
	for i, raw := range in.Values {
		var v v1FaceValue
		err := strictObject(raw, "values", &v)
		if err == nil {
			switch {
			case (v.Value == nil) == (v.Text == nil):
				err = face.InvalidError{Field: "values", Reason: "needs exactly one of value and text"}
			case v.Text != nil && v.Unit != nil:
				err = face.InvalidError{Field: "values", Reason: "unit goes with value only"}
			case v.Text != nil && *v.Text == "": // it would read as the number 0
				err = face.InvalidError{Field: "values", Reason: "text is empty"}
			}
		}
		var bad face.InvalidError
		if errors.As(err, &bad) {
			bad.Reason = fmt.Sprintf("entry %d: %s", i, bad.Reason)
			return nil, bad
		}
		x := face.Value{ID: v.ID}
		if v.Value != nil {
			x.Num = *v.Value
		}
		if v.Unit != nil {
			x.Unit = *v.Unit
		}
		if v.Text != nil {
			x.Text = *v.Text
		}
		out = append(out, x)
	}
	return out, nil
}

// --- answers ---

// rightError is why a token may not write faces (any more): a 403.
type rightError struct{ code, msg string }

func (e rightError) Error() string { return e.code + ": " + e.msg }

// faceError answers the errors of package face and of the engine's faces.
func faceError(w http.ResponseWriter, err error) {
	var invalid face.InvalidError
	var right rightError
	switch {
	case errors.As(err, &right):
		apiFail(w, http.StatusForbidden, right.code, right.msg)
	case errors.As(err, &invalid):
		apiFail(w, http.StatusBadRequest, "invalid_face", invalid.Error())
	case errors.Is(err, face.ErrNotFound):
		notFound(w, "no live face with this id")
	case errors.Is(err, face.ErrFull):
		apiFail(w, http.StatusConflict, "too_many_faces", "8 programs show a face already")
	case errors.Is(err, face.ErrTooFast):
		w.Header().Set("Retry-After", "1")
		apiFail(w, http.StatusTooManyRequests, "too_fast", "too many calls at once or in a second; try again after 1 s")
	case errors.Is(err, app.ErrDisplayOff):
		apiFail(w, http.StatusConflict, "area_off", "the display area is switched off in the CaseHUD settings")
	default:
		internalError(w, err)
	}
}

func (s *Server) toV1FaceState(st app.FaceState) v1FaceState {
	panels := st.Panels
	if panels == nil {
		panels = []string{}
	}
	return v1FaceState{ID: st.ID, State: st.State, Reason: st.Reason, Panels: panels,
		ExpiresInMs: max(0, st.Until.Sub(s.Engine.Clock()).Milliseconds())}
}

// faceOf is the live face id of the program owner.
func (s *Server) faceOf(owner, id string) (app.FaceState, bool) {
	for _, st := range s.Engine.Faces(owner) {
		if st.ID == id {
			return st, true
		}
	}
	return app.FaceState{}, false
}

// faceWriter is the program a request writes a face for, and the id in the
// path. The token of the window belongs to no program.
func faceWriter(w http.ResponseWriter, r *http.Request) (who v1Identity, id string, ok bool) {
	who, _ = identityOf(r)
	if who.Kind == kindGUI || who.ID == "" { // "" would name all programs
		apiFail(w, http.StatusForbidden, "forbidden", "faces belong to a program; the token of the window is none")
		return who, "", false
	}
	id = r.PathValue("id")
	if !face.ValidID(id) {
		faceError(w, face.InvalidError{Field: "id", Reason: "must be 1 to 32 of a-z, 0-9, _ and -"})
		return who, "", false
	}
	return who, id, true
}

func (s *Server) seam(after bool) {
	if s.faceSeam != nil {
		s.faceSeam(after)
	}
}

// faceRight is nil while the token of r may still write faces, else the answer
// the gate would give now. The request's context does not tell: a change from
// control to read leaves it open.
func (s *Server) faceRight(r *http.Request) error {
	now, _, ok, code, msg := s.authenticate(r.Header.Get("X-Token"))
	code, msg = s.tokenRefusal(ok, code, msg)
	if code == "" && !now.Scope.Allows(access.Faces) {
		code, msg = "insufficient_scope", lackingRight(now.Scope, scopeFaces, r)
	}
	if code == "" {
		return nil
	}
	return rightError{code, msg}
}

// faceRightStays is asked after a face was written: the right may have gone
// just then, and what ended the program's faces did not see this one. If so
// the face is dropped and the request is answered with the 403.
func (s *Server) faceRightStays(w http.ResponseWriter, r *http.Request, owner string) bool {
	s.seam(true)
	err := s.faceRight(r)
	if err == nil {
		return true
	}
	s.Engine.DropFaces(owner)
	faceError(w, err)
	return false
}

// --- routes ---

// faceBackground decodes a background when it is its turn. A request that is
// given up (the client went, or the access ended) stops waiting.
func (s *Server) faceBackground(r *http.Request, owner, b64 string) (*image.RGBA, error) {
	givenUp := func() error {
		if err := s.faceRight(r); err != nil {
			return err
		}
		return face.ErrTooFast // nobody reads it
	}
	select {
	case faceDecoding <- struct{}{}:
		defer func() { <-faceDecoding }()
	case <-r.Context().Done():
		return nil, givenUp()
	}
	if r.Context().Err() != nil {
		return nil, givenUp()
	}
	// The engine counts its second from the face it took, which may be later
	// than the API's.
	if s.Engine.FacePutTooSoon(owner) {
		return nil, face.ErrTooFast
	}
	return decodeBackground(b64)
}

// putFace decodes the background, if there is one, and hands the face to the
// engine. The token is asked again first: reading and waiting take time, and
// an old request must not replace and then lose the face of a new holder of
// the standard access.
func (s *Server) putFace(r *http.Request, who v1Identity, spec face.Spec, background string) (app.FaceState, error) {
	if background != "" {
		var err error
		if spec.Background, err = s.faceBackground(r, who.ID, background); err != nil {
			return app.FaceState{}, err
		}
	}
	if err := s.faceRight(r); err != nil {
		return app.FaceState{}, err
	}
	s.seam(false)
	return s.Engine.PutFace(who.ID, who.Name, spec)
}

func (s *Server) v1PutFace(w http.ResponseWriter, r *http.Request) {
	who, id, ok := faceWriter(w, r)
	if !ok {
		return
	}
	// A body that does not come must not hold the place, nor keep the
	// connection of a refused request open.
	arrived := s.bodyDeadline(w)
	done, ok := s.admitFacePut(who.ID)
	if !ok {
		w.Header().Set("Connection", "close") // the body is not waited for
		faceError(w, face.ErrTooFast)
		return
	}
	defer done()
	body, ok := readFaceBody(w, r)
	if !ok {
		return
	}
	arrived()
	spec, background, err := readFacePut(id, body)
	if err != nil {
		faceError(w, err)
		return
	}
	_, had := s.faceOf(who.ID, id)
	st, err := s.putFace(r, who, spec, background)
	if err != nil {
		faceError(w, err)
		return
	}
	if !had { // a program repeats its PUT: only a new face is logged
		s.logFace(r, who)
	}
	if !s.faceRightStays(w, r, who.ID) {
		return
	}
	writeJSON(w, s.toV1FaceState(st))
}

func (s *Server) v1PostFaceValues(w http.ResponseWriter, r *http.Request) {
	who, id, ok := faceWriter(w, r)
	if !ok {
		return
	}
	arrived := s.bodyDeadline(w)
	done, ok := s.admitFaceValues(who.ID)
	if !ok {
		w.Header().Set("Connection", "close") // the body is not waited for
		faceError(w, face.ErrTooFast)
		return
	}
	defer done()
	body, ok := readFaceBody(w, r)
	if !ok {
		return
	}
	arrived()
	values, err := readFaceValues(body)
	if err != nil {
		faceError(w, err)
		return
	}
	if err := s.faceRight(r); err != nil {
		faceError(w, err)
		return
	}
	s.seam(false)
	err = s.Engine.FaceValues(who.ID, id, values)
	if err != nil && !errors.Is(err, face.ErrNotFound) {
		faceError(w, err)
		return
	}
	// A face that is gone may be gone with the right.
	if !s.faceRightStays(w, r, who.ID) {
		return
	}
	if err != nil {
		faceError(w, err)
		return
	}
	st, ok := s.faceOf(who.ID, id)
	if !ok { // ended in this moment
		faceError(w, face.ErrNotFound)
		return
	}
	writeJSON(w, s.toV1FaceState(st))
}

// v1DeleteFace answers 204 also when there is no such face: its lease may just
// have ended, and nothing is said about the faces of others.
func (s *Server) v1DeleteFace(w http.ResponseWriter, r *http.Request) {
	who, id, ok := faceWriter(w, r)
	if !ok {
		return
	}
	switch err := s.Engine.RemoveFace(who.ID, id); {
	case err == nil:
		s.logFace(r, who)
	case !errors.Is(err, face.ErrNotFound):
		faceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) v1Faces(w http.ResponseWriter, r *http.Request) {
	out := v1FaceList{Faces: []v1FaceState{}, Displays: []v1FaceDisplay{}}
	// The engine reads "" as every program, and the window is no program.
	if who, _ := identityOf(r); who.Kind != kindGUI && who.ID != "" {
		for _, st := range s.Engine.Faces(who.ID) {
			out.Faces = append(out.Faces, s.toV1FaceState(st))
		}
		for _, d := range s.Engine.FaceDisplays(who.ID) {
			out.Displays = append(out.Displays, v1FaceDisplay(d))
		}
	}
	writeJSON(w, out)
}
