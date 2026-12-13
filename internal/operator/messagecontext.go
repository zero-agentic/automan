package operator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/tools"
)

// A message of the person's carries what they attached, selected or had
// open as they wrote it, its context: the files they attached, and with
// subagent or jobs the phones selected on All phones, the group the wall
// shows and the dataset open on the Datasets page. It is kept in the
// message's details and composed into it as a <context> of its own; in a
// subagent or job tool, selection means its phones.

// messageContext is the context of a message of the person's.
type messageContext struct {
	Phones  []named       `json:"phones,omitempty"`
	Group   *named        `json:"group,omitempty"`
	Files   []contextFile `json:"files,omitempty"`
	Dataset *named        `json:"dataset,omitempty"`
}

// named is a thing by its id and the name the person knows it by.
type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// contextFile is a file the person attached: its path in the folder, its
// size and its kind (table, picture, text or binary).
type contextFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Kind string `json:"kind"`
}

// contextOf is the context a message's details keep, nil when none.
func contextOf(details json.RawMessage) *messageContext {
	var s said
	if len(details) == 0 || json.Unmarshal(details, &s) != nil {
		return nil
	}
	return s.Context
}

// fileNames are the names of the files the context attached; nil for none.
func (c *messageContext) fileNames() []string {
	if c == nil {
		return nil
	}
	var out []string
	for _, f := range c.Files {
		out = append(out, path.Base(f.Path))
	}
	return out
}

// contextTags are the tags a name in a context could pass off as Automan's
// or the person's.
var contextTags = tagsOf("context", "message", "quote")

// text is the context as the model reads it, before the message's words.
func (c *messageContext) text() string {
	var lines []string
	name := func(n named) string { return defang(oneLineAll(n.Name), contextTags) + " (" + n.ID + ")" }
	if len(c.Phones) > 0 {
		var ps []string
		for _, p := range c.Phones {
			ps = append(ps, name(p))
		}
		lines = append(lines, "Phones selected: "+strings.Join(ps, ", "))
	}
	if c.Group != nil {
		lines = append(lines, "Group on the wall: "+name(*c.Group))
	}
	if len(c.Files) > 0 {
		var fs []string
		for _, f := range c.Files {
			fs = append(fs, fmt.Sprintf("%s (%s, %s)", defang(f.Path, contextTags), tools.FormatSize(int(f.Size)), f.Kind))
		}
		lines = append(lines, "Files attached: "+strings.Join(fs, ", "))
	}
	if c.Dataset != nil {
		lines = append(lines, "Dataset open: "+name(*c.Dataset))
	}
	if len(lines) == 0 {
		return ""
	}
	return "<context>\n" + strings.Join(lines, "\n") + "\n</context>\n"
}

// TakesFiles reports whether a conversation of def takes the files and
// pasted tables a message attaches: it has files or datasets, offered.
func (r *Runner) TakesFiles(def Definition) bool {
	return def.has(extFiles) && r.offers(extFiles) || def.has(extDatasets) && r.offers(extDatasets)
}

// TakesSelection reports whether a conversation of def takes the phones,
// group and dataset a message is about: it has subagent or jobs, offered.
func (r *Runner) TakesSelection(def Definition) bool {
	return def.has(extSubagent) && r.offers(extSubagent) || def.has(extJobs) && r.offers(extJobs) || def.has(extRPA) && r.offers(extRPA)
}

// checkFor returns x cleaned up for a conversation of def whose folder is
// folder: ErrExtra past its limits, or for what def does not take: the
// screen and shared text without phone, files without a folder or the
// files or datasets extension, and a selection without tasks.
func (r *Runner) checkFor(def Definition, folder string, x Extra) (Extra, error) {
	x, err := x.Check()
	switch {
	case err != nil:
		return x, err
	case !def.HasPhone() && (x.Screen || x.Shared != ""),
		len(x.Files)+len(x.Pasted) > 0 && (folder == "" || !r.TakesFiles(def)),
		(len(x.Phones) > 0 || x.Group != "" || x.Dataset != "") && !r.TakesSelection(def):
		return x, ErrExtra
	}
	return x, nil
}

// personMessage is a later message of the person's to a conversation of def
// whose folder is folder, or the first of one without a phone: its words,
// the passages they quoted and its pictures, whether it asks about the
// screen, its files copied into the folder, and its context. Nothing is
// shared but with a phone's task (ErrExtra).
func (r *Runner) personMessage(def Definition, folder, text string, quotes []string, x Extra) (runtime.Message, error) {
	x, err := r.checkFor(def, folder, x)
	if err != nil || x.Shared != "" {
		return runtime.Message{}, ErrExtra
	}
	// Words or quotes first, so a message the runtime refuses leaves no files.
	if blank(text, quotes) {
		return runtime.Message{}, ErrEmpty
	}
	c, err := r.contextFor(folder, x)
	if err != nil {
		return runtime.Message{}, err
	}
	m := runtime.Message{Text: text, Quotes: quotes, Images: x.images()}
	if x.Screen || c != nil {
		m.Details, _ = json.Marshal(said{Screen: x.Screen, Context: c})
	}
	return m, nil
}

