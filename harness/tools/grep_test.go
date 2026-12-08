package tools

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func grepText(t *testing.T, dir string, params map[string]any) string {
	t.Helper()
	return mustExecute(t, NewGrepToolDefinition(dir, GrepToolOptions{}), params).Text()
}

func TestGrep(t *testing.T) {
	dir := tempDir(t)
	utf16le := func(s string) string {
		var b []byte
		for _, u := range utf16.Encode([]rune(s)) {
			b = append(b, byte(u), byte(u>>8))
		}
		return string(b)
	}
	writeFiles(t, dir, map[string]string{
		"example.txt":    "first line\nmatch line\nlast line",
		"context.txt":    "before\nmatch one\nafter\nmiddle\nmatch two\nafter two",
		"lone-cr.txt":    "before\rprogress\nneedle\nafter",
		"rg-context.txt": "a\nmatch one\nb\nmatch two\nmatch three\nc\nmatch four",
		"huge.txt":       "before\nneedle\nafter",
		"utf16.txt":      utf16le("\uFEFFbefore\nneedle 中文\nafter\n"),
		"mixed-cr.txt":   "one\rtwo needle\r\nnext\r\n",
		"exact.txt":      "match one\nx\nmatch two\ny",
		"fixture.txt":    "aXb\na.b\n",
		"bom.txt":        "\uFEFFneedle\n",
	})
	path := func(name string) string { return filepath.Join(dir, name) }
	for _, c := range []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"one file", map[string]any{"pattern": "match", "path": path("example.txt")}, "example.txt:2: match line"},
		{"limit and context", map[string]any{"pattern": "match", "path": path("context.txt"), "limit": 1, "context": 1},
			"context.txt-1- before\ncontext.txt:2: match one\ncontext.txt-3- after\n\n[1 matches limit reached. Use limit=2 for more, or refine pattern]"},
		// A lone CR in a line is content, as read shows it.
		{"a lone CR", map[string]any{"pattern": "needle", "path": path("lone-cr.txt"), "context": 1},
			"lone-cr.txt-1- before\rprogress\nlone-cr.txt:2: needle\nlone-cr.txt-3- after"},
		// Overlapping context once; a match in the last match's trailing
		// context shows as context.
		{"overlapping context", map[string]any{"pattern": "match", "path": path("rg-context.txt"), "context": 1, "limit": 2},
			"rg-context.txt-1- a\nrg-context.txt:2: match one\nrg-context.txt-3- b\nrg-context.txt:4: match two\nrg-context.txt-5- match three\n\n" +
				"[2 matches limit reached. Use limit=4 for more, or refine pattern]"},
		{"a huge context", map[string]any{"pattern": "needle", "path": path("huge.txt"), "context": 1e30},
			"huge.txt-1- before\nhuge.txt:2: needle\nhuge.txt-3- after"},
		{"UTF-16", map[string]any{"pattern": "needle", "path": path("utf16.txt"), "context": 1},
			"utf16.txt-1- before\nutf16.txt:2: needle 中文\nutf16.txt-3- after"},
		{"CRLF line endings", map[string]any{"pattern": "needle", "path": path("mixed-cr.txt")}, "mixed-cr.txt:1: one\rtwo needle"},
		{"CRLF line endings with context", map[string]any{"pattern": "needle", "path": path("mixed-cr.txt"), "context": 1},
			"mixed-cr.txt:1: one\rtwo needle\nmixed-cr.txt-2- next"},
		{"a regular expression", map[string]any{"pattern": "a.b", "path": path("fixture.txt")}, "fixture.txt:1: aXb\nfixture.txt:2: a.b"},
		{"literal", map[string]any{"pattern": "a.b", "path": path("fixture.txt"), "literal": true}, "fixture.txt:2: a.b"},
		{"ignoring case", map[string]any{"pattern": "AXB", "path": path("fixture.txt"), "ignoreCase": true}, "fixture.txt:1: aXb"},
		{"a UTF-8 BOM", map[string]any{"pattern": "^needle$", "path": path("bom.txt")}, "bom.txt:1: needle"},
		{"no match", map[string]any{"pattern": "--pre=x", "path": dir}, "No matches found"},
		{"a fractional limit", map[string]any{"pattern": "match", "path": path("exact.txt"), "limit": 1.5},
			"exact.txt:1: match one\n\n[1 matches limit reached. Use limit=2 for more, or refine pattern]"},
	} {
		if got := grepText(t, dir, c.params); got != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", c.name, got, c.want)
		}
	}
	// Exactly the limit is no limit reached.
	for _, context := range []int{0, 1} {
		res := mustExecute(t, NewGrepToolDefinition(dir, GrepToolOptions{}), map[string]any{"pattern": "match", "path": path("exact.txt"), "limit": 2, "context": context})
		if strings.Contains(res.Text(), "limit reached") || res.Details != nil {
			t.Errorf("exactly the limit, context %d: %q", context, res.Text())
		}
		if got := grepText(t, dir, map[string]any{"pattern": "match", "path": path("exact.txt"), "limit": 1, "context": context}); !strings.HasSuffix(got, "\n\n[1 matches limit reached. Use limit=2 for more, or refine pattern]") {
			t.Errorf("over the limit, context %d: %q", context, got)
		}
	}
	wantError(t, NewGrepToolDefinition(dir, GrepToolOptions{}), map[string]any{"pattern": "(", "path": dir}, "regex parse error")
	wantError(t, NewGrepToolDefinition(dir, GrepToolOptions{}), map[string]any{"pattern": "x", "path": "missing"}, "Path not found: "+path("missing"))
}

