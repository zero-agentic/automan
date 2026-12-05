// Package skills keeps an app's skills: folders in the Agent Skills format
// (https://agentskills.io/specification), each a SKILL.md with a name and a
// description, and files it names. The model reads a skill's text with the
// skill tool. A skill is text: nothing of it is ever run.
package skills

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/zero-agentic/automan/harness/frontmatter"
)

// Limits of the skills.
const (
	MaxSkills    = 30       // skills of a folder
	MaxText      = 32 << 10 // bytes of SKILL.md
	MaxFiles     = 50       // files besides SKILL.md
	MaxBytes     = 1 << 20  // bytes of those files together
	MaxFileBytes = 256 << 10
	MaxRead      = 32 << 10 // bytes of a file the model reads at once

	maxSkillDescription = 1024
	maxSkillCompat      = 500
	maxSkillEntries     = 1000 // entries of a folder that import looks at
	longSkillLines      = 500  // the spec asks for SKILL.md under this

	skillFileName = "SKILL.md"
)

// OffFile is the file of skills/ that keeps the names switched off.
const OffFile = "off.json"

// Errors of the skills. The skill tool answers not_found for ErrNotFound and
// ErrFileNotFound, invalid_argument for ErrPath and not_text for ErrNotText.
var (
	ErrInvalid = errors.New("not a valid skill")
	ErrFull    = fmt.Errorf("at most %d skills are kept", MaxSkills)
	ErrExists  = errors.New("a skill of that name exists")
	ErrChanged = errors.New("the skill changed since the preview")
	ErrNoDir   = errors.New("no skills are kept here")

	ErrNotFound     = errors.New("no such skill")
	ErrFileNotFound = errors.New("no such file in the skill")
	ErrPath         = errors.New("a skill's file is named by a relative path inside its folder")
	ErrNotText      = errors.New("the file is not text")
)

// Hooks are the app's part of its skills. Every field is optional.
type Hooks struct {
	// Reserved says why no skill may take name; nil when one may.
	Reserved func(name string) error
	// Validate is the app's check of a skill read from its SKILL.md.
	Validate func(sk Skill) error
	// Fallback is the skill tool's reply for a name that is no skill, and
	// false when the app knows no such name either. Fallbacks are the names
	// it knows, which a reply about an unknown name lists.
	Fallback  func(name, file string) (string, bool)
	Fallbacks func() []string
	// Escape keeps a skill's text from ending the tag it is wrapped in.
	Escape func(text string) string
	// Err is the error a person reads for one the store returns.
	Err func(err error) error
}

// File is a file of a skill besides SKILL.md.
type File struct {
	Path string // relative to the skill's folder, with slashes
	Size int64
}

// Skill is a skill of the folder.
type Skill struct {
	Name        string
	Description string
	Metadata    map[string]string // the front matter's metadata
	Body        string            // SKILL.md without its front matter
	Text        string            // SKILL.md as it is in the folder
	Dir         string
	Files       []File // text files only, by path
	// On is false for a skill switched off: Snapshot leaves it out.
	On bool
}

// Problem is a folder of the skills that is not loaded, and why.
type Problem struct {
	Name string // the folder, or the file
	Err  error
}

// NotKeptReason is why import leaves a file out.
type NotKeptReason string

const (
	NotKeptSymlink NotKeptReason = "symlink"
	NotKeptSpecial NotKeptReason = "special" // a device, a socket, a pipe
	NotKeptHidden  NotKeptReason = "hidden"  // a name that starts with a dot
	NotKeptLarge   NotKeptReason = "large"   // over MaxFileBytes
	NotKeptNotText NotKeptReason = "not_text"
)

// NotKept is a file or folder that import leaves out.
type NotKept struct {
	Path string
	Why  NotKeptReason
}

// Preview is what importing a folder would keep, read without writing
// anything.
type Preview struct {
	Src     string
	Skill   Skill // as kept: Dir is where it would go
	NotKept []NotKept
	Exists  bool // a skill of that name is kept already
	Long    bool // SKILL.md has more lines than the spec asks for
}

