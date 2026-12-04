package skills

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/harness/ai"
)

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// CheckName reports why name is not the name of a skill: 1 to 64 lowercase
// letters, digits and hyphens, none at its start or end and none doubled.
func CheckName(name string) error {
	if len(name) > 64 || !namePattern.MatchString(name) {
		return fmt.Errorf("name %q: 1 to 64 lowercase letters, digits and hyphens, none at the start or end, none doubled", name)
	}
	return nil
}

// Wrap is a skill's text, or a file of it, as the model reads it: in a
// <skill> that no tag in the text can end.
func (h Hooks) Wrap(name, file, text string) string {
	attrs := fmt.Sprintf("name=%q", name)
	if file != "" {
		attrs += fmt.Sprintf(" file=%q", file)
	}
	if h.Escape != nil {
		text = h.Escape(text)
	}
	return "<skill " + attrs + ">\n" + text + "\n</skill>"
}

// Answer is the skill tool's reply to c from the skills of set: the text it
// asks for, or why not.
func (h Hooks) Answer(set Set, c ai.ToolCall) string {
	name, _ := c.Arguments["name"].(string)
	file, _ := c.Arguments["file"].(string)
	name, file = strings.TrimSpace(name), strings.TrimSpace(file)
	if name == "" {
		return "error: invalid_argument\nname is required."
	}
	sk, ok := set.Get(name)
	if !ok {
		if h.Fallback != nil {
			if reply, ok := h.Fallback(name, file); ok {
				return reply
			}
		}
		var names []string
		for _, sk := range set.List() {
			names = append(names, sk.Name)
		}
		if h.Fallbacks != nil {
			names = append(names, h.Fallbacks()...)
		}
		return fmt.Sprintf("error: not_found\nNo skill named %q. Skills: %s.", name, strings.Join(names, ", "))
	}
	if file == "" {
		out := "settled\n" + h.Wrap(sk.Name, skillFileName, sk.Body)
		if len(sk.Files) > 0 {
			files := make([]string, len(sk.Files))
			for i, f := range sk.Files {
				files[i] = fmt.Sprintf("%s (%d KB)", f.Path, (f.Size+1023)>>10)
			}
			out += "\nFiles (skill {name, file}): " + strings.Join(files, ", ")
		}
		return out
	}
	text, err := set.Read(name, file)
	switch {
	case errors.Is(err, ErrFileNotFound):
		return fmt.Sprintf("error: not_found\nNo file %q in the skill.", file)
	case errors.Is(err, ErrPath):
		return "error: invalid_argument\nfile is a path inside the skill's folder, as its instructions give it, such as references/signin.md."
	case errors.Is(err, ErrNotText):
		return "error: not_text\nThe file is not text."
	case err != nil:
		return "error: internal\n" + err.Error()
	}
	return "settled\n" + h.Wrap(sk.Name, file, text)
}

// MaxAsked is how many skills words may ask for.
const MaxAsked = 3

var askPattern = regexp.MustCompile(`(?:^|\s)/skill:([a-z0-9-]+)`)

// Asked are the names words ask for with /skill:name, the first MaxAsked of
// them, in order.
func Asked(words string) []string {
	var names []string
	for _, m := range askPattern.FindAllStringSubmatch(words, -1) {
		if !slices.Contains(names, m[1]) && len(names) < MaxAsked {
			names = append(names, m[1])
		}
	}
	return names
}

// Ask is words that ask for the skills names, as Asked reads them: a
// /skill:name for each, then the words.
func Ask(names []string, words string) string {
	if len(names) == 0 {
		return words
	}
	calls := make([]string, len(names))
	for i, n := range names {
		calls[i] = "/skill:" + n
	}
	return strings.Join(calls, " ") + " " + words
}

// replaceFile writes data to path through a file beside it, which takes its
// place whole.
func replaceFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
