package webconsole

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// uploadPath is where the box uploads what goes with a message, before
// it sends it: one picture, file or pasted text a request, its bytes the
// body (application/octet-stream), its kind and name in the query.
const uploadPath = "/api/uploads"

// upKind is what an upload is.
type upKind string

const (
	upPicture upKind = "picture" // at most operator.MaxImageBytes, PNG, JPEG, GIF or WebP
	upFile    upKind = "file"    // at most operator.MaxFileBytes, of any kind
	upPasted  upKind = "pasted"  // text, at most operator.MaxFileBytes
)

// maxHeld is how many uploads wait at most: the oldest goes past it.
const maxHeld = 2 * (operator.MaxImages + operator.MaxFiles)

var errUploadGone = errors.New("something attached to the message is gone; attach it again")

// upload is a file a page uploaded, kept in a folder of its own under its
// name, which a conversation copies it by.
type upload struct {
	id   string
	kind upKind
	path string
	mime string
	at   time.Time
}

func (u upload) read() ([]byte, error) { return os.ReadFile(u.path) }

// uploads are what pages uploaded for messages they have not sent yet,
// under a folder of the system's temporary folder made with the first.
// A message that went takes its own away, and the console all of them as
// it closes.
type uploads struct {
	mu   sync.Mutex
	dir  string
	held []upload
}

// write writes what body carries, of at most limit bytes, under name;
// too says it was larger. keep keeps it for a message.
func (h *uploads) write(kind upKind, name string, body io.Reader, limit int64) (u upload, too bool, err error) {
	h.mu.Lock()
	if h.dir == "" {
		h.dir, err = os.MkdirTemp("", "automan-console-")
	}
	dir := h.dir
	h.mu.Unlock()
	if err != nil {
		return u, false, err
	}
	b := make([]byte, 12)
	rand.Read(b)
	u = upload{id: hex.EncodeToString(b), kind: kind, at: time.Now()}
	folder := filepath.Join(dir, u.id)
	if err := os.Mkdir(folder, 0o700); err != nil {
		return u, false, err
	}
	u.path = filepath.Join(folder, name)
	f, err := os.OpenFile(u.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		os.RemoveAll(folder)
		return u, false, err
	}
	n, err := io.Copy(f, io.LimitReader(body, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil || n > limit {
		os.RemoveAll(folder)
		return u, n > limit, err
	}
	return u, false, nil
}

func (h *uploads) keep(u upload) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.held) >= maxHeld {
		os.RemoveAll(filepath.Dir(h.held[0].path))
		h.held = h.held[1:]
	}
	h.held = append(h.held, u)
}

// get is the upload of an id, of kind.
func (h *uploads) get(id string, kind upKind) (upload, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, u := range h.held {
		if u.id == id && u.kind == kind {
			return u, true
		}
	}
	return upload{}, false
}

// drop takes away the uploads a message carried.
func (h *uploads) drop(m message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := append(append(append([]string(nil), m.Images...), m.Files...), m.Pasted...)
	kept := h.held[:0]
	for _, u := range h.held {
		if slices.Contains(ids, u.id) {
			os.RemoveAll(filepath.Dir(u.path))
			continue
		}
		kept = append(kept, u)
	}
	h.held = kept
}

// clear takes away every upload.
func (h *uploads) clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.dir != "" {
		os.RemoveAll(h.dir)
	}
	h.dir, h.held = "", nil
}

// uploadName is the name a page gave an upload, as a file's name: its
// last part, or "file" for none that will do.
func uploadName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	if name == "." || name == ".." || name == "/" || len(name) > 255 || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return "file"
	}
	return name
}

// serveUpload keeps one picture, file or pasted text for a message, and
// answers its id; one larger than its kind takes, or a picture of
// another type, is refused in the words of the app's box.
func (s *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind, name := upKind(q.Get("kind")), uploadName(q.Get("name"))
	var limit int64
	bad := func() string { return locales.ComposerFileBad(name, operator.MaxFileBytes>>20) }
	switch kind {
	case upPicture:
		limit, bad = operator.MaxImageBytes, func() string { return locales.ComposerPictureBad(name) }
	case upFile, upPasted:
		limit = operator.MaxFileBytes
	default:
		writeError(w, http.StatusBadRequest, "kind")
		return
	}
	u, too, err := s.uploads.write(kind, name, r.Body, limit)
	var tooLarge *http.MaxBytesError
	if too || errors.As(err, &tooLarge) {
		refuse(w, bad())
		return
	}
	if err != nil {
		answer(w, err)
		return
	}
	if kind != upFile {
		data, err := u.read()
		if err != nil {
			os.RemoveAll(filepath.Dir(u.path))
			answer(w, err)
			return
		}
		u.mime = http.DetectContentType(data)
		x := operator.Extra{Images: []operator.Image{{Data: data, MIME: u.mime}}}
		if _, err := x.Check(); kind == upPicture && err != nil || kind == upPasted && !utf8.Valid(data) {
			os.RemoveAll(filepath.Dir(u.path))
			refuse(w, bad())
			return
		}
	}
	s.uploads.keep(u)
	writeJSON(w, struct {
		ID string `json:"id"`
	}{u.id})
}

// refuse refuses what a page sent, saying why in detail.
func refuse(w http.ResponseWriter, detail string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnprocessableEntity)
	json.NewEncoder(w).Encode(struct {
		Error  string `json:"error"`
		Detail string `json:"detail"`
	}{"refused", detail})
}
