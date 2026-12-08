package tools

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// gitignoreRule is one pattern of an ignore file.
type gitignoreRule struct {
	m       *minimatch
	negate  bool
	dirOnly bool
}

// gitignore are the rules of one ignore file, whose patterns are relative
// to base.
type gitignore struct {
	base  string
	rules []gitignoreRule
}

// gitignoreOptions are how gitignore patterns match: with dots, without
// braces, case-sensitive, as git's wildmatch does.
var gitignoreOptions = minimatchOptions{dot: true, nobrace: true, nonegate: true, nocomment: true}

// compileGitignoreRule compiles one line of an ignore file, false for a
// blank line or a comment. A pattern without a slash but at its end
// matches at any depth; one with a slash is anchored at the base.
func compileGitignoreRule(line string) (gitignoreRule, bool) {
	line = strings.TrimSuffix(line, "\r")
	// Trailing spaces go unless escaped.
	for strings.HasSuffix(line, " ") && !strings.HasSuffix(line, `\ `) {
		line = line[:len(line)-1]
	}
	if line == "" || strings.HasPrefix(line, "#") {
		return gitignoreRule{}, false
	}
	var r gitignoreRule
	switch {
	case strings.HasPrefix(line, "!"):
		r.negate, line = true, line[1:]
	case strings.HasPrefix(line, `\!`), strings.HasPrefix(line, `\#`):
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly, line = true, strings.TrimRight(line, "/")
	}
	if line == "" {
		return gitignoreRule{}, false
	}
	if strings.Contains(line, "/") {
		line = strings.TrimPrefix(line, "/")
	} else {
		line = "**/" + line
	}
	r.m = newMinimatch(line, gitignoreOptions)
	return r, true
}

// readGitignore reads the ignore file at path for base; nil when there is
// none.
func readGitignore(path, base string) *gitignore {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	g := &gitignore{base: base}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if r, ok := compileGitignoreRule(sc.Text()); ok {
			g.rules = append(g.rules, r)
		}
	}
	return g
}

// match says whether g ignores the entry at path: true or false when a
// rule decides, the last one that matches; decided false when none does.
func (g *gitignore) match(path string, isDir bool) (ignored, decided bool) {
	rel, err := filepath.Rel(g.base, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false, false
	}
	rel = filepath.ToSlash(rel)
	for i := len(g.rules) - 1; i >= 0; i-- {
		r := g.rules[i]
		if r.dirOnly && !isDir {
			continue
		}
		if r.m.match(rel, false) {
			return !r.negate, true
		}
	}
	return false, false
}

// ignoreStack are the ignore files that apply in a folder, from the
// weakest: the global excludes file, the repository's info/exclude, then
// each .gitignore from the repository's root down.
type ignoreStack []*gitignore

// ignored reports whether the stack ignores the entry at path.
func (s ignoreStack) ignored(path string, isDir bool) bool {
	for i := len(s) - 1; i >= 0; i-- {
		if ignored, decided := s[i].match(path, isDir); decided {
			return ignored
		}
	}
	return false
}

// with is s and g, a new stack; s when g is nil.
func (s ignoreStack) with(g *gitignore) ignoreStack {
	if g == nil {
		return s
	}
	return append(s[:len(s):len(s)], g)
}

// isGitRepo reports whether dir is a repository's root: it holds .git.
func isGitRepo(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// repoStack is the stack of a repository's root: the global excludes file
// and info/exclude.
func repoStack(root string) ignoreStack {
	var s ignoreStack
	s = s.with(globalExcludes(root))
	return s.with(readGitignore(filepath.Join(root, ".git", "info", "exclude"), root))
}

// globalExcludes is git's core.excludesFile, from the person's git config,
// or its default $XDG_CONFIG_HOME/git/ignore, with patterns relative to
// base.
func globalExcludes(base string) *gitignore {
	home, _ := os.UserHomeDir()
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" && home != "" {
		config = filepath.Join(home, ".config")
	}
	path := ""
	for _, c := range []string{filepath.Join(config, "git", "config"), filepath.Join(home, ".gitconfig")} {
		if p := excludesFileSetting(c); p != "" {
			path = p
		}
	}
	if path == "" {
		if config == "" {
			return nil
		}
		path = filepath.Join(config, "git", "ignore")
	}
	if strings.HasPrefix(path, "~/") && home != "" {
		path = filepath.Join(home, path[2:])
	}
	return readGitignore(path, base)
}

// excludesFileSetting is core.excludesFile in the git config file at path.
func excludesFileSetting(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	section, value := "", ""
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.TrimSpace(strings.Trim(line, "[]")))
			continue
		}
		key, v, ok := strings.Cut(line, "=")
		if ok && section == "core" && strings.EqualFold(strings.TrimSpace(key), "excludesfile") {
			value = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return value
}

// ancestorStack is the stack that applies in dir: from the repository
// dir is in, or, outside one, from every folder above it when git rules
// apply outside repositories (allGit), else none.
func ancestorStack(dir string, allGit bool) (s ignoreStack, inRepo bool) {
	var chain []string
	for d := dir; ; d = filepath.Dir(d) {
		chain = append(chain, d)
		if isGitRepo(d) {
			inRepo = true
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	if !inRepo && !allGit {
		return nil, false
	}
	top := chain[len(chain)-1]
	if inRepo {
		s = repoStack(top)
	} else {
		s = s.with(globalExcludes(dir))
	}
	for i := len(chain) - 1; i >= 0; i-- {
		s = s.with(readGitignore(filepath.Join(chain[i], ".gitignore"), chain[i]))
	}
	return s, inRepo
}