// Store is a folder of skills.
type Store struct {
	dir   string
	hooks Hooks
	mu    sync.Mutex // serves the writers
}

// Open returns the skills kept in dir; an empty dir has none.
func Open(dir string, h Hooks) *Store { return &Store{dir: dir, hooks: h} }

// err is err as a person reads it.
func (s *Store) err(err error) error {
	if err == nil || s == nil || s.hooks.Err == nil {
		return err
	}
	return s.hooks.Err(err)
}

func (s *Store) folder() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// skillError is the reason a skill is refused, as a person reads it; it is
// an ErrInvalid.
type skillError string

func (e skillError) Error() string { return string(e) }

func (e skillError) Is(target error) bool { return target == ErrInvalid }

func invalidSkill(format string, args ...any) error {
	return skillError(fmt.Sprintf(format, args...))
}

type skillFront struct {
	Name          string            `yaml:"name"`
	Description   string            `yaml:"description"`
	Compatibility string            `yaml:"compatibility"`
	Metadata      map[string]string `yaml:"metadata"`
}

// parse checks a SKILL.md. folder is the name it must have, "" when it
// has none yet.
func (h Hooks) parse(folder string, data []byte) (Skill, error) {
	if len(data) > MaxText {
		return Skill{}, invalidSkill("SKILL.md has %d bytes, more than %d", len(data), MaxText)
	}
	if !isText(data) {
		return Skill{}, invalidSkill("SKILL.md is not text")
	}
	head, body, err := frontmatter.Split(data)
	if err != nil {
		return Skill{}, invalidSkill("%v", err)
	}
	var f skillFront
	if err := frontmatter.Decode(head, &f, false); err != nil {
		return Skill{}, invalidSkill("%v", err)
	}
	if err := CheckName(f.Name); err != nil {
		return Skill{}, invalidSkill("%v", err)
	}
	if folder != "" && f.Name != folder {
		return Skill{}, invalidSkill("the name %q is not its folder's, %q", f.Name, folder)
	}
	if h.Reserved != nil {
		if err := h.Reserved(f.Name); err != nil {
			return Skill{}, invalidSkill("%v", err)
		}
	}
	sk := Skill{Name: f.Name, Description: strings.TrimSpace(f.Description), Metadata: f.Metadata, Body: strings.TrimSpace(string(body)), Text: string(data)}
	if n := utf8.RuneCountInString(sk.Description); n < 1 || n > maxSkillDescription {
		return Skill{}, invalidSkill("the description has %d characters, not 1 to %d", n, maxSkillDescription)
	}
	if n := utf8.RuneCountInString(f.Compatibility); n > maxSkillCompat {
		return Skill{}, invalidSkill("compatibility has %d characters, more than %d", n, maxSkillCompat)
	}
	if h.Validate != nil {
		if err := h.Validate(sk); err != nil {
			return Skill{}, invalidSkill("%v", err)
		}
	}
	return sk, nil
}

// isText reports whether data is text: UTF-8 without NUL.
func isText(data []byte) bool {
	return utf8.Valid(data) && !bytes.Contains(data, []byte{0})
}

var errNotRegular = errors.New("not a regular file")

// readUpTo reads a regular file of root, at most max+1 bytes.
func readUpTo(root *os.Root, name string, max int64) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max+1))
}

type keptFile struct {
	File
	data []byte
}

var errTooManyEntries = invalidSkill("the folder has more than %d entries", maxSkillEntries)