// messageContext is what a message of x is about, its files copied into
// folder's files/; nil when it is about nothing.
func (r *Runner) contextFor(folder string, x Extra) (*messageContext, error) {
	c := &messageContext{}
	names := map[string]string{}
	if r.opt.Phones != nil && len(x.Phones) > 0 {
		for _, d := range r.opt.Phones.Devices() {
			names[d.Info.ID] = d.Info.Name
		}
	}
	for _, id := range x.Phones {
		c.Phones = append(c.Phones, named{ID: id, Name: names[id]})
	}
	if x.Group != "" {
		g := named{ID: x.Group}
		if r.opt.Phones != nil {
			for _, gv := range r.opt.Phones.Groups() {
				if gv.ID == x.Group {
					g.Name = gv.Name
				}
			}
		}
		c.Group = &g
	}
	if x.Dataset != "" {
		d := named{ID: x.Dataset}
		if in, ok := r.tableNamed(x.Dataset); ok {
			d.Name = in.Name
		}
		c.Dataset = &d
	}
	dir := filepath.Join(folder, "files")
	if len(x.Files)+len(x.Pasted) > 0 {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	for _, src := range x.Files {
		f, err := attach(dir, src)
		if err != nil {
			return nil, err
		}
		c.Files = append(c.Files, f)
	}
	for _, text := range x.Pasted {
		f, err := keepPasted(dir, text)
		if err != nil {
			return nil, err
		}
		c.Files = append(c.Files, f)
	}
	if c.Phones == nil && c.Group == nil && c.Files == nil && c.Dataset == nil {
		return nil, nil
	}
	return c, nil
}

// attach copies the file at src into dir under its name, with a number
// added when dir has a file of that name.
func attach(dir, src string) (contextFile, error) {
	in, err := os.Open(src)
	if err != nil {
		return contextFile{}, err
	}
	defer in.Close()
	fi, err := in.Stat()
	switch {
	case err != nil:
		return contextFile{}, err
	case !fi.Mode().IsRegular() || fi.Size() > MaxFileBytes:
		return contextFile{}, ErrExtra
	}
	head := make([]byte, 8<<10)
	n, _ := io.ReadFull(in, head)
	head = head[:n]
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return contextFile{}, err
	}
	out, name, err := create(dir, filepath.Base(src))
	if err != nil {
		return contextFile{}, err
	}
	if _, err := io.Copy(out, io.LimitReader(in, MaxFileBytes)); err != nil {
		out.Close()
		os.Remove(filepath.Join(dir, name))
		return contextFile{}, err
	}
	if err := out.Close(); err != nil {
		return contextFile{}, err
	}
	return contextFile{Path: "files/" + name, Size: fi.Size(), Kind: fileKind(name, head)}, nil
}

// keepPasted keeps pasted text as files/pasted-<n>.txt.
func keepPasted(dir, text string) (contextFile, error) {
	if len(text) > MaxFileBytes || !utf8.ValidString(text) {
		return contextFile{}, ErrExtra
	}
	for n := 1; ; n++ {
		name := fmt.Sprintf("pasted-%d.txt", n)
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return contextFile{}, err
		}
		_, err = f.WriteString(text)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return contextFile{Path: "files/" + name, Size: int64(len(text)), Kind: "text"}, err
	}
}

// create makes a new file of dir named name, or name with a number added
// before its extension when that is taken.
func create(dir, name string) (*os.File, string, error) {
	if name == "" || name == "." || strings.HasPrefix(name, ".") {
		name = "file" + name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 1; ; n++ {
		try := name
		if n > 1 {
			try = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		f, err := os.OpenFile(filepath.Join(dir, try), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if os.IsExist(err) {
			continue
		}
		return f, try, err
	}
}

// tableFiles are the extensions of the files dataset_preview reads.
var tableFiles = []string{".csv", ".tsv", ".json", ".xlsx", ".xls", ".ods", ".numbers"}

// fileKind is what a file holds, by its name and first bytes: table,
// picture, text or binary.
func fileKind(name string, head []byte) string {
	switch {
	case slices.Contains(tableFiles, strings.ToLower(filepath.Ext(name))):
		return "table"
	case tools.DetectSupportedImageMimeType(head) != "":
		return "picture"
	case bytes.IndexByte(head, 0) < 0 && utf8.Valid(trimRune(head)):
		return "text"
	}
	return "binary"
}

// trimRune is b without a rune its end cuts.
func trimRune(b []byte) []byte {
	for i := 0; i < 3 && len(b) > 0 && !utf8.Valid(b); i++ {
		b = b[:len(b)-1]
	}
	return b
}
