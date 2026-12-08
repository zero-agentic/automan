package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWrite(t *testing.T) {
	dir := tempDir(t)
	write := NewWriteToolDefinition(dir, WriteToolOptions{})
	path := filepath.Join(dir, "write-test.txt")
	res := mustExecute(t, write, map[string]any{"path": path, "content": "Test content"})
	if res.Text() != "Successfully wrote to "+path || res.Details != nil || readString(t, path) != "Test content" {
		t.Errorf("a write: %q", res.Text())
	}
	nested := filepath.Join("nested", "dir", "test.txt")
	if res := mustExecute(t, write, map[string]any{"path": nested, "content": "Nested content"}); res.Text() != "Successfully wrote to "+nested ||
		readString(t, filepath.Join(dir, nested)) != "Nested content" {
		t.Errorf("parent folders: %q", res.Text())
	}
	wantError(t, write, map[string]any{"path": "big.txt", "content": strings.Repeat("x", MaxWriteBytes+1)}, "Content is 20.0MB, more than write's limit of 20.0MB.")
	wantError(t, write, map[string]any{"path": "nested", "content": "x"}, "is a directory")
}

// TestWriteThroughASymlink: write replaces the file a symlink leads to, all
// at once, with its mode, and leaves the link and no temporary file.
func TestWriteThroughASymlink(t *testing.T) {
	dir := tempDir(t)
	writeFiles(t, dir, map[string]string{"real/target.sh": "old"})
	target := filepath.Join(dir, "real", "target.sh")
	if err := os.Chmod(target, 0o751); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.sh")
	if err := os.Symlink(filepath.Join("real", "target.sh"), link); err != nil {
		t.Fatal(err)
	}
	mustExecute(t, NewWriteToolDefinition(dir, WriteToolOptions{}), map[string]any{"path": "link.sh", "content": "new"})
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link: %v %v", info.Mode(), err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode() != before.Mode() || readString(t, target) != "new" {
		t.Errorf("the target: %v %v", info.Mode(), err)
	}
	// A link to a file that does not exist yet makes the file.
	if err := os.Symlink("later.txt", filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	mustExecute(t, NewWriteToolDefinition(dir, WriteToolOptions{}), map[string]any{"path": "dangling", "content": "made"})
	if readString(t, filepath.Join(dir, "later.txt")) != "made" {
		t.Error("the dangling link's file")
	}
	for _, d := range []string{dir, filepath.Join(dir, "real")} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".tmp") {
				t.Errorf("left %s", e.Name())
			}
		}
	}
}

func TestLs(t *testing.T) {
	dir := tempDir(t)
	writeFiles(t, dir, map[string]string{".hidden-file": "secret", ".hidden-dir/x": "", "B.txt": "", "a.txt": "", "c.txt": ""})
	if err := os.Symlink("missing", filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	ls := NewLsToolDefinition(dir, LsToolOptions{})
	if got := mustExecute(t, ls, map[string]any{}).Text(); got != ".hidden-dir/\n.hidden-file\na.txt\nB.txt\nc.txt" {
		t.Errorf("a listing: %q", got)
	}
	for _, limit := range []float64{0, -5, 0.5, 1.9} {
		res := mustExecute(t, ls, map[string]any{"limit": limit})
		if res.Text() != ".hidden-dir/\n\n[1 entries limit reached. Use limit=2 for more]" || *res.Details.(*LsToolDetails) != (LsToolDetails{EntryLimitReached: 1}) {
			t.Errorf("limit %v: %q", limit, res.Text())
		}
	}
	if res := mustExecute(t, ls, map[string]any{"limit": 6}); strings.Contains(res.Text(), "limit") || res.Details != nil {
		t.Errorf("under the limit: %q", res.Text())
	}
	if got := mustExecute(t, ls, map[string]any{"path": ".hidden-dir/../.hidden-dir"}).Text(); got != "x" {
		t.Errorf("a relative folder: %q", got)
	}
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := mustExecute(t, ls, map[string]any{"path": "empty"}).Text(); got != "(empty directory)" {
		t.Errorf("an empty folder: %q", got)
	}
	wantError(t, ls, map[string]any{"path": "missing"}, "Path not found: "+filepath.Join(dir, "missing"))
	wantError(t, ls, map[string]any{"path": "a.txt"}, "Not a directory: "+filepath.Join(dir, "a.txt"))
}

// TestToolsUseTheContextFolder: each tool resolves paths against the
// extension context's folder when it has one.
func TestToolsUseTheContextFolder(t *testing.T) {
	made, ctxDir := tempDir(t), tempDir(t)
	writeFiles(t, ctxDir, map[string]string{"ctx.txt": "hello from ctx\n"})
	ec := fakeCtx{cwd: ctxDir}
	for _, c := range []struct {
		d      string
		params map[string]any
		want   string
	}{
		{"read", map[string]any{"path": "ctx.txt"}, "hello from ctx"},
		{"grep", map[string]any{"pattern": "hello"}, "ctx.txt:1: hello from ctx"},
		{"find", map[string]any{"pattern": "*.txt"}, "ctx.txt"},
		{"ls", map[string]any{}, "ctx.txt"},
		{"write", map[string]any{"path": "new.txt", "content": "x"}, "Successfully wrote to new.txt"},
		{"edit", map[string]any{"path": "ctx.txt", "edits": edits("hello", "bye")}, "Successfully replaced 1 block(s) in ctx.txt."},
	} {
		d, _ := NewToolDefinition(c.d, made, ToolsOptions{})
		res, err := execute(d, c.params, ec)
		if err != nil || !strings.Contains(res.Text(), c.want) {
			t.Errorf("%s: %q %v", c.d, res.Text(), err)
		}
	}
	if _, err := os.Stat(filepath.Join(ctxDir, "new.txt")); err != nil {
		t.Error(err)
	}
}
