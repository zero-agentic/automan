package webconsole

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/tailnet"
)

// Jobs is the runner of batch tasks, nil without one (`automan daemon`).
type Jobs interface {
	Jobs() []operator.Job
	Queued(device string) int
	StopAll()
	Job(id string) (operator.Job, bool)
	JobMode(id string) (policy.Mode, bool)
	AnswerHeld(id string, row int, allow bool) error
	AcceptRow(id string, row int, values map[string]operator.Value) error
	StartJob(cfg operator.Config, spec operator.JobSpec) (string, error)
	ConfirmJob(id string) error
	StopJob(id string)
	PauseJob(id string) error
	ResumeJob(id string) error
	ContinueJob(id string) error
	RetryRows(id string, rows []int) error
	AddPhones(id string, devices []string) error
	RemovePhone(id, device string) error
	SetConcurrency(id string, n int) error
	WriteBack(id string, fields []string, replace bool) (dataset.Written, error)
	UndoWriteBack(ds string) error
}

//go:embed web
var webFiles embed.FS

// file is one of the page's files, with its ETag.
type file struct {
	body []byte
	etag string
}

var files = func() map[string]file {
	out := map[string]file{}
	fs.WalkDir(webFiles, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := webFiles.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[strings.TrimPrefix(p, "web")] = file{body: b, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
		return nil
	})
	return out
}()

type ctxKey struct{}

// who returns the request's visitor.
func who(r *http.Request) visitor {
	v, _ := r.Context().Value(ctxKey{}).(visitor)
	return v
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/me", s.serveMe)
	mux.HandleFunc("GET /api/strings", s.serveStrings)
	mux.HandleFunc("GET /api/events", s.serveEvents)
	mux.HandleFunc("GET "+videoPath, s.serveVideo)
	mux.HandleFunc("GET /api/phones", s.servePhones)
	mux.HandleFunc("GET /api/phones/{id}", s.servePhone)
	mux.HandleFunc("POST /api/phones/{id}/stop", s.phoneAction(func(id string) error { return s.opt.Fleet.Stop(id) }))
	mux.HandleFunc("POST /api/phones/{id}/takeover", s.phoneAction(func(id string) error { return s.opt.Fleet.TakeOver(id) }))
	mux.HandleFunc("POST /api/phones/{id}/handback", s.phoneAction(func(id string) error { return s.opt.Fleet.HandBack(id, "") }))
	mux.HandleFunc("POST /api/phones/{id}/unlock", s.phoneAction(func(id string) error { return s.opt.Fleet.Unlock(id) }))
	mux.HandleFunc("POST /api/phones/{id}/tags", s.setTags)
	mux.HandleFunc("POST /api/groups/{id}/members", s.setMembers)
	mux.HandleFunc("POST /api/stop-all", s.stopAll)
	mux.HandleFunc("GET /api/needs", s.serveNeeds)
	mux.HandleFunc("GET /api/needs/{id}/shot", s.serveShot)
	mux.HandleFunc("POST /api/needs/decide", s.decide)
	s.jobRoutes(mux)
	mux.HandleFunc("GET /api/datasets", s.serveDatasets)
	s.automationRoutes(mux)
	mux.HandleFunc("GET /api/chats", s.assistant(s.serveChats))
	mux.HandleFunc("POST /api/chats", s.assistant(s.startChat))
	mux.HandleFunc("GET /api/chats/{id}", s.assistant(s.serveChat))
	mux.HandleFunc("GET /api/chats/{id}/live", s.assistant(s.serveLive))
	mux.HandleFunc("POST /api/chats/{id}/messages", s.assistant(s.sendChat))
	mux.HandleFunc("POST /api/chats/{id}/stop", s.assistant(s.stopChat))
	mux.HandleFunc("POST /api/chats/{id}/model", s.assistant(s.setChatModel))
	mux.HandleFunc("POST /api/chats/{id}/thinking", s.assistant(s.setChatThinking))
	mux.HandleFunc("POST /api/chats/{id}/skills", s.assistant(s.setChatSkills))
	mux.HandleFunc("POST /api/chats/{id}/mode", s.assistant(s.setChatMode))
	mux.HandleFunc("GET /api/composer", s.assistant(s.serveComposer))
	mux.HandleFunc("POST /api/composer/model", s.assistant(s.setAskModel))
	mux.HandleFunc("POST /api/composer/thinking", s.assistant(s.setAskThinking))
	mux.HandleFunc("POST "+uploadPath, s.assistant(s.serveUpload))
	mux.HandleFunc("POST /api/jobs/{id}/rows/{row}/answer", s.answerHeld)
	mux.HandleFunc("POST /api/jobs/{id}/rows/{row}/accept", s.acceptRow)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found")
	})
	mux.HandleFunc("/", serveFile)
	return s.guard(mux)
}

