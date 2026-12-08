package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// findIn is what find gives for pattern in dir, its lines sorted, without
// notices; nil for no files.
func findIn(t *testing.T, dir, pattern string) []string {
	t.Helper()
	res := mustExecute(t, NewFindToolDefinition(dir, FindToolOptions{}), map[string]any{"pattern": pattern})
	text, _, _ := strings.Cut(res.Text(), "\n\n[")
	if text == "No files found matching pattern" {
		return nil
	}
	lines := strings.Split(text, "\n")
	slices.Sort(lines)
	return lines
}

func checkFind(t *testing.T, dir, pattern string, want ...string) {
	t.Helper()
	if got := findIn(t, dir, pattern); !reflect.DeepEqual(got, want) {
		t.Errorf("%s: %q, want %q", pattern, got, want)
	}
}

func TestFind(t *testing.T) {
	dir := tempDir(t)
	writeFiles(t, dir, map[string]string{".secret/hidden.txt": "", "visible.txt": "", ".gitignore": "ignored.txt\n", "ignored.txt": ""})
	checkFind(t, dir, "**/*.txt", ".secret/hidden.txt", "visible.txt")
	wantError(t, NewFindToolDefinition(dir, FindToolOptions{}), map[string]any{"pattern": "["}, "error parsing glob '[': unclosed character class; missing ']'")
	checkFind(t, dir, "--help")
	wantError(t, NewFindToolDefinition(dir, FindToolOptions{}), map[string]any{"pattern": "*", "path": "missing"}, "Path not found: "+filepath.Join(dir, "missing"))

	// fd matches nothing for a leading "./", so it is dropped.
	dir = tempDir(t)
	writeFiles(t, dir, map[string]string{"src/a.ts": "", "package.json": ""})
	for _, p := range []string{"./src/*.ts", "./src/**/*.ts", "././src/*.ts"} {
		checkFind(t, dir, p, "src/a.ts")
	}
	// Without a slash left, "./*.json" matches names at any depth.
	writeFiles(t, dir, map[string]string{"src/b.json": ""})
	checkFind(t, dir, "./*.json", "package.json", "src/b.json")
	// Folders end with a slash.
	checkFind(t, dir, "s*", "src/")
}

func TestFindLimits(t *testing.T) {
	dir := tempDir(t)
	writeFiles(t, dir, map[string]string{"a.txt": "", "b.txt": "", "c.txt": ""})
	find := NewFindToolDefinition(dir, FindToolOptions{})
	if res := mustExecute(t, find, map[string]any{"pattern": "*.txt", "limit": 3}); res.Text() != "a.txt\nb.txt\nc.txt" || res.Details != nil {
		t.Errorf("exactly the limit: %q", res.Text())
	}
	res := mustExecute(t, find, map[string]any{"pattern": "*.txt", "limit": 2})
	if res.Text() != "a.txt\nb.txt\n\n[2 results limit reached. Use limit=4 for more, or refine pattern]" || *res.Details.(*FindToolDetails) != (FindToolDetails{ResultLimitReached: 2}) {
		t.Errorf("over the limit: %q", res.Text())
	}
	for _, limit := range []float64{0, -5, 0.5, 1.9} {
		if res := mustExecute(t, find, map[string]any{"pattern": "*.txt", "limit": limit}); res.Text() != "a.txt\n\n[1 results limit reached. Use limit=2 for more, or refine pattern]" {
			t.Errorf("limit %v: %q", limit, res.Text())
		}
	}

	// Totals count what the byte cap drops.
	dir = tempDir(t)
	var names []string
	for i := range 300 {
		name := fmt.Sprintf("%03d%s.txt", i, strings.Repeat("x", 193))
		names = append(names, name)
		writeFiles(t, dir, map[string]string{name: ""})
	}
	res = mustExecute(t, NewFindToolDefinition(dir, FindToolOptions{}), map[string]any{"pattern": "*.txt"})
	want := TruncateHead(strings.Join(names, "\n"), TruncationOptions{MaxLines: 1 << 62})
	got := res.Details.(*FindToolDetails).Truncation
	got.MaxLines, want.MaxLines = 0, 0
	if *got != want || res.Details.(*FindToolDetails).ResultLimitReached != 0 || !strings.HasSuffix(res.Text(), "\n\n[50.0KB limit reached]") {
		t.Errorf("over the bytes: %+v", got)
	}
}

