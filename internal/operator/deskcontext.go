package operator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/tools"
)

// A desk's message carries what the person had selected or open as they
// wrote it, its context: the phones selected on All phones, the group the
// wall shows, the files they attached and the dataset open on the Datasets
// page. It is kept in the message's details and composed into it as a
// <context> of its own; in a task tool, selection means its phones.

// deskContext is the context of a desk's message.
type deskContext struct {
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
func contextOf(details json.RawMessage) *deskContext {
	var s said
	if len(details) == 0 || json.Unmarshal(details, &s) != nil {
		return nil
	}
	return s.Context
}

// contextTags are the tags a name in a context could pass off as Automan's
// or the person's.
var contextTags = tagsOf("context", "message", "quote")

// text is the context as the model reads it, before the message's words.
func (c *deskContext) text() string {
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

// deskMessage is a message of the person's to a conversation without a
// phone whose folder is folder: its words and pictures, its files copied
// into the folder (none without one), and its context.
func (r *Runner) deskMessage(folder, text string, quotes []string, x Extra) (runtime.Message, error) {
	x, err := x.Check()
	if err != nil || x.Screen || x.Shared != "" || folder == "" && len(x.Files)+len(x.Pasted) > 0 {
		return runtime.Message{}, ErrExtra
	}
	// Words or quotes first, so a message the runtime refuses leaves no files.
	if strings.TrimSpace(text) == "" && !slices.ContainsFunc(quotes, func(q string) bool { return strings.TrimSpace(q) != "" }) {
		return runtime.Message{}, ErrEmpty
	}
	c := &deskContext{}
	names := map[string]string{}
	if r.opt.Phones != nil {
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
			return runtime.Message{}, err
		}
	}
	for _, src := range x.Files {
		f, err := attach(dir, src)
		if err != nil {
			return runtime.Message{}, err
		}
		c.Files = append(c.Files, f)
	}
	for _, text := range x.Pasted {
		f, err := keepPasted(dir, text)
		if err != nil {
			return runtime.Message{}, err
		}
		c.Files = append(c.Files, f)
	}
	m := runtime.Message{Text: text, Quotes: quotes, Images: x.images()}
	if c.Phones != nil || c.Group != nil || c.Files != nil || c.Dataset != nil {
		m.Details, _ = json.Marshal(said{Context: c})
	}
	return m, nil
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
