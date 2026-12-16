// Package web serves Hody's local web page with the standard library. The
// templates are embedded in the binary and use html/template, so all model
// output and log text is escaped plain text; nothing from a diagnosis is
// ever rendered as a link or image. Requests whose Host or Origin is not
// this loopback address are rejected, and the one state-changing request
// (starting a diagnosis) needs a per-server CSRF token.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html/template"
	"io"
	"mime"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"

	"hody/internal/model"
	"hody/internal/pipeline"
	"hody/internal/store"
	"hody/internal/voice"
)

//go:embed templates/*.html static
var files embed.FS

func init() {
	// Go's built-in table lacks fonts; nosniff wants the right type.
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	_ = mime.AddExtensionType(".js", "application/javascript")
}

// funcs are the template helpers. All return plain data; html/template
// still escapes everything they produce.
var funcs = template.FuncMap{
	"diffLines": diffLines,
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	},
	"verdictWord": func(v string) string {
		switch v {
		case model.VerdictApprove:
			return "Looks safe"
		case model.VerdictWarn:
			return "Check it first"
		case model.VerdictBlock:
			return "Blocked"
		}
		return v
	},
	"mood": mood,
}

// diffLine is one line of a unified diff with the kind of line it is.
type diffLine struct{ Kind, Text string }

// diffLines splits a diff so each line can be coloured by its kind.
func diffLines(diff string) []diffLine {
	var out []diffLine
	for _, l := range strings.Split(strings.TrimRight(diff, "\n"), "\n") {
		kind := "ctx"
		switch {
		case strings.HasPrefix(l, "+++ "), strings.HasPrefix(l, "--- "):
			kind = "file"
		case strings.HasPrefix(l, "@@"):
			kind = "hunk"
		case strings.HasPrefix(l, "+"):
			kind = "add"
		case strings.HasPrefix(l, "-"):
			kind = "del"
		}
		out = append(out, diffLine{kind, l})
	}
	return out
}

// mood is the mascot's state for a session: its eyes scan while it runs,
// squint at a blocked fix or a failure, and blink otherwise.
func mood(s *model.Session) string {
	switch {
	case s == nil:
		return "is-idle"
	case s.Status == model.StatusRunning:
		return "is-running"
	case s.Status == model.StatusFailed, s.Review != nil && s.Review.Verdict == model.VerdictBlock:
		return "is-worried"
	}
	return "is-idle"
}

// Runner runs one diagnosis, calling notify with snapshots as it goes.
type Runner func(ctx context.Context, s *model.Session, notify func(model.Session)) error

// VoiceResponse is returned by VoiceHandler for POST /api/voice.
type VoiceResponse struct {
	SessionID           string        `json:"session_id,omitempty"`
	SessionURL          string        `json:"session_url,omitempty"`
	Transcript          string        `json:"transcript"`
	CorrectedTranscript string        `json:"corrected_transcript"`
	SpokenSummary       string        `json:"spoken_summary"`
	Flags               int           `json:"flags"`
	Timings             voice.Timings `json:"timings"`
	AudioWAV            []byte        `json:"-"`
	AudioWAVBase64      string        `json:"audio_wav_base64,omitempty"`
}

// VoiceHandler handles one uploaded/recorded WAV query and returns a spoken diagnosis.
type VoiceHandler func(ctx context.Context, audioWAV []byte, lang string, fallback model.Target) (VoiceResponse, error)

// Server is the web UI for one local process.
type Server struct {
	addr     string // host:port this server listens on
	csrf     string
	run      Runner
	voiceRun VoiceHandler
	store    *store.Store
	tmpl     *template.Template
	ctx      context.Context
	mu       sync.Mutex
	sessions map[string]model.Session
}

