package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestExpandPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"~":                    home,
		"~/Documents/file.txt": filepath.Join(home, "Documents", "file.txt"),
		"@~/a.txt":             filepath.Join(home, "a.txt"),
		"~draft.md":            "~draft.md",
		"@~draft.md":           "~draft.md",
		"file\u00A0name.txt":   "file name.txt",
		"a\u3000b\u202Fc":      "a b c",
	}
	invalid := []string{"file:///tmp/a%2Fb"}
	if runtime.GOOS == "windows" {
		cases["file:///C:/tmp/a%20b.txt"] = `C:\tmp\a b.txt`
		cases["file://localhost/C:/tmp/x"] = `C:\tmp\x`
		cases["file://host/share/x"] = `\\host\share\x`
		invalid = append(invalid, "file:///tmp/x")
	} else {
		cases["file:///tmp/a%20b.txt"] = "/tmp/a b.txt"
		cases["file://localhost/tmp/x"] = "/tmp/x"
		invalid = append(invalid, "file://host/tmp/x")
	}
	for in, want := range cases {
		got, err := ExpandPath(in)
		if err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range invalid {
		if got, err := ExpandPath(in); err == nil {
			t.Errorf("%q: %q, want an error", in, got)
		}
	}
}

func TestResolveToCwd(t *testing.T) {
	cwd := filepath.Join(os.TempDir(), "some", "cwd")
	abs := filepath.Join(os.TempDir(), "absolute", "file.txt")
	for in, want := range map[string]string{
		abs:                 abs,
		"relative/file.txt": filepath.Join(cwd, "relative", "file.txt"),
		"../up.txt":         filepath.Join(os.TempDir(), "some", "up.txt"),
		"~draft.md":         filepath.Join(cwd, "~draft.md"),
		"@~draft.md":        filepath.Join(cwd, "~draft.md"),
		"@rel.txt":          filepath.Join(cwd, "rel.txt"),
	} {
		if got, err := ResolveToCwd(in, cwd); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
}

func TestResolveReadPath(t *testing.T) {
	dir := tempDir(t)
	for _, c := range []struct{ name, onDisk, given string }{
		{"an existing file", "test-file.txt", "test-file.txt"},
		{"a curly apostrophe", "Capture d\u2019cran.txt", "Capture d'cran.txt"},
		{"a curly apostrophe and an accent", "Capture d\u2019\u00e9cran.txt", "Capture d'\u00e9cran.txt"},
		{"AM after a narrow no-break space", "Screenshot 2024-01-01 at 10.00.00\u202FAM.png", "Screenshot 2024-01-01 at 10.00.00 AM.png"},
		{"lowercase am", "Screenshot 2024-01-01 at 10.00.00\u202Fam.png", "Screenshot 2024-01-01 at 10.00.00 am.png"},
	} {
		writeFiles(t, dir, map[string]string{c.onDisk: "content"})
		if got, err := ResolveReadPath(c.given, dir); err != nil || got != filepath.Join(dir, c.onDisk) {
			t.Errorf("%s: %q %v", c.name, got, err)
		}
	}
	// A decomposed name: APFS finds it by either form, and the variant
	// does where names are bytes.
	writeFiles(t, dir, map[string]string{"filee\u0301.txt": "content"})
	if got, err := ResolveReadPath("file\u00e9.txt", dir); err != nil || !pathExists(got) {
		t.Errorf("decomposed accents: %q %v", got, err)
	}
	missing := filepath.Join(dir, "missing.txt")
	if got, err := ResolveReadPath("missing.txt", dir); err != nil || got != missing {
		t.Errorf("missing file: %q %v", got, err)
	}
}