// scanFiles returns the files of a skill's folder that are kept, and the
// ones left out. SKILL.md is neither.
func scanFiles(root *os.Root) (kept []keptFile, left []NotKept, err error) {
	fsys := root.FS()
	n := 0
	var total int64
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == "." {
			return nil
		}
		if n++; n > maxSkillEntries {
			return errTooManyEntries
		}
		skip := func(why NotKeptReason) error {
			left = append(left, NotKept{p, why})
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case strings.HasPrefix(d.Name(), "."):
			return skip(NotKeptHidden)
		case d.Type()&fs.ModeSymlink != 0:
			return skip(NotKeptSymlink)
		case d.IsDir() || p == skillFileName:
			return nil
		case !d.Type().IsRegular():
			return skip(NotKeptSpecial)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > MaxFileBytes {
			return skip(NotKeptLarge)
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		if !isText(data) {
			return skip(NotKeptNotText)
		}
		kept = append(kept, keptFile{File{p, int64(len(data))}, data})
		// Refuse as soon as there is too much, rather than read a folder of
		// large files whole.
		total += int64(len(data))
		switch {
		case len(kept) > MaxFiles:
			return invalidSkill("more than %d files", MaxFiles)
		case total > MaxBytes:
			return invalidSkill("the files have more than %d bytes", MaxBytes)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return kept, left, nil
}

func filesOf(kept []keptFile) []File {
	out := make([]File, len(kept))
	for i, k := range kept {
		out[i] = k.File
	}
	return out
}

// read reads the skill in the folder name of dir.
func (h Hooks) read(dir, name string) (Skill, error) {
	root, err := os.OpenRoot(filepath.Join(dir, name))
	if err != nil {
		return Skill{}, err
	}
	defer root.Close()
	data, err := readUpTo(root, skillFileName, MaxText)
	if errors.Is(err, fs.ErrNotExist) {
		return Skill{}, invalidSkill("no SKILL.md")
	}
	if err != nil {
		return Skill{}, invalidSkill("SKILL.md is not a readable file")
	}
	sk, err := h.parse(name, data)
	if err != nil {
		return Skill{}, err
	}
	kept, _, err := scanFiles(root)
	if err != nil {
		return Skill{}, err
	}
	sk.Dir, sk.Files = filepath.Join(dir, name), filesOf(kept)
	return sk, nil
}

// loadAll reads every skill of the folder, without the limit on their number
// and the Off state.
func (s *Store) loadAll() (list []Skill, problems []Problem) {
	if s.folder() == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []Problem{{Err: err}}
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		sk, err := s.hooks.read(s.dir, e.Name())
		if err != nil {
			problems = append(problems, Problem{e.Name(), err})
			continue
		}
		list = append(list, sk)
	}
	return list, problems
}

// List returns the skills by name, the ones switched off too, and what is
// wrong with the folders that are not skills. It reads the folder each time.
func (s *Store) List() ([]Skill, []Problem) {
	list, problems := s.loadAll()
	if len(list) > MaxSkills {
		for _, sk := range list[MaxSkills:] {
			problems = append(problems, Problem{sk.Name, ErrFull})
		}
		list = list[:MaxSkills]
	}
	if s.folder() != "" {
		off, err := s.readOff(list)
		if err != nil {
			problems = append(problems, Problem{OffFile, err})
		}
		for i := range list {
			list[i].On = !off[list[i].Name]
		}
	}
	for i := range problems {
		problems[i].Err = s.err(problems[i].Err)
	}
	sort.Slice(problems, func(i, j int) bool { return problems[i].Name < problems[j].Name })
	return list, problems
}

// Set is the skills a conversation works with, as they were when it began.
// A skill edited or deleted afterwards does not change it.
type Set struct {
	skills []Skill // by name
}

// Snapshot returns the skills that are on.
func (s *Store) Snapshot() Set {
	list, _ := s.List()
	return Set{skills: slices.DeleteFunc(list, func(sk Skill) bool { return !sk.On })}
}

// Only returns the skills of the set that are among names.
func (set Set) Only(names []string) Set {
	return Set{skills: slices.DeleteFunc(slices.Clone(set.skills), func(sk Skill) bool { return !slices.Contains(names, sk.Name) })}
}

// List returns the skills by name.
func (set Set) List() []Skill { return slices.Clone(set.skills) }

// Get returns the skill of that name.
func (set Set) Get(name string) (Skill, bool) {
	i := sort.Search(len(set.skills), func(i int) bool { return set.skills[i].Name >= name })
	if i < len(set.skills) && set.skills[i].Name == name {
		return set.skills[i], true
	}
	return Skill{}, false
}

// Read returns a file of a skill by the path its instructions give, at most
// MaxRead bytes of it; a longer file ends in a line that says so. The
// name is looked up in the set, never made into a path; the file is opened
// inside the skill's folder, whatever links it holds.
func (set Set) Read(name, file string) (string, error) {
	sk, ok := set.Get(name)
	if !ok {
		return "", ErrNotFound
	}
	clean := path.Clean(file)
	if file == "" || path.IsAbs(file) || strings.ContainsAny(file, "\x00\\") ||
		clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", ErrPath
	}
	root, err := os.OpenRoot(sk.Dir)
	if err != nil {
		return "", fileError(err)
	}
	defer root.Close()
	data, err := readUpTo(root, filepath.FromSlash(clean), MaxRead)
	if err != nil {
		return "", fileError(err)
	}
	cut := len(data) > MaxRead
	if cut {
		data = data[:MaxRead]
		data = trimPartialRune(data)
	}
	if !isText(data) {
		return "", ErrNotText
	}
	if cut {
		return string(data) + "\n[cut at 32 KB]", nil
	}
	return string(data), nil
}

// trimPartialRune drops a rune that a cut left unfinished.
func trimPartialRune(b []byte) []byte {
	for i := 1; i <= utf8.UTFMax && i <= len(b); i++ {
		if utf8.RuneStart(b[len(b)-i]) {
			if !utf8.FullRune(b[len(b)-i:]) {
				return b[:len(b)-i]
			}
			return b
		}
	}
	return b
}

func fileError(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errNotRegular) {
		return ErrFileNotFound
	}
	return ErrPath
}

