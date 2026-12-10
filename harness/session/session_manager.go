// Package session keeps a conversation with a model in a file: what
// the model read and wrote, in the order it happened, so that a task can be
// continued after Automan restarted. It knows the shapes of agent and ai
// and nothing of the loop (harness/agent), the harness that records one
// (internal/operator) or the gateway.
//
// A transcript is <dir>/<yyyy-mm>/<id>.jsonl: one JSON object per line, the
// header first, then the entries (Entry) in the order they were appended.
// The pictures the person shared are files in <dir>/<yyyy-mm>/<id>.pictures,
// deleted with the transcript (Remove). The files are readable by the user
// only (0600, folders 0700).
//
// A transcript never holds a screenshot or any other picture a tool
// returned (a result says only how many there were), and nothing the caller
// does not pass to Append: what must not be kept (text typed into a
// password field) is the caller's to replace before.
//
// Lines are written with HTML escaping off, so that the model's blocks and
// their signatures read back as they were written. A last line cut by a
// crash is dropped on reading, and cut off by the next Open.
package session

import (
	"github.com/zero-agentic/automan/harness/ai"

	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Version is the format of the files this package writes and reads; it
// refuses any other.
const Version = 2

var (
	// ErrClosed: the transcript was closed.
	ErrClosed = errors.New("transcript: closed")
	// ErrNoHeader: a file has no valid first line.
	ErrNoHeader = errors.New("transcript: no header")
)

// Model is a model of a transcript, as ai.Model names it: the one its
// task began with (Header) or changed to (TypeModel), all of it, and the one
// that wrote a turn of the model's, by its provider and id.
type Model struct {
	Provider string `json:"provider"`
	API      ai.API `json:"api,omitempty"`
	ID       string `json:"id"`
	BaseURL  string `json:"base_url,omitempty"`
	// Price is what the person said the model costs.
	Price *ai.ModelCost `json:"price,omitempty"`
}

// LLM is m as ai names it.
func (m Model) LLM() ai.Model {
	return ai.Model{Provider: m.Provider, API: m.API, ID: m.ID, BaseURL: m.BaseURL, Cost: m.Price}
}

// Limits are the limits of each stretch; Time is in milliseconds.
type Limits struct {
	Steps  int     `json:"steps"`
	TimeMS int64   `json:"time_ms"`
	Cost   float64 `json:"cost"`
}

// Header is the first line of a transcript: what the app needs to rebuild
// the stretch's system prompt and tools after a restart, which come from
// code and are not kept.
type Header struct {
	Type    string    `json:"type"`
	Version int       `json:"version"`
	ID      string    `json:"id"`
	Agent   string    `json:"agent"`
	Created time.Time `json:"created"`
	// Ref is what the conversation works as outside the file, in every
	// stretch: the app's task.
	Ref string `json:"task"`
	// By is who started the conversation, empty for the person.
	By    string `json:"by"`
	Words string `json:"words"`
	Model Model  `json:"model"`
	// Thinking is the thinking level the conversation began with; empty is
	// the model's default.
	Thinking ai.ThinkingLevel `json:"thinking,omitempty"`
	Limits   Limits           `json:"limits"`
	Session  string           `json:"session"`
	// Cwd is the conversation's working folder, which it keeps when read
	// back.
	Cwd string `json:"cwd,omitempty"`
	// Meta is the app's own part, as it wrote it.
	Meta json.RawMessage `json:"meta,omitempty"`
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// NewID returns a new transcript id: "s_" and 12 hex digits.
func NewID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return "s_" + hex.EncodeToString(b[:])
}

// Transcript is a transcript open for appending. It is safe for use from
// several goroutines.
type Transcript struct {
	mu       sync.Mutex
	path     string
	header   Header
	f        *os.File
	size     int64 // the length of the file's good part
	pictures int   // the number of the last picture saved
	// waiting are the pictures of the queued messages that wait, and of
	// those returned, by id: a message read keeps them, one that left its
	// queue otherwise deletes them.
	waiting waiting
	err     error // a failure that left the file in doubt
	ended   bool  // the last entry is a TypeEnd
}

// Create makes the transcript of h in dir (the transcripts folder), which
// is the folder of h.Created's month inside it, and writes the header. A
// zero h.ID is NewID, a zero h.Created is now. The header is on disk when
// Create returns.
func Create(dir string, h Header) (*Transcript, error) {
	if h.ID == "" {
		h.ID = NewID()
	}
	if !idPattern.MatchString(h.ID) {
		return nil, fmt.Errorf("transcript: bad id %q", h.ID)
	}
	if h.Created.IsZero() {
		h.Created = time.Now()
	}
	h.Type, h.Version = TypeHeader, Version
	path := filepath.Join(dir, h.Created.Format("2006-01"), h.ID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	line, err := encode(h)
	if err == nil {
		_, err = f.Write(line)
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		f.Close()
		os.Remove(path)
		return nil, err
	}
	return &Transcript{path: path, header: h, f: f, size: int64(len(line)), waiting: waiting{}}, nil
}

// Open opens the transcript at path to append to it, as Continue does after
// a restart. A last line cut off by a crash is cut off the file first, by
// path and not through the handle: on Windows a handle opened with
// os.O_APPEND has no right to set the end of the file.
func Open(path string) (*Transcript, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0)
	if err != nil {
		return nil, err
	}
	s := &infoScan{}
	w := waiting{}
	kept, err := scan(f, func(line []byte) error {
		if err := s.line(line); err != nil {
			return err
		}
		return w.line(line)
	})
	var info Info
	if err == nil {
		info, err = s.done()
	}
	if err == nil {
		var st os.FileInfo
		if st, err = f.Stat(); err == nil && st.Size() > kept {
			err = os.Truncate(path, kept)
		}
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("transcript: %s: %w", filepath.Base(path), err)
	}
	t := &Transcript{path: path, header: info.Header, f: f, size: kept, ended: info.Ended, waiting: w}
	if names, err := os.ReadDir(picturesDir(path)); err == nil {
		for _, n := range names {
			if i, err := strconv.Atoi(strings.TrimSuffix(n.Name(), filepath.Ext(n.Name()))); err == nil {
				t.pictures = max(t.pictures, i)
			}
		}
	}
	return t, nil
}

// Path is the transcript's file.
func (t *Transcript) Path() string { return t.path }

// Header is the transcript's header.
func (t *Transcript) Header() Header { return t.header }

// ReadonlySessionManager is what extensions read of a conversation's file.
type ReadonlySessionManager interface {
	Header() Header
	Path() string
	// Entries are the entries after the header (pi's getEntries).
	Entries() ([]Entry, error)
}

// Append adds e as one line (one write, so a crash leaves at most a last
// line cut short). A zero e.At is now. The pictures of e.Pictures are saved
// as files first and named in e.Images; a queued message, once read, names
// the files of its queued entry, and one that left its queue unread has
// them deleted, unless it was returned and not yet taken. The
// line is in the file's cache, not yet on disk: see Sync.
//
// A write that failed is taken back, and when that fails too the
// transcript refuses more entries, so that no line ever follows a cut one.
func (t *Transcript) Append(e Entry) error {
	if err := e.check(); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.f == nil:
		return ErrClosed
	case t.err != nil:
		return t.err
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if have, ok := t.waiting[e.ID]; ok && e.Type == TypeMessage && len(have) == len(e.Pictures) {
		// A queued message read: its pictures are saved already.
		e.Images, e.Pictures = have, nil
	}
	if len(e.Pictures) > 0 {
		images := append([]Picture(nil), e.Images...)
		for _, im := range e.Pictures {
			name, err := t.savePicture(im.Data, im.MimeType)
			if err != nil {
				return err
			}
			images = append(images, Picture{File: name, MIME: im.MimeType})
		}
		e.Images = images
	}
	line, err := encode(e)
	if err != nil {
		return err
	}
	n, err := t.f.Write(line)
	if err != nil {
		if n > 0 {
			if terr := os.Truncate(t.path, t.size); terr != nil {
				t.err = fmt.Errorf("transcript: %s: %w", filepath.Base(t.path), errors.Join(err, terr))
			}
		}
		return err
	}
	t.size += int64(n)
	if !aside(e.Type) {
		t.ended = e.Type == TypeEnd
	}
	for _, gone := range t.waiting.entry(e) {
		os.Remove(filepath.Join(picturesDir(t.path), gone.File))
	}
	return nil
}

// Ended reports whether the last entry but a change aside is a TypeEnd
// (Info.Ended), counting what was appended since Open.
func (t *Transcript) Ended() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ended
}

