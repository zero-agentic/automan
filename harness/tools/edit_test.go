package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// edits are the edits argument of pairs of old and new text.
func edits(pairs ...string) []any {
	var es []any
	for i := 0; i < len(pairs); i += 2 {
		es = append(es, map[string]any{"oldText": pairs[i], "newText": pairs[i+1]})
	}
	return es
}

// editFile writes content to a file, edits it and returns what the edit
// gave.
func editFile(t *testing.T, content string, es []any) (string, *EditDiff, error) {
	t.Helper()
	dir := tempDir(t)
	path := filepath.Join(dir, "f.txt")
	writeFiles(t, dir, map[string]string{"f.txt": content})
	res, err := execute(NewEditToolDefinition(dir, EditToolOptions{}), map[string]any{"path": path, "edits": es}, nil)
	d, _ := res.Details.(*EditDiff)
	return readString(t, path), d, err
}

func TestEdit(t *testing.T) {
	dir := tempDir(t)
	edit := NewEditToolDefinition(dir, EditToolOptions{})
	path := filepath.Join(dir, "edit-test.txt")
	writeFiles(t, dir, map[string]string{"edit-test.txt": "Hello, world!"})
	res := mustExecute(t, edit, map[string]any{"path": path, "edits": edits("world", "testing")})
	d := res.Details.(*EditDiff)
	if res.Text() != "Successfully replaced 1 block(s) in "+path+"." || !strings.Contains(d.Diff, "testing") ||
		!strings.Contains(d.Patch, "-Hello, world!") || !strings.Contains(d.Patch, "+Hello, testing!") ||
		applyPatch(t, "Hello, world!", d.Patch) != "Hello, testing!" {
		t.Errorf("an edit: %q %+v", res.Text(), d)
	}

	for _, c := range []struct {
		name, content string
		edits         []any
		err           string
	}{
		{"text not found", "Hello, world!", edits("nonexistent", "testing"), "Could not find the exact text in "},
		{"text found three times", "foo foo foo", edits("foo", "bar"), "Found 3 occurrences of the text in "},
		{"no edits", "hello\nworld\n", []any{}, "Edit tool input is invalid. edits must contain at least one replacement."},
		{"overlapping edits", "one\ntwo\nthree\n", edits("one\ntwo\n", "ONE\nTWO\n", "two\nthree\n", "TWO\nTHREE\n"), "edits[0] and edits[1] overlap in "},
		{"one edit not found", "alpha\nbeta\ngamma\n", edits("alpha\n", "ALPHA\n", "missing\n", "MISSING\n"), "Could not find edits[1] in "},
		{"empty old text", "a", edits("", "b"), "oldText must not be empty in "},
		{"no change", "a", edits("a", "a"), "No changes made to "},
		{"fuzzy text not found", "completely different content\n", edits("this does not exist", "replacement"), "Could not find the exact text"},
		{"a duplicate after fuzzy matching", "hello world   \nhello world\n", edits("hello world", "replaced"), "Found 2 occurrences"},
		{"a duplicate across CRLF and LF", "hello\r\nworld\r\n---\r\nhello\nworld\n", edits("hello\nworld\n", "replaced\n"), "Found 2 occurrences"},
	} {
		got, _, err := editFile(t, c.content, c.edits)
		if err == nil || !strings.Contains(err.Error(), c.err) || got != c.content {
			t.Errorf("%s: %v, file %q", c.name, err, got)
		}
	}

	missing := filepath.Join(dir, "missing.txt")
	wantError(t, edit, map[string]any{"path": missing, "edits": edits("hello", "world")}, "Could not edit file: "+missing+". Error code: ENOENT.")
	if _, err := ComputeEditsDiff(missing, []Edit{{"hello", "world"}}, dir); err == nil || err.Error() != "Could not edit file: "+missing+". Error code: ENOENT." {
		t.Errorf("a diff of a missing file: %v", err)
	}
	if os.Geteuid() != 0 {
		readonly := filepath.Join(dir, "readonly.txt")
		writeFiles(t, dir, map[string]string{"readonly.txt": "hello\n", "unreadable.txt": "hello\n"})
		if err := os.Chmod(readonly, 0o444); err != nil {
			t.Fatal(err)
		}
		wantError(t, edit, map[string]any{"path": readonly, "edits": edits("hello", "world")}, "Could not edit file: "+readonly+". Error code: EACCES.")
		// Windows has no unreadable files.
		if runtime.GOOS != "windows" {
			unreadable := filepath.Join(dir, "unreadable.txt")
			if err := os.Chmod(unreadable, 0o222); err != nil {
				t.Fatal(err)
			}
			if _, err := ComputeEditsDiff(unreadable, []Edit{{"hello", "world"}}, dir); err == nil || err.Error() != "Could not edit file: "+unreadable+". Error code: EACCES." {
				t.Errorf("a diff of an unreadable file: %v", err)
			}
		}
	}
	broken := NewEditToolDefinition(dir, EditToolOptions{Operations: failingAccess{}})
	wantError(t, broken, map[string]any{"path": "broken.txt", "edits": edits("hello", "world")}, "Could not edit file: broken.txt. Error: disk offline.")
}