var (
	containerRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	k8sNameRE   = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`)
)

// New prepares a server for addr (which must be the loopback address it
// will listen on). ctx bounds the diagnoses it starts.
func New(ctx context.Context, addr string, st *store.Store, run Runner) (*Server, error) {
	t, err := template.New("").Funcs(funcs).ParseFS(files, "templates/*.html")
	if err != nil {
		return nil, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return &Server{addr: addr, csrf: hex.EncodeToString(b), run: run, store: st, tmpl: t, ctx: ctx, sessions: map[string]model.Session{}}, nil
}

// SetVoiceHandler attaches a voice mode handler for POST /api/voice.
func (s *Server) SetVoiceHandler(vh VoiceHandler) {
	s.voiceRun = vh
}

// Handler returns the HTTP handler with host checks and security headers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /voice", s.voicePage)
	mux.HandleFunc("POST /diagnose", s.diagnose)
	mux.HandleFunc("POST /api/voice", s.voiceAPI)
	mux.HandleFunc("GET /s/{id}", s.session)
	mux.Handle("GET /static/", http.FileServerFS(files))
	return s.guard(mux)
}

// guard rejects non-local Host and Origin values and sets headers.
func (s *Server) guard(next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(s.addr)
	hosts := map[string]bool{"127.0.0.1:" + port: true, "localhost:" + port: true, "[::1]:" + port: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "Hody only answers requests addressed to "+s.addr, http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !hosts[trimScheme(o)] {
			http.Error(w, "cross-origin request refused", http.StatusForbidden)
			return
		}
		h := w.Header()
		// Styles, the icon and the font come from this server only; no
		// scripts at all on the home/session pages. /voice allows its own
		// same-origin script for microphone capture and audio playback.
		if r.URL.Path == "/voice" {
			h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; media-src 'self' blob:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		} else {
			h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; font-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		}
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func trimScheme(origin string) string {
	for _, p := range []string{"http://", "https://"} {
		if len(origin) > len(p) && origin[:len(p)] == p {
			return origin[len(p):]
		}
	}
	return "\x00" // anything else never matches
}

type page struct {
	Title, CSRF, Error string
	Refresh            bool
	Recent             []model.Session
	S                  *model.Session
	Steps              []stepView
	Cited              []model.Evidence
	Flags              int
}

type stepView struct{ Name, Label, Class string }

// stepLabels name the pipeline steps in plain words.
var stepLabels = map[string]string{
	"collect":     "Gather clues",
	"triage":      "First guess",
	"investigate": "Dig deeper",
	"conclude":    "Name the cause",
	"propose_fix": "Suggest a fix",
	"review_fix":  "Check the fix",
	"approve":     "Hand over",
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusOK, "index.html", page{Title: "Start", CSRF: s.csrf, Recent: s.recent()})
}

func (s *Server) voicePage(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusOK, "voice.html", page{Title: "Voice Mode", CSRF: s.csrf})
}

func (s *Server) voiceAPI(w http.ResponseWriter, r *http.Request) {
	if s.voiceRun == nil {
		http.Error(w, "voice mode is not configured on this server", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	var audioBytes []byte
	var lang string
	var fallback model.Target
	var csrf string

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			http.Error(w, "invalid multipart upload", http.StatusBadRequest)
			return
		}
		csrf = r.FormValue("csrf")
		if csrf == "" {
			csrf = r.Header.Get("X-CSRF-Token")
		}
		if subtle.ConstantTimeCompare([]byte(csrf), []byte(s.csrf)) != 1 {
			http.Error(w, "missing or wrong form token; reload the page and try again", http.StatusForbidden)
			return
		}
		f, _, err := r.FormFile("audio")
		if err != nil {
			http.Error(w, "missing audio file field", http.StatusBadRequest)
			return
		}
		defer f.Close()
		audioBytes, err = io.ReadAll(io.LimitReader(f, 16<<20))
		if err != nil {
			http.Error(w, "failed reading audio", http.StatusBadRequest)
			return
		}
		lang = r.FormValue("lang")
		fallback = model.Target{
			Platform:  r.FormValue("platform"),
			Namespace: r.FormValue("namespace"),
			File:      r.FormValue("file"),
		}
		if fallback.Platform == model.PlatformDocker {
			fallback.Container = r.FormValue("name")
		} else if fallback.Platform == model.PlatformK8s {
			fallback.Pod = r.FormValue("name")
		}
	} else {
		csrf = r.Header.Get("X-CSRF-Token")
		if subtle.ConstantTimeCompare([]byte(csrf), []byte(s.csrf)) != 1 {
			http.Error(w, "missing or wrong form token; reload the page and try again", http.StatusForbidden)
			return
		}
		var err error
		audioBytes, err = io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil {
			http.Error(w, "failed reading audio", http.StatusBadRequest)
			return
		}
		lang = r.URL.Query().Get("lang")
	}

	if len(bytes.TrimSpace(audioBytes)) == 0 {
		http.Error(w, "audio payload is empty", http.StatusBadRequest)
		return
	}

	res, err := s.voiceRun(r.Context(), audioBytes, lang, fallback)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "audio/wav") && len(res.AudioWAV) > 0 {
		w.Header().Set("Content-Type", "audio/wav")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(res.AudioWAV)
		return
	}
	if len(res.AudioWAV) > 0 {
		res.AudioWAVBase64 = base64.StdEncoding.EncodeToString(res.AudioWAV)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(res)
}

func (s *Server) recent() []model.Session {
	s.mu.Lock()
	out := make([]model.Session, 0, len(s.sessions))
	seen := map[string]bool{}
	for id, sess := range s.sessions {
		out, seen[id] = append(out, sess), true
	}
	s.mu.Unlock()
	if ids, err := s.store.List(); err == nil {
		for _, id := range ids {
			if len(out) >= 20 {
				break
			}
			if sess, err := s.store.Load(id); err == nil && !seen[id] {
				out = append(out, *sess)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out
}

func (s *Server) diagnose(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(s.csrf)) != 1 {
		http.Error(w, "missing or wrong form token; reload the page and try again", http.StatusForbidden)
		return
	}
	t, msg := targetFromForm(r)
	if msg != "" {
		s.render(w, http.StatusBadRequest, "index.html", page{Title: "Start", CSRF: s.csrf, Error: msg, Recent: s.recent()})
		return
	}
	sess := pipeline.NewSession(t)
	s.update(sess.Clone())
	go func() {
		_ = s.run(s.ctx, sess, s.update)
		s.update(sess.Clone())
	}()
	http.Redirect(w, r, "/s/"+sess.ID, http.StatusSeeOther)
}

func targetFromForm(r *http.Request) (model.Target, string) {
	t := model.Target{Platform: r.PostFormValue("platform"), File: r.PostFormValue("file")}
	name := r.PostFormValue("name")
	switch t.Platform {
	case model.PlatformDocker:
		if !containerRE.MatchString(name) {
			return t, "That is not a valid container name."
		}
		t.Container = name
	case model.PlatformK8s:
		t.Pod, t.Namespace = name, r.PostFormValue("namespace")
		if !k8sNameRE.MatchString(t.Pod) || !k8sNameRE.MatchString(t.Namespace) {
			return t, "Pod and namespace must be lower-case Kubernetes names."
		}
	default:
		return t, "Choose Docker or Kubernetes."
	}
	return t, ""
}

func (s *Server) update(snap model.Session) {
	s.mu.Lock()
	s.sessions[snap.ID] = snap
	s.mu.Unlock()
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	sess, ok := s.sessions[id]
	s.mu.Unlock()
	if !ok {
		loaded, err := s.store.Load(id)
		if err != nil {
			http.Error(w, "no diagnosis with that id", http.StatusNotFound)
			return
		}
		sess = *loaded
	}
	p := page{Title: sess.Target.String(), S: &sess, Refresh: sess.Status == model.StatusRunning}
	p.Steps = steps(sess)
	if rc := sess.RootCause; rc != nil {
		for _, id := range rc.EvidenceIDs {
			if ev := sess.FindEvidence(id); ev != nil {
				p.Cited = append(p.Cited, *ev)
			}
		}
	}
	if sess.Query != nil {
		p.Flags += len(sess.Query.Flags)
	}
	for _, ev := range sess.Evidence {
		p.Flags += len(ev.Flags)
	}
	s.render(w, http.StatusOK, "session.html", p)
}

// steps marks each pipeline step as done, current or pending.
func steps(sess model.Session) []stepView {
	names := (&pipeline.Engine{}).Steps()
	out := make([]stepView, len(names))
	state := "done"
	for i, n := range names {
		if n == sess.Step && sess.Status != model.StatusComplete {
			state = "current"
			if sess.Status == model.StatusFailed {
				state = "stopped"
			}
		}
		label := stepLabels[n]
		if label == "" {
			label = n
		}
		out[i] = stepView{n, label, state}
		if state == "current" || state == "stopped" {
			state = "pending"
		}
	}
	return out
}

func (s *Server) render(w http.ResponseWriter, code int, name string, p page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	if err := s.tmpl.ExecuteTemplate(w, name, p); err != nil {
		_, _ = w.Write([]byte("template error"))
	}
}
