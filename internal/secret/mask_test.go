package secret

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestMask(t *testing.T) {
	if got := Mask("API Token"); got != "🔒API Token" || got != NewValue("API Token", "x").Mask() {
		t.Errorf("Mask = %q", got)
	}
}

func TestMaskerReplacesEveryFormOfText(t *testing.T) {
	const raw = `p"w<&>\ é+x/y`
	asJSON, _ := json.Marshal(raw)
	twice, _ := json.Marshal(string(asJSON[1 : len(asJSON)-1]))
	m := NewMasker([]Value{NewValue("Password", raw)})
	for name, form := range map[string]string{
		"raw": raw, "json": string(asJSON[1 : len(asJSON)-1]), "json twice": string(twice[1 : len(twice)-1]),
		"json without html escaping": `p\"w<&>\\ é+x/y`, "query": url.QueryEscape(raw), "path": url.PathEscape(raw),
	} {
		got := m.Replace("before " + form + " after")
		if got != "before 🔒Password after" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The longest value goes first, so a value inside another leaves none of the
// longer one, and each value has its own mask.
func TestMaskerLongestFirst(t *testing.T) {
	m := NewMasker([]Value{NewValue("Short", "abc"), {}, NewValue("Long", "abcdef"), NewValue("Empty", "")})
	if got := m.Replace("abcdef abc"); got != "🔒Long 🔒Short" {
		t.Errorf("got %q", got)
	}
	if got := NewMasker(nil).Replace("abc"); got != "abc" {
		t.Errorf("no values: %q", got)
	}
}

func TestMaskerBatch(t *testing.T) {
	m := NewMasker([]Value{NewValue("Token", "tok_1234")})
	var got []string
	m.Batch(func(replace func(string) string) {
		for _, s := range []string{"a tok_1234", "none", ""} {
			got = append(got, replace(s))
		}
	})
	if strings.Join(got, "|") != "a 🔒Token|none|" {
		t.Errorf("got %q", got)
	}
}

// The masker holds Values, so Wipe reaches what it would replace.
func TestMaskerKeepsNoText(t *testing.T) {
	v := NewValue("Token", "tok_1234")
	m := NewMasker([]Value{v})
	v.Wipe()
	if got := m.Replace("tok_1234"); got != "tok_1234" {
		t.Errorf("after Wipe: %q", got)
	}
}