// Preview reads the folder src, which holds a skill, and says what Import
// would keep. It writes nothing.
func (s *Store) Preview(src string) (Preview, error) {
	p, _, err := s.preview(src)
	return p, s.err(err)
}

func (s *Store) preview(src string) (Preview, []keptFile, error) {
	root, err := os.OpenRoot(src)
	if err != nil {
		return Preview{}, nil, err
	}
	defer root.Close()
	data, err := readUpTo(root, skillFileName, MaxText)
	if errors.Is(err, fs.ErrNotExist) {
		return Preview{}, nil, invalidSkill("no SKILL.md")
	}
	if err != nil {
		return Preview{}, nil, invalidSkill("SKILL.md is not a readable file")
	}
	sk, err := s.hooks.parse("", data)
	if err != nil {
		return Preview{}, nil, err
	}
	kept, left, err := scanFiles(root)
	if err != nil {
		return Preview{}, nil, err
	}
	sk.Dir, sk.Files = filepath.Join(s.folder(), sk.Name), filesOf(kept)
	p := Preview{Src: src, Skill: sk, NotKept: left, Long: bytes.Count(data, []byte("\n")) > longSkillLines}
	if s.folder() != "" {
		if _, err := os.Lstat(sk.Dir); err == nil {
			p.Exists = true
		} else if all, _ := s.loadAll(); len(all) >= MaxSkills {
			return Preview{}, nil, ErrFull
		}
	}
	return p, kept, nil
}

// Import keeps the skill that Preview showed. A skill of that name is
// replaced only when replace is set; its On state stays. The folder is read
// again, and a change since the preview is refused.
func (s *Store) Import(p Preview, replace bool) error {
	return s.err(s.importSkill(p, replace))
}

