package frontmatter

import (
	"strings"
	"testing"
)

type doc struct {
	Name string `yaml:"name"`
}

func TestSplit(t *testing.T) {
	head, body, err := Split([]byte("---\nname: a\n---\nhello\n"))
	if err != nil {
		t.Fatal(err)
	}
	if string(head) != "name: a" || string(body) != "hello\n" {
		t.Errorf("head %q, body %q", head, body)
	}
}

func TestSplitCRLF(t *testing.T) {
	head, body, err := Split([]byte("---\r\nname: a\r\n---\r\nline one\r\nline two\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if string(head) != "name: a" || string(body) != "line one\nline two\n" {
		t.Errorf("head %q, body %q", head, body)
	}
}

func TestSplitNoFence(t *testing.T) {
	for _, in := range []string{"", "name: a\n---\nbody\n", "\n---\nname: a\n---\n", "--- \nname: a\n---\n"} {
		if _, _, err := Split([]byte(in)); err == nil || err.Error() != "no front matter" {
			t.Errorf("Split(%q) error = %v", in, err)
		}
	}
}

func TestSplitUnterminated(t *testing.T) {
	for _, in := range []string{"---\nname: a\n", "---\n", "---\nname: a\n---", "---\nname: a\n--- x\nbody\n"} {
		if _, _, err := Split([]byte(in)); err == nil || err.Error() != "the front matter does not end" {
			t.Errorf("Split(%q) error = %v", in, err)
		}
	}
}

func TestSplitEmptyBody(t *testing.T) {
	head, body, err := Split([]byte("---\nname: a\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	if string(head) != "name: a" || len(body) != 0 {
		t.Errorf("head %q, body %q", head, body)
	}
}

func TestSplitBodyKeepsLaterFences(t *testing.T) {
	_, body, err := Split([]byte("---\nname: a\n---\none\n---\ntwo\n"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "one\n---\ntwo\n" {
		t.Errorf("body %q", body)
	}
}

func TestDecodeStrictRefusesUnknownKey(t *testing.T) {
	var d doc
	err := Decode([]byte("name: a\nextra: 1"), &d, true)
	if err == nil || !strings.Contains(err.Error(), "extra") {
		t.Errorf("error = %v, want one naming extra", err)
	}
}

func TestDecodeLooseIgnoresUnknownKey(t *testing.T) {
	var d doc
	if err := Decode([]byte("name: a\nextra: 1"), &d, false); err != nil {
		t.Fatal(err)
	}
	if d.Name != "a" {
		t.Errorf("name %q", d.Name)
	}
}

func TestDecodeEmptyHead(t *testing.T) {
	var d doc
	for _, strict := range []bool{true, false} {
		err := Decode(nil, &d, strict)
		if err == nil || err.Error() != "the front matter is empty" {
			t.Errorf("strict %v: error = %v", strict, err)
		}
	}
}

func TestDecodeSyntaxError(t *testing.T) {
	var d doc
	if err := Decode([]byte("name: [a"), &d, false); err == nil {
		t.Error("no error for broken YAML")
	}
}

// Skills' metadata is a string-to-string map in the spec, but authors write
// numbers and booleans unquoted. yaml.v3 decodes a scalar into a string
// field as its text, so these decode without error.
func TestDecodeScalarsIntoStringMap(t *testing.T) {
	var v struct {
		Metadata map[string]string `yaml:"metadata"`
	}
	head := []byte("metadata:\n  version: 2\n  ratio: 1.5\n  on: true\n  name: x\n")
	if err := Decode(head, &v, false); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"version": "2", "ratio": "1.5", "on": "true", "name": "x"}
	for k, w := range want {
		if v.Metadata[k] != w {
			t.Errorf("metadata[%q] = %q, want %q", k, v.Metadata[k], w)
		}
	}
}

func TestDecodeNonScalarIntoStringMap(t *testing.T) {
	var v struct {
		Metadata map[string]string `yaml:"metadata"`
	}
	if err := Decode([]byte("metadata:\n  tags: [a, b]\n"), &v, false); err == nil {
		t.Error("a list decoded into map[string]string without error")
	}
}