func TestGrepByteCap(t *testing.T) {
	dir := tempDir(t)
	line := "match " + strings.Repeat("x", 400)
	writeFiles(t, dir, map[string]string{
		"byte-cap.txt": strings.TrimSuffix(strings.Repeat(line+"\n", 200), "\n"),
		// 103 rows of 500 bytes and one of 12 join to exactly 50KB; one more
		// match follows.
		"x":        strings.Repeat(strings.Repeat("x", 490)+"\n", 103) + strings.Repeat("x", 7) + "\nextra x",
		"long.txt": "match " + strings.Repeat("é", 600),
	})
	grep := NewGrepToolDefinition(dir, GrepToolOptions{})
	res := mustExecute(t, grep, map[string]any{"pattern": "match", "path": filepath.Join(dir, "byte-cap.txt"), "limit": 150})
	d := res.Details.(*GrepToolDetails)
	if !strings.Contains(res.Text(), "150 matches limit reached") || !strings.Contains(res.Text(), "50.0KB limit reached") || d.MatchLimitReached != 150 || d.Truncation.TotalLines != 150 {
		t.Errorf("past the byte cap: %q %+v", res.Text()[len(res.Text())-200:], d)
	}
	res = mustExecute(t, grep, map[string]any{"pattern": "x", "path": filepath.Join(dir, "x"), "limit": 1000})
	if !strings.HasSuffix(res.Text(), "[50.0KB limit reached]") || res.Details.(*GrepToolDetails).Truncation.TotalLines != 105 {
		t.Errorf("exactly at the byte cap: %q", res.Text()[len(res.Text())-100:])
	}
	long := mustExecute(t, grep, map[string]any{"pattern": "match", "path": filepath.Join(dir, "long.txt")})
	if long.Text() != "long.txt:1: match "+strings.Repeat("é", 494)+"... [truncated]\n\n[Some lines truncated to 500 chars. Use read tool to see full lines]" || !strings.Contains(long.Text(), "Some lines truncated to 500 chars. Use read tool to see full lines") || !long.Details.(*GrepToolDetails).LinesTruncated {
		t.Errorf("a long line: %q", long.Text())
	}
}

// TestGrepGlob: the glob is relative to the searched folder, also through
// a symlink, and "./" and "!./" lead the same as without.
func TestGrepGlob(t *testing.T) {
	root := tempDir(t)
	repo := filepath.Join(root, "repo")
	writeFiles(t, repo, map[string]string{"migrations/main/a.js": "hello\n", "nested/migrations/main/b.js": "hello\n"})
	link := filepath.Join(root, "repo-link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{repo, link} {
		for glob, want := range map[string]string{
			"migrations/main/*.js":    "migrations/main/a.js:1: hello",
			"**/migrations/main/*.js": "migrations/main/a.js:1: hello\nnested/migrations/main/b.js:1: hello",
			"./migrations/main/*.js":  "migrations/main/a.js:1: hello",
			"!./migrations/**":        "nested/migrations/main/b.js:1: hello",
			"*.js":                    "migrations/main/a.js:1: hello\nnested/migrations/main/b.js:1: hello",
		} {
			got := strings.Split(grepText(t, dir, map[string]any{"pattern": "hello", "path": dir, "glob": glob}), "\n")
			slices.Sort(got)
			if strings.Join(got, "\n") != want {
				t.Errorf("%s in %s: %q", glob, dir, got)
			}
		}
	}
}

// TestGrepSkips: grep leaves out binary files, .git, node_modules and,
// in a repository, what .gitignore ignores; outside one, ripgrep reads no
// .gitignore.
func TestGrepSkips(t *testing.T) {
	dir := tempDir(t)
	writeFiles(t, dir, map[string]string{
		"bin.dat": "needle\x00", "node_modules/m.js": "needle", ".hidden/h.txt": "needle",
		".gitignore": "ignored.txt\n", "ignored.txt": "needle", "plain.txt": "needle",
	})
	if got := grepText(t, dir, map[string]any{"pattern": "needle"}); got != ".hidden/h.txt:1: needle\nignored.txt:1: needle\nplain.txt:1: needle" {
		t.Errorf("outside a repository: %q", got)
	}
	writeFiles(t, dir, map[string]string{".git/HEAD": "needle"})
	if got := grepText(t, dir, map[string]any{"pattern": "needle"}); got != ".hidden/h.txt:1: needle\nplain.txt:1: needle" {
		t.Errorf("in a repository: %q", got)
	}
}

// searchLines are lines a search reports.
type searchLines []SearchLine

func (searchLines) IsDirectory(string) (bool, error) { return true, nil }
func (s searchLines) Search(_ context.Context, _ SearchOptions, emit func(SearchLine) bool) error {
	for _, l := range s {
		if !emit(l) {
			return nil
		}
	}
	return nil
}

func TestGrepWithOperations(t *testing.T) {
	ops := searchLines{{Path: "a/x.go", LineNumber: 3, Text: "found\r\n", IsMatch: true}, {Path: "a/x.go", LineNumber: 4, Text: "next\n"}}
	res := mustExecute(t, NewGrepToolDefinition("/remote", GrepToolOptions{Operations: ops}), map[string]any{"pattern": "found"})
	if res.Text() != "a/x.go:3: found\na/x.go-4- next" {
		t.Errorf("%q", res.Text())
	}
	if !reflect.DeepEqual(mustExecute(t, NewGrepToolDefinition("/remote", GrepToolOptions{Operations: searchLines{}}), map[string]any{"pattern": "x"}).Text(), "No matches found") {
		t.Error("no lines")
	}
}