// failingAccess cannot tell whether a file may be changed.
type failingAccess struct{ localEditOperations }

func (failingAccess) Access(string) error { return errors.New("disk offline") }

func TestEditResults(t *testing.T) {
	lines := make([]string, 600)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %03d", i+1)
	}
	for _, c := range []struct {
		name, content string
		edits         []any
		want          string
	}{
		{"disjoint regions", "alpha\nbeta\ngamma\ndelta\n", edits("alpha\n", "ALPHA\n", "gamma\n", "GAMMA\n"), "ALPHA\nbeta\nGAMMA\ndelta\n"},
		{"matched against the original", "foo\nbar\nbaz\n", edits("foo\n", "foo bar\n", "bar\n", "BAR\n"), "foo bar\nBAR\nbaz\n"},
		// Fuzzy matching.
		{"trailing white space", "line one   \nline two  \nline three\n", edits("line one\nline two\n", "replaced\n"), "replaced\nline three\n"},
		{"fullwidth punctuation", "你好\uFF0C世界\n你好\uFF08世界\uFF09\n", edits("你好,世界\n你好(世界)\n", "你好\uFF0Cpi\n你好(pi)\n"), "你好\uFF0Cpi\n你好(pi)\n"},
		{"compatibility forms", "\uFF21\uFF22\uFF23\uFF11\uFF12\uFF13\ncafe\u0301\n", edits("ABC123\ncaf\u00e9\n", "XYZ789\ncoffee\n"), "XYZ789\ncoffee\n"},
		{"smart single quotes", "console.log(\u2018hello\u2019);\n", edits("console.log('hello');", "console.log('world');"), "console.log('world');\n"},
		{"smart double quotes", "const msg = \u201CHello World\u201D;\n", edits(`const msg = "Hello World";`, `const msg = "Goodbye";`), "const msg = \"Goodbye\";\n"},
		{"dashes", "range: 1\u20135\nbreak\u2014here\n", edits("range: 1-5\nbreak-here", "range: 10-50\nbreak--here"), "range: 10-50\nbreak--here\n"},
		{"a no-break space", "hello\u00A0world\n", edits("hello world", "hello universe"), "hello universe\n"},
		{"exact before fuzzy", "const x = 'exact';\nconst y = 'other';\n", edits("const x = 'exact';", "const x = 'changed';"), "const x = 'changed';\nconst y = 'other';\n"},
		{"fuzzy in several edits", "console.log(\u2018hello\u2019);\nhello\u00A0world\n", edits("console.log('hello');\n", "console.log('world');\n", "hello world\n", "hello universe\n"), "console.log('world');\nhello universe\n"},
		{"fuzzy next to an equal line", "replace me   \nafter   \n", edits("replace me\n", "after\n"), "after\nafter   \n"},
		{"fuzzy keeps untouched lines", "keep before  \nfirst target  \nfirst after\nkeep middle   \nsecond target  \nsecond after\nkeep after  \n",
			edits("first target\nfirst after", "FIRST\nFIRST2", "second target\nsecond after", "SECOND\nSECOND2"),
			"keep before  \nFIRST\nFIRST2\nkeep middle   \nSECOND\nSECOND2\nkeep after  \n"},
		// Line endings and the BOM.
		{"LF text in a CRLF file", "line one\r\nline two\r\nline three\r\n", edits("line two\n", "replaced line\n"), "line one\r\nreplaced line\r\nline three\r\n"},
		{"CRLF kept", "first\r\nsecond\r\nthird\r\n", edits("second\n", "REPLACED\n"), "first\r\nREPLACED\r\nthird\r\n"},
		{"LF kept", "first\nsecond\nthird\n", edits("second\n", "REPLACED\n"), "first\nREPLACED\nthird\n"},
		{"the BOM kept", "\uFEFFfirst\r\nsecond\r\nthird\r\n", edits("second\n", "REPLACED\n"), "\uFEFFfirst\r\nREPLACED\r\nthird\r\n"},
		{"CRLF and the BOM in several edits", "\uFEFFfirst\r\nsecond\r\nthird\r\nfourth\r\n", edits("second\n", "SECOND\n", "fourth\n", "FOURTH\n"), "\uFEFFfirst\r\nSECOND\r\nthird\r\nFOURTH\r\n"},
		{"inserted lines in a CRLF file", "first\r\nsecond\r\nthird", edits("second\nthird", "2a\r\n2b\nthird!"), "first\r\n2a\r\n2b\r\nthird!"},
		{"inserted lines in an LF file", "first\nsecond\nthird", edits("second\nthird", "2a\r\n2b\nthird!"), "first\n2a\n2b\nthird!"},
		{"CRLF lines after an LF first line", "a\nb\r\nX = 1\r\n", edits("X = 1", "X = 2"), "a\nb\r\nX = 2\r\n"},
		{"LF lines after a CRLF first line", "a\r\nb\nc", edits("c", "C"), "a\r\nb\nC"},
		{"a lone CR in an untouched line", "a\rb\nX = 1\n", edits("X = 1", "X = 2"), "a\rb\nX = 2\n"},
		{"each edit's own line ending", "lf1\nlf2\ncr1\r\ncr2\r\n", edits("lf1\n", "A\nB\n", "cr1\n", "C\nD\n"), "A\nB\nlf2\nC\r\nD\r\ncr2\r\n"},
		{"line endings kept when fuzzy matching widens", "a\r\nfoo   \r\nb\n", edits("foo\n", "FOO\n"), "a\r\nFOO\r\nb\n"},
		{"a kept lone CR before inserted LF", "a\rb\nc", edits("b", "\nB"), "a\r\n\nB\nc"},
		{"a kept lone CR before a kept LF", "a\rb\nc", edits("b", ""), "a\r\n\nc"},
		{"large gaps", strings.Join(lines, "\n") + "\n", edits("line 100\n", "LINE 100\n", "line 300\n", "LINE 300\n", "line 500\n", "LINE 500\n"), ""},
	} {
		got, d, err := editFile(t, c.content, c.edits)
		switch {
		case err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && got != c.want:
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		case strings.Contains(c.content, "\r"):
			// The patch is of the text normalized to LF.
			if p := applyPatch(t, NormalizeToLF(strings.TrimPrefix(c.content, "\uFEFF")), d.Patch); p != NormalizeToLF(strings.TrimPrefix(got, "\uFEFF")) {
				t.Errorf("%s: the patch gives %q", c.name, p)
			}
		case applyPatch(t, c.content, d.Patch) != got:
			t.Errorf("%s: the patch does not apply", c.name)
		}
		if c.name == "large gaps" && (!strings.Contains(d.Diff, "LINE 500") || !strings.Contains(d.Diff, "...") ||
			strings.Contains(d.Diff, "line 250") || len(strings.Split(d.Diff, "\n")) >= 50) {
			t.Errorf("large gaps: %s", d.Diff)
		}
	}
}

