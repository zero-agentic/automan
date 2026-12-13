package ext

import (
	"strings"
	"testing"
)

func TestArgInt(t *testing.T) {
	args := map[string]any{"f": float64(3), "i": 4, "s": "5"}
	for key, want := range map[string]int{"f": 3, "i": 4, "s": 7, "none": 7} {
		if got := argInt(args, key, 7); got != want {
			t.Errorf("argInt(%q) = %d, want %d", key, got, want)
		}
	}
}

func TestArgString(t *testing.T) {
	if got := argString(map[string]any{"a": "  x \n", "b": 1}, "a"); got != "x" {
		t.Errorf("argString = %q", got)
	}
	if got := argString(map[string]any{"b": 1}, "b"); got != "" {
		t.Errorf("argString of a number = %q", got)
	}
}

func TestOneLine(t *testing.T) {
	if got := oneLine(" a\n\tb  c "); got != "a b c" {
		t.Errorf("oneLine = %q", got)
	}
	long := oneLine(strings.Repeat("é", 200))
	if r := []rune(long); len(r) != 120 || r[119] != '…' {
		t.Errorf("oneLine of 200 runes is %d runes ending %q", len(r), r[len(r)-1])
	}
}

func TestCut(t *testing.T) {
	if got := cut("abcdef", 4); got != "abc…" {
		t.Errorf("cut = %q", got)
	}
	if got := cut("abc", 4); got != "abc" {
		t.Errorf("cut of a short string = %q", got)
	}
}
