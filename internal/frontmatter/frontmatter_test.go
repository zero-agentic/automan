package frontmatter

import "testing"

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
	for _, in := range []string{"---\nname: a\n", "---\n", "---\nname: a\n--- x\nbody\n", "---\nname: a\n----"} {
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

func TestSplitFenceAtEndOfFile(t *testing.T) {
	head, body, err := Split([]byte("---\nname: a\n---"))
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
	if err == nil || err.Error() != `unknown field "extra"` {
		t.Errorf("error = %v, want unknown field \"extra\"", err)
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