func TestPrepareEditArguments(t *testing.T) {
	d := NewEditToolDefinition("/", EditToolOptions{})
	if props := d.Parameters["properties"].(map[string]any); props["oldText"] != nil || props["newText"] != nil {
		t.Error("the old fields are in the schema")
	}
	for _, c := range []struct{ in, want map[string]any }{
		{map[string]any{"path": "file.txt", "oldText": "before", "newText": "after"}, map[string]any{"path": "file.txt", "edits": edits("before", "after")}},
		{map[string]any{"path": "file.txt", "edits": edits("a", "b"), "oldText": "c", "newText": "d"}, map[string]any{"path": "file.txt", "edits": edits("a", "b", "c", "d")}},
		{map[string]any{"path": "file.txt", "edits": edits("a", "b")}, map[string]any{"path": "file.txt", "edits": edits("a", "b")}},
		{map[string]any{"path": "file.txt", "edits": `[{"oldText":"a","newText":"b"}]`}, map[string]any{"path": "file.txt", "edits": edits("a", "b")}},
		{map[string]any{"path": "file.txt", "edits": `{"oldText":"a","newText":"b"}`}, map[string]any{"path": "file.txt", "edits": edits("a", "b")}},
		{map[string]any{"path": "file.txt", "edits": map[string]any{"oldText": "a", "newText": "b"}}, map[string]any{"path": "file.txt", "edits": edits("a", "b")}},
		{map[string]any{"path": "file.txt", "edits": "not json"}, map[string]any{"path": "file.txt", "edits": "not json"}},
		{nil, nil},
	} {
		if got := d.PrepareArguments(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
	}
	dir := tempDir(t)
	writeFiles(t, dir, map[string]string{"legacy.txt": "before\n"})
	res := mustExecute(t, NewEditToolDefinition(dir, EditToolOptions{}), map[string]any{"path": "legacy.txt", "oldText": "before", "newText": "after"})
	if res.Text() != "Successfully replaced 1 block(s) in legacy.txt." || readString(t, filepath.Join(dir, "legacy.txt")) != "after\n" {
		t.Errorf("old fields: %q", res.Text())
	}
}