// open are the paths a refused device may read: the page, and what it
// needs to say why it is refused.
func open(p string) bool {
	return !strings.HasPrefix(p, "/api/") || p == "/api/me" || p == "/api/strings"
}

// guard checks every request before mux: that it names this computer as
// it reached it, who it comes from, and that a change comes from the
// console's own page.
func (s *Server) guard(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
		la, ok := addrOf(local)
		if !ok || !s.names(la, hostName(r.Host)) {
			writeError(w, http.StatusMisdirectedRequest, "host")
			return
		}
		ap, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			writeError(w, http.StatusForbidden, string(RefusedUnknown))
			return
		}
		v := s.who.of(r.Context(), la, ap.Addr(), s.lan.Load())
		if v.Refused != "" && !open(r.URL.Path) {
			writeError(w, http.StatusForbidden, string(v.Refused))
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("Origin") != origin(r) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				writeError(w, http.StatusForbidden, "origin")
				return
			}
			want, limit := "application/json", int64(1<<20)
			if r.URL.Path == uploadPath {
				want, limit = "application/octet-stream", operator.MaxFileBytes
			}
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != want {
				writeError(w, http.StatusUnsupportedMediaType, "content_type")
				return
			}
			if s.busy(v) != nil {
				writeError(w, http.StatusForbidden, "busy")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, v)))
	})
}

// names reports whether host is a name of this computer at local, the
// address the request reached: localhost on this computer, the MagicDNS
// name on the tailnet, the address itself on the local network. Any
// other name is another site's that points at the address (DNS
// rebinding).
func (s *Server) names(local netip.Addr, host string) bool {
	switch {
	case local.IsLoopback():
		return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
	case tailnet.Contains(local):
		name := s.host.Load()
		return name != nil && strings.EqualFold(host, *name)
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.Unmap() == local
}

// origin is the console's own page's origin, as the request reached it.
func origin(r *http.Request) string {
	if r.TLS == nil {
		return "http://" + r.Host
	}
	return "https://" + r.Host
}

func hostName(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(host, ".")
}

// me is who the page's device is.
type me struct {
	Device   string  `json:"device,omitempty"`
	Login    string  `json:"login,omitempty"`
	Computer string  `json:"computer"`
	Refused  Refusal `json:"refused,omitempty"`
	// Runner reports whether this Automan runs tasks and the assistant,
	// which `automan daemon` does not.
	Runner bool `json:"runner"`
	// Busy names the phone the device is while an agent uses it: it may
	// then change nothing.
	Busy string `json:"busy,omitempty"`
}

func (s *Server) serveMe(w http.ResponseWriter, r *http.Request) {
	v := who(r)
	out := me{Device: v.Device.Name, Login: v.Device.Login, Computer: v.Computer, Refused: v.Refused, Runner: s.opt.Jobs != nil}
	if v.Refused == "" {
		if d := s.busy(v); d != nil {
			out.Busy = d.Info.Name
		}
	}
	writeJSON(w, out)
}

func (s *Server) serveStrings(w http.ResponseWriter, r *http.Request) {
	lang, msgs := locales.Console()
	writeJSON(w, struct {
		Lang     string            `json:"lang"`
		Messages map[string]string `json:"messages"`
	}{lang, msgs})
}

// serveFile serves the page's files; every other path is the page, which
// routes itself.
func serveFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method")
		return
	}
	name := path.Clean(r.URL.Path)
	f, ok := files[name]
	if !ok {
		name = "/index.html"
		f = files[name]
	}
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", f.etag)
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		h.Set("Content-Type", ct)
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(f.body))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(struct {
		Error string `json:"error"`
	}{reason})
}
