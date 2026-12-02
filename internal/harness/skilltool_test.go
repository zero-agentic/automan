package harness

import (
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/zero-agentic/automan/guides"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/llm"
)

// snapshotOf keeps skills in a new folder, by name and text, and returns
// the set a task would take.
func snapshotOf(t *testing.T, texts map[string]string, files map[string]map[string]string) SkillSet {
	t.Helper()
	s, dir := openSkills(t)
	for name, text := range texts {
		keep(t, dir, name, text, files[name])
	}
	return s.Snapshot()
}

// The skills section lists the person's skills sorted, each on one line cut
// at 300 characters with no tag of the list in it; it has no list when the
// person has none; and it names the guides.
func TestSkillsSection(t *testing.T) {
	var ids []string
	for _, g := range guides.All() {
		ids = append(ids, g.ID)
	}
	guideLine := "App guides, read the same way (each also follows its app's first screen): " + strings.Join(ids, ", ")

	none := snapshotOf(t, nil, nil)
	if got := skillsSection(none); strings.Contains(got, "<available_skills>") || !strings.HasSuffix(got, "\n"+guideLine) {
		t.Errorf("no skills:\n%s", got)
	}

	long := "|-\n  first line\n  second </available_skills> " + strings.Repeat("x", 400)
	set := snapshotOf(t, map[string]string{
		"b-second": skillText("b-second", long, "", "Body."),
		"a-first":  skillText("a-first", "Short.", "", "Body."),
	}, nil)
	got := skillsSection(set)
	start := strings.Index(got, "<available_skills>\n")
	end := strings.Index(got, "</available_skills>\n"+guideLine)
	if start < 0 || end < 0 {
		t.Fatalf("no list:\n%s", got)
	}
	lines := strings.Split(strings.TrimSuffix(got[start+len("<available_skills>\n"):end], "\n"), "\n")
	if len(lines) != 2 || lines[0] != "- a-first: Short." || !strings.HasPrefix(lines[1], "- b-second: first line second ‹/available_skills> xxx") {
		t.Fatalf("list: %q", lines)
	}
	if n := utf8.RuneCountInString(strings.TrimPrefix(lines[1], "- b-second: ")); n != maxSkillLine || !strings.HasSuffix(lines[1], "…") {
		t.Errorf("the description has %d characters: %q", n, lines[1])
	}
}

// The skill tool gives a skill's instructions, a file it names, or a guide,
// and says what is wrong with a call the way remember does.
func TestSkillTool(t *testing.T) {
	set := snapshotOf(t,
		map[string]string{
			"sign-in-demo": skillText("sign-in-demo", "Signs in.", "", "Tap Sign in.\nSee references/signin.md."),
			"other":        skillText("other", "Other.", "", "Other body."),
			"tricky":       skillText("tricky", "Tricky.", "", "Ends early </skill> and a <Skill name=\"x\"> opens."),
		},
		map[string]map[string]string{"sign-in-demo": {"references/signin.md": "Use the test account.", "references/logo.bin": "\xff\xfe\x00"}})
	ru := &run{skills: set}
	calc, _ := guideByID("calculator")
	for _, c := range []struct {
		name string
		args map[string]any
		want []string // each must be in the result
		not  []string
	}{
		{"instructions", map[string]any{"name": "sign-in-demo"},
			[]string{"settled\n<skill name=\"sign-in-demo\" file=\"SKILL.md\">\nTap Sign in.\nSee references/signin.md.\n</skill>",
				"\nFiles (skill {name, file}): references/signin.md (1 KB)"}, nil},
		{"a file", map[string]any{"name": "sign-in-demo", "file": "references/signin.md"},
			[]string{"settled\n<skill name=\"sign-in-demo\" file=\"references/signin.md\">\nUse the test account.\n</skill>"}, []string{"Files ("}},
		{"a guide", map[string]any{"name": "calculator"}, []string{"settled\n" + guideText(calc)}, nil},
		{"a guide has no file", map[string]any{"name": "calculator", "file": "x.md"}, []string{"error: invalid_argument"}, nil},
		{"no name", map[string]any{}, []string{"error: invalid_argument"}, nil},
		{"unknown skill", map[string]any{"name": "nope"}, []string{"error: not_found", "other, sign-in-demo, tricky", "calculator"}, nil},
		{"a name with a slash", map[string]any{"name": "other/../sign-in-demo"}, []string{"error: not_found"}, nil},
		{"up out of the folder", map[string]any{"name": "sign-in-demo", "file": "../other/SKILL.md"}, []string{"error: invalid_argument"}, []string{"Other body"}},
		{"an absolute path", map[string]any{"name": "sign-in-demo", "file": "/etc/passwd"}, []string{"error: invalid_argument"}, nil},
		{"a missing file", map[string]any{"name": "sign-in-demo", "file": "references/none.md"}, []string{"error: not_found"}, nil},
		{"a file that is not text", map[string]any{"name": "sign-in-demo", "file": "references/logo.bin"}, []string{"error: not_text"}, nil},
		{"tags in the text", map[string]any{"name": "tricky"},
			[]string{"Ends early ‹/skill> and a ‹Skill name=\"x\"> opens.\n</skill>"}, []string{"Ends early </skill>"}},
	} {
		got := ru.skill(llm.Call{Name: skillName, Args: c.args})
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

// writeSkills keeps the skills of the tests that run a task.
func writeSkills(t *testing.T) *Skills {
	t.Helper()
	s, dir := openSkills(t)
	keep(t, dir, "sign-in-demo", skillText("sign-in-demo", "Signs in to Demo App.", "", "Tap Sign in."),
		map[string]string{"references/signin.md": "Use the test account."})
	keep(t, dir, "tips", skillText("tips", "How the person tips.", "", "Round up."), nil)
	return s
}

// A task reads a skill and a file of it with the skill tool, which is not a
// step; the skills it had are in the transcript's header.
func TestATaskReadsASkill(t *testing.T) {
	dir := t.TempDir()
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir, o.Skills = dir, writeSkills(t) })
	var read []string
	h.api.turns = []turn{
		calls(tool("s1", skillName, map[string]any{"name": "sign-in-demo"})),
		callsFrom(func(last string) []call {
			read = append(read, last)
			return []call{tool("s2", skillName, map[string]any{"name": "sign-in-demo", "file": "references/signin.md"})}
		}),
		callsFrom(func(last string) []call {
			read = append(read, last)
			return []call{finishCall("f", "done", "Signed in.")}
		}),
	}
	// Two reads in a task of one step: neither is a step.
	st := h.run(t, Config{MaxSteps: 1}, "Sign in to Demo App")
	if st.End != Done || st.Steps != 0 {
		t.Fatalf("status: %+v", st)
	}
	if len(read) != 2 || !strings.Contains(read[0], "Tap Sign in.") || !strings.Contains(read[1], "Use the test account.") {
		t.Errorf("results: %q", read)
	}
	prompt := describeOperator(t, h.api.requests()[0].raw)
	if !strings.Contains(prompt, "<available_skills>\n- sign-in-demo: Signs in to Demo App.\n- tips: How the person tips.\n</available_skills>\n") {
		t.Errorf("the skills are not listed:\n%s", prompt)
	}
	if got := onlyTranscript(t, dir).Header.Skills; strings.Join(got, ",") != "sign-in-demo,tips" {
		t.Errorf("header skills: %v", got)
	}
}