// Sync makes what was appended survive a crash.
func (t *Transcript) Sync() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.f == nil {
		return ErrClosed
	}
	return t.f.Sync()
}

// Close syncs and closes the file. Entries cannot be appended after.
func (t *Transcript) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.f == nil {
		return nil
	}
	err := t.f.Sync()
	if cerr := t.f.Close(); err == nil {
		err = cerr
	}
	t.f = nil
	return err
}

// savePicture writes a picture of the person's to the files folder and
// returns its name.
func (t *Transcript) savePicture(data []byte, mime string) (string, error) {
	dir := picturesDir(t.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := strconv.Itoa(t.pictures+1) + "." + extOf(mime)
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(filepath.Join(dir, name))
		return "", err
	}
	t.pictures++
	return name, nil
}

// Remove deletes the transcript at path with its pictures. A transcript
// that is not there is not an error.
func Remove(path string) error {
	if !strings.HasSuffix(path, ".jsonl") {
		return fmt.Errorf("transcript: %s is not a transcript", path)
	}
	err := os.RemoveAll(picturesDir(path))
	if rerr := os.Remove(path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) && err == nil {
		err = rerr
	}
	return err
}

func picturesDir(path string) string { return strings.TrimSuffix(path, ".jsonl") + ".pictures" }

// extOf is the extension of a picture's file.
func extOf(mime string) string {
	switch mime {
	case "", "image/jpeg":
		return "jpg"
	case "image/png":
		return "png"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "image/heic":
		return "heic"
	}
	return "bin"
}

// encode returns v as a line: compact JSON that does not escape <, > and &
// (and so leaves the bytes of a json.RawMessage as they are), and a
// newline.
func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// waiting are the pictures of the queued messages that wait, by id.
type waiting map[string][]Picture

// entry follows e, appended or read, and returns the pictures of the
// messages it took back.
func (w waiting) entry(e Entry) []Picture {
	switch e.Type {
	case TypeQueued:
		if _, ok := w[e.ID]; !ok && len(e.Images) > 0 {
			w[e.ID] = e.Images
		}
	case TypeMessage:
		delete(w, e.ID)
	case TypeUnqueued:
		if e.Reason == ReasonReturned {
			return nil
		}
		var gone []Picture
		for _, id := range e.IDs {
			gone = append(gone, w[id]...)
			delete(w, id)
		}
		return gone
	}
	return nil
}

// line follows a line of the file, as Open reads it.
func (w waiting) line(b []byte) error {
	switch typ := entryType(b); {
	case typ == TypeQueued && bytes.Contains(b, []byte(`"images"`)),
		typ == TypeUnqueued,
		typ == TypeMessage && len(w) > 0:
		var e Entry
		if err := json.Unmarshal(b, &e); err != nil {
			return err
		}
		w.entry(e)
	}
	return nil
}