// listGlob gives a fixed list, and records the limits it was asked for.
type listGlob struct {
	results []string
	limits  *[]int
}

func (listGlob) Exists(string) bool { return true }
func (g listGlob) Glob(_, _ string, o GlobOptions) ([]string, error) {
	*g.limits = append(*g.limits, o.Limit)
	if !reflect.DeepEqual(o.Ignore, []string{"**/node_modules/**", "**/.git/**"}) {
		return nil, os.ErrInvalid
	}
	return g.results[:min(len(g.results), o.Limit)], nil
}

func TestFindWithGlobOperations(t *testing.T) {
	var limits []int
	exact := NewFindToolDefinition("/p", FindToolOptions{Operations: listGlob{[]string{"a.txt", "b.txt"}, &limits}})
	if res := mustExecute(t, exact, map[string]any{"pattern": "*.txt", "limit": 2}); res.Text() != "a.txt\nb.txt" || res.Details != nil {
		t.Errorf("exactly the limit: %q", res.Text())
	}
	over := NewFindToolDefinition("/p", FindToolOptions{Operations: listGlob{[]string{"a.txt", "b.txt", "c.txt"}, &limits}})
	if res := mustExecute(t, over, map[string]any{"pattern": "*.txt", "limit": 0}); res.Text() != "a.txt\n\n[1 results limit reached]" {
		t.Errorf("over the limit: %q", res.Text())
	}
	if !reflect.DeepEqual(limits, []int{3, 2}) {
		t.Errorf("limits asked: %v", limits)
	}
	slash, _ := filepath.Abs("/")
	project := filepath.Join(slash, "home", "user", "project")
	root := NewFindToolDefinition(slash, FindToolOptions{Operations: listGlob{[]string{project + string(filepath.Separator), filepath.Join(project, "file.txt")}, &limits}})
	if got := mustExecute(t, root, map[string]any{"pattern": "**"}).Text(); got != "home/user/project/\nhome/user/project/file.txt" {
		t.Errorf("from the root: %q", got)
	}
}

func TestRelativizeFindResultPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX paths")
	}
	for _, c := range [][3]string{
		{"/home/user/file.txt", "/", "home/user/file.txt"},
		{"/home/user/project/", "/", "home/user/project/"},
		{`/home/user/file\`, "/home/user", `file\`},
		{"/tmp/results/file.txt", "/workspace/project", "../../tmp/results/file.txt"},
		{"/tmp/results/dir/", "/workspace/project", "../../tmp/results/dir/"},
		{"src/a.ts", "/workspace", "src/a.ts"},
	} {
		if got := RelativizeFindResultPath(c[0], c[1]); got != c[2] {
			t.Errorf("%s in %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// TestFindPathPatterns are pi's regressions 3302 and 12066: a pattern with
// a slash matches the path below the search folder, anchored there.
func TestFindPathPatterns(t *testing.T) {
	dir := tempDir(t)
	writeFiles(t, dir, map[string]string{
		"some/parent/child/file.ext": "", "some/parent/child/test.spec.ts": "",
		"src/foo/bar/example.spec.ts": "", "src/direct.spec.ts": "", "src/a&b (1).ts": "",
	})
	checkFind(t, dir, "*.spec.ts", "some/parent/child/test.spec.ts", "src/direct.spec.ts", "src/foo/bar/example.spec.ts")
	// 'dir/**' matches below dir, not dir itself.
	checkFind(t, dir, "some/parent/child/**", "some/parent/child/file.ext", "some/parent/child/test.spec.ts")
	checkFind(t, dir, "**/parent/child/*", "some/parent/child/file.ext", "some/parent/child/test.spec.ts")
	checkFind(t, dir, "src/**/*.spec.ts", "src/direct.spec.ts", "src/foo/bar/example.spec.ts")
	checkFind(t, dir, "src/*.spec.ts", "src/direct.spec.ts")
	checkFind(t, dir, "{src,some}/**/[et]*.spec.ts", "some/parent/child/test.spec.ts", "src/foo/bar/example.spec.ts")
	checkFind(t, dir, "src/[!x]&b (1).ts", "src/a&b (1).ts")
	res := mustExecute(t, NewFindToolDefinition(dir, FindToolOptions{}), map[string]any{"pattern": "src/**/*.spec.ts", "limit": 1})
	if res.Details.(*FindToolDetails).ResultLimitReached != 1 || !strings.HasPrefix(res.Text(), "src/") {
		t.Errorf("a path pattern at the limit: %q", res.Text())
	}
	if runtime.GOOS != "windows" {
		writeFiles(t, dir, map[string]string{"src/*.ts": "", "src/other.ts": ""})
		checkFind(t, dir, `src/\*.ts`, "src/*.ts")
	}

	// Not through an ancestor folder of the same name.
	project := filepath.Join(tempDir(t), "src", "app")
	writeFiles(t, project, map[string]string{"src/a.ts": "", "lib/b.ts": "", "test/c.ts": "", "pkg/src/d.ts": ""})
	checkFind(t, project, "src/**/*.ts", "src/a.ts")
	checkFind(t, project, "app/**/*.ts")
	checkFind(t, project, "src/*.ts", "src/a.ts")
	checkFind(t, project, "./src/*.ts", "src/a.ts")
	checkFind(t, project, "pkg/src/*.ts", "pkg/src/d.ts")
	checkFind(t, project, "**/src/*.ts", "pkg/src/d.ts", "src/a.ts")
	checkFind(t, project, "**/src/**/*.ts", "pkg/src/d.ts", "src/a.ts")
	checkFind(t, project, "*.ts", "lib/b.ts", "pkg/src/d.ts", "src/a.ts", "test/c.ts")
	checkFind(t, project, filepath.ToSlash(project)+"/lib/*.ts", "lib/b.ts")
	link := filepath.Join(filepath.Dir(project), "link")
	if err := os.Symlink(project, link); err != nil {
		t.Fatal(err)
	}
	checkFind(t, link, "src/**/*.ts", "src/a.ts")

	// Glob characters in the search path are literal.
	odd := filepath.Join(tempDir(t), "w*?[1]{x,y}", "src")
	if runtime.GOOS == "windows" {
		odd = filepath.Join(tempDir(t), "w[1]{x,y}", "src")
	}
	writeFiles(t, odd, map[string]string{"src/a.ts": ""})
	checkFind(t, odd, "src/*.ts", "src/a.ts")

	// Smart case comes from the pattern, not the search path.
	upper := filepath.Join(tempDir(t), "Upper")
	writeFiles(t, upper, map[string]string{"src/A.ts": "", "src/b.ts": ""})
	checkFind(t, upper, "src/a.ts", "src/A.ts")
	checkFind(t, upper, "src/B.ts")
}

// TestFindIgnoreFiles: each .gitignore holds in its own folder (pi's
// regression 3303), as does .git/info/exclude in its repository; .git and
// node_modules are left out.
func TestFindIgnoreFiles(t *testing.T) {
	dir := tempDir(t)
	writeFiles(t, dir, map[string]string{
		"a/.gitignore": "ignored.txt\n", "a/deep/.gitignore": "secret.txt\n",
		"a/ignored.txt": "", "a/kept.txt": "", "a/deep/ignored.txt": "", "a/deep/secret.txt": "", "a/deep/kept.txt": "",
		"b/ignored.txt": "", "b/kept.txt": "", "root.txt": "",
		"node_modules/m.txt": "",
	})
	checkFind(t, dir, "**/*.txt", "a/deep/kept.txt", "a/kept.txt", "b/ignored.txt", "b/kept.txt", "root.txt")

	repo := tempDir(t)
	writeFiles(t, repo, map[string]string{
		".git/HEAD": "ref: refs/heads/main\n", ".git/info/exclude": "excluded.txt\n",
		".gitignore":   "build/\n*.log\n!keep.log\n/top.txt\n",
		"excluded.txt": "", "x.log": "", "keep.log": "", "top.txt": "", "sub/top.txt": "", "build/out.txt": "", "sub/build": "",
		// A repository inside starts its own rules.
		"inner/.git/HEAD": "", "inner/x.log": "",
	})
	checkFind(t, repo, "*", ".gitignore", "inner/", "inner/x.log", "keep.log", "sub/", "sub/build", "sub/top.txt")
}