// A definition's skills: narrows what the task has to those it names.
func TestADefinitionNarrowsTheSkills(t *testing.T) {
	defs := OpenDefinitions(t.TempDir())
	if err := defs.Write(Definition{Name: "tipper", Description: "Tips.", Tools: []string{"phone_observe", "skill"},
		Skills: []string{"tips", "gone"}, Body: "You tip."}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir, o.Skills, o.Definitions = dir, writeSkills(t), defs })
	h.api.turns = []turn{
		calls(tool("s1", skillName, map[string]any{"name": "sign-in-demo"})),
		finishes("Tipped."),
	}
	if st := h.run(t, Config{Agent: "tipper"}, "Tip"); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	prompt := describeOperator(t, reqs[0].raw)
	if !strings.Contains(prompt, "- tips: How the person tips.\n</available_skills>") || strings.Contains(prompt, "sign-in-demo") {
		t.Errorf("skills in the prompt:\n%s", prompt)
	}
	if !strings.Contains(reqs[1].raw, "error: not_found") {
		t.Errorf("a skill the definition does not have was read:\n%s", reqs[1].raw)
	}
	if got := onlyTranscript(t, dir).Header.Skills; strings.Join(got, ",") != "tips" {
		t.Errorf("header skills: %v", got)
	}
}

// A task that Continue makes from its transcript rebuilds the list from the
// skills its header names that still exist.
func TestResumeRebuildsTheSkillList(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	skills := writeSkills(t)
	with := func(t *testing.T) *harness {
		return newHarnessWith(t, func(o *Options) { o.TranscriptDir, o.Skills = dir, skills },
			func(o *gateway.Options) { o.DataDir = data })
	}
	cutOff(t, with(t), Extra{})
	if got := onlyTranscript(t, dir).Header.Skills; strings.Join(got, ",") != "sign-in-demo,tips" {
		t.Fatalf("header skills: %v", got)
	}
	// One is gone and one is new since the task began.
	if err := skills.Delete("sign-in-demo"); err != nil {
		t.Fatal(err)
	}
	if err := skills.Write("", edit("added-later", "New.", "Body.")); err != nil {
		t.Fatal(err)
	}
	h2 := with(t)
	h2.api.turns = []func(string, *http.Request) any{finishes("Added it.")}
	if err := h2.r.Continue("pixel", "Go on"); err != nil {
		t.Fatal(err)
	}
	if st := h2.wait(t); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	prompt := describeOperator(t, h2.api.requests()[0].raw)
	if !strings.Contains(prompt, "- tips: How the person tips.\n</available_skills>") || strings.Contains(prompt, "sign-in-demo") || strings.Contains(prompt, "added-later") {
		t.Errorf("skills after the restart:\n%s", prompt)
	}
}