func (s *Store) importSkill(p Preview, replace bool) error {
	if s.folder() == "" {
		return ErrNoDir
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now, kept, err := s.preview(p.Src)
	if err != nil {
		return err
	}
	if now.Skill.Text != p.Skill.Text || !slices.Equal(now.Skill.Files, p.Skill.Files) {
		return ErrChanged
	}
	if now.Exists && !replace {
		return ErrExists
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(s.dir, ".import-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	files := append([]keptFile{{File{Path: skillFileName}, []byte(now.Skill.Text)}}, kept...)
	for _, f := range files {
		to := filepath.Join(tmp, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(to, f.data, 0o600); err != nil {
			return err
		}
	}
	dest := now.Skill.Dir
	if !now.Exists {
		return os.Rename(tmp, dest)
	}
	old := tmp + ".old"
	if err := os.Rename(dest, old); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Rename(old, dest)
		return err
	}
	return os.RemoveAll(old)
}

// Edit is what the editor sets of a skill. Metadata sets those keys of the
// front matter's metadata; an empty value removes its key.
type Edit struct {
	Name, Description string
	Metadata          map[string]string
	Body              string
}

// Write keeps a skill from the editor. old is the skill's name before the
// edit: "" creates it, the name of an existing skill edits it in place, and
// another name than e.Name renames it, with its files and its On state. A
// name that is taken is refused. The fields of the front matter that the edit
// does not set stay as they were.
func (s *Store) Write(old string, e Edit) error {
	return s.err(s.write(old, e))
}

func (s *Store) write(old string, e Edit) error {
	if s.folder() == "" {
		return ErrNoDir
	}
	if err := CheckName(e.Name); err != nil {
		return invalidSkill("%v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dest := filepath.Join(s.dir, e.Name)
	_, err := os.Lstat(dest)
	taken := err == nil
	var prev []byte
	if old == "" {
		if taken {
			return ErrExists
		}
		if all, _ := s.loadAll(); len(all) >= MaxSkills {
			return ErrFull
		}
	} else {
		from, err := s.skillFolder(old, false)
		if err != nil {
			return err
		}
		if old != e.Name && taken {
			return ErrExists
		}
		if root, err := os.OpenRoot(from); err == nil {
			prev, _ = readUpTo(root, skillFileName, MaxText)
			root.Close()
		}
	}
	text, err := composeSkill(prev, e)
	if err != nil {
		return err
	}
	if _, err := s.hooks.parse(e.Name, text); err != nil {
		return err
	}
	if old != "" && old != e.Name {
		return s.rename(old, e.Name, text)
	}
	if err := replaceFile(filepath.Join(dest, skillFileName), text); err != nil {
		if old == "" {
			os.Remove(dest)
		}
		return err
	}
	return nil
}

// rename moves the folder of a skill and gives it the new SKILL.md; a
// failure leaves the old skill as it was.
func (s *Store) rename(old, name string, text []byte) error {
	from, to := filepath.Join(s.dir, old), filepath.Join(s.dir, name)
	staged := filepath.Join(s.dir, "."+name+".SKILL.md")
	if err := replaceFile(staged, text); err != nil {
		return err
	}
	defer os.Remove(staged)
	all, _ := s.loadAll()
	off, _ := s.readOff(all)
	if off[old] || off[name] {
		next := maps.Clone(off)
		delete(next, old)
		delete(next, name)
		next[name] = off[old]
		if err := s.writeOff(next); err != nil {
			return err
		}
		defer func() {
			if _, err := os.Lstat(from); err == nil { // the move failed
				s.writeOff(off)
			}
		}()
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	if err := os.Rename(staged, filepath.Join(to, skillFileName)); err != nil {
		os.Rename(to, from)
		return err
	}
	return nil
}

// composeSkill returns SKILL.md with the fields that e sets put in the front
// matter of prev, which it otherwise keeps, and the body of e.
func composeSkill(prev []byte, e Edit) ([]byte, error) {
	var doc yaml.Node
	if head, _, err := frontmatter.Split(prev); err == nil {
		if yaml.Unmarshal(head, &doc) != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
			doc = yaml.Node{}
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	fields := doc.Content[0]
	setField(fields, "name", e.Name)
	setField(fields, "description", strings.TrimSpace(e.Description))
	for _, key := range slices.Sorted(maps.Keys(e.Metadata)) {
		setMetadata(fields, key, e.Metadata[key])
	}
	var head bytes.Buffer
	enc := yaml.NewEncoder(&head)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return []byte("---\n" + head.String() + "---\n" + strings.TrimSpace(e.Body) + "\n"), nil
}

// fieldIndex is the place of a key in a YAML mapping's content, or -1.
func fieldIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// setField sets a string field of a YAML mapping, at the end when it has none.
func setField(m *yaml.Node, key, value string) {
	v := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
	if i := fieldIndex(m, key); i >= 0 {
		v.HeadComment, v.LineComment = m.Content[i+1].HeadComment, m.Content[i+1].LineComment
		m.Content[i+1] = v
		return
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
}

// setMetadata sets a key of the metadata mapping, or removes the key when
// value is empty, and the mapping with it when it is left empty.
func setMetadata(m *yaml.Node, key, value string) {
	i := fieldIndex(m, "metadata")
	var meta *yaml.Node
	if i >= 0 && m.Content[i+1].Kind == yaml.MappingNode {
		meta = m.Content[i+1]
	}
	if value == "" {
		if meta == nil {
			return
		}
		if j := fieldIndex(meta, key); j >= 0 {
			meta.Content = slices.Delete(meta.Content, j, j+2)
		}
		if len(meta.Content) == 0 {
			m.Content = slices.Delete(m.Content, i, i+2)
		}
		return
	}
	if meta == nil {
		meta = &yaml.Node{Kind: yaml.MappingNode}
		if i >= 0 {
			m.Content[i+1] = meta
		} else {
			m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "metadata"}, meta)
		}
	}
	setField(meta, key, value)
}

// Delete removes a skill with its files, or a folder that is not a skill.
func (s *Store) Delete(name string) error {
	return s.err(s.delete(name))
}

func (s *Store) delete(name string) error {
	if s.folder() == "" {
		return ErrNoDir
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.skillFolder(name, false)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return s.setOff(name, false)
}

// SetOn switches a skill on or off. An off skill stays in the folder and
// shows in List; Snapshot leaves it out.
func (s *Store) SetOn(name string, on bool) error {
	return s.err(s.setOn(name, on))
}

func (s *Store) setOn(name string, on bool) error {
	if s.folder() == "" {
		return ErrNoDir
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.skillFolder(name, true); err != nil {
		return err
	}
	return s.setOff(name, !on)
}

// skillFolder returns the folder of a skill that is there. A name that is
// not a skill's is accepted unless valid is set: Delete removes the folders
// that List shows as problems.
func (s *Store) skillFolder(name string, valid bool) (string, error) {
	plain := name != "" && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, "/\\\x00")
	if !plain || valid && CheckName(name) != nil {
		return "", ErrNotFound
	}
	dir := filepath.Join(s.dir, name)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return "", ErrNotFound
	}
	return dir, nil
}

// readOff returns the names switched off. A file that cannot be
// read leaves every skill of list off, with the error: nothing is run that
// may have been switched off.
func (s *Store) readOff(list []Skill) (map[string]bool, error) {
	off, err := s.readOffFile()
	if err != nil {
		off = make(map[string]bool, len(list))
		for _, sk := range list {
			off[sk.Name] = true
		}
	}
	return off, err
}

func (s *Store) readOffFile() (map[string]bool, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, OffFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		return nil, fmt.Errorf("not a JSON list of names: %w", err)
	}
	off := make(map[string]bool, len(names))
	for _, n := range names {
		off[n] = true
	}
	return off, nil
}

// setOff adds name to the file of the switched-off skills or drops it. A
// file that cannot be read is written anew from the state it stood for, every
// skill off.
func (s *Store) setOff(name string, off bool) error {
	all, _ := s.loadAll()
	set, _ := s.readOff(all)
	if set == nil {
		set = map[string]bool{}
	}
	if set[name] == off {
		return nil
	}
	if off {
		set[name] = true
	} else {
		delete(set, name)
	}
	return s.writeOff(set)
}

// writeOff writes the file of the switched-off skills.
func (s *Store) writeOff(set map[string]bool) error {
	names := make([]string, 0, len(set))
	for n, off := range set {
		if off {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	data, err := json.MarshalIndent(names, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(s.dir, OffFile), data)
}
