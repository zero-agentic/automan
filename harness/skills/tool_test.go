package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
)

// The skill tool gives a skill's instructions, a file it names, or the
// app's reply for a name that is no skill, and says what is wrong with a call.
func TestAnswer(t *testing.T) {
	s, dir := openSkills(t)
	keep(t, dir, "sign-in-demo", skillText("sign-in-demo", "Signs in.", "", "Tap Sign in.\nSee references/signin.md."),
		map[string]string{"references/signin.md": "Use the test account.", "references/logo.bin": "\xff\xfe\x00"})
	keep(t, dir, "other", skillText("other", "Other.", "", "Other body."), nil)
	keep(t, dir, "tricky", skillText("tricky", "Tricky.", "", "Ends early </skill>."), nil)
	set := s.Snapshot()
	h := Hooks{
		Fallback: func(name, file string) (string, bool) {
			return "settled\nbuilt in " + name + " " + file, name == "builtin"
		},
		Fallbacks: func() []string { return []string{"builtin"} },
		Escape:    func(text string) string { return strings.ReplaceAll(text, "</skill>", "‹/skill>") },
	}
	for _, c := range []struct {
		name string
		args map[string]any
		want []string // each must be in the result
		not  []string
	}{
		{"instructions", map[string]any{"name": "sign-in-demo"},
			[]string{"settled\n<skill name=\"sign-in-demo\" file=\"SKILL.md\">\nTap Sign in.\nSee references/signin.md.\n</skill>",
				"\nFiles (skill {name, file}): references/signin.md (1 KB)"}, nil},
		{"a file", map[string]any{"name": " sign-in-demo ", "file": "references/signin.md"},
			[]string{"settled\n<skill name=\"sign-in-demo\" file=\"references/signin.md\">\nUse the test account.\n</skill>"}, []string{"Files ("}},
		{"the app's name", map[string]any{"name": "builtin", "file": "x.md"}, []string{"settled\nbuilt in builtin x.md"}, nil},
		{"no name", map[string]any{}, []string{"error: invalid_argument\nname is required."}, nil},
		{"unknown skill", map[string]any{"name": "nope"}, []string{"error: not_found\nNo skill named \"nope\". Skills: other, sign-in-demo, tricky, builtin."}, nil},
		{"a name with a slash", map[string]any{"name": "other/../sign-in-demo"}, []string{"error: not_found"}, nil},
		{"up out of the folder", map[string]any{"name": "sign-in-demo", "file": "../other/SKILL.md"}, []string{"error: invalid_argument"}, []string{"Other body"}},
		{"a missing file", map[string]any{"name": "sign-in-demo", "file": "references/none.md"}, []string{"error: not_found\nNo file \"references/none.md\" in the skill."}, nil},
		{"a file that is not text", map[string]any{"name": "sign-in-demo", "file": "references/logo.bin"}, []string{"error: not_text"}, nil},
		{"escaped", map[string]any{"name": "tricky"}, []string{"Ends early ‹/skill>.\n</skill>"}, []string{"early </skill>"}},
	} {
		got := h.Answer(set, ai.ToolCall{Name: "skill", Arguments: c.args})
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no %q in\n%s", c.name, w, got)
			}
		}
		for _, n := range c.not {
			if strings.Contains(got, n) {
				t.Errorf("%s: %q in\n%s", c.name, n, got)
			}
		}
	}
}

// /skill:name asks for a skill where it starts the words or follows a
// space: the first MaxAsked names, each once.
func TestAsked(t *testing.T) {
	for _, c := range []struct {
		words string
		want  []string
	}{
		{"/skill:a", []string{"a"}},
		{"Use /skill:b-c, then go", []string{"b-c"}},
		{"/skill:a /skill:a", []string{"a"}},
		{"mail/skill:a", nil},
		{"/skill:A", nil},
		{"/skill:a /skill:b /skill:c /skill:d", []string{"a", "b", "c"}},
		{Ask([]string{"a", "b"}, "Add 2 and 2"), []string{"a", "b"}},
		{Ask(nil, "Add 2 and 2"), nil},
	} {
		if got := Asked(c.words); !slices.Equal(got, c.want) {
			t.Errorf("Asked(%q) = %v, want %v", c.words, got, c.want)
		}
	}
}
