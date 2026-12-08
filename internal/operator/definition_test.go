package operator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/harness/skills"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
)

// operator is the built-in operator.
func operator(t *testing.T) Definition {
	t.Helper()
	d, ok := OpenDefinitions("").Get(operatorName)
	if !ok {
		t.Fatal("no built-in operator")
	}
	return d
}

// defText is a definition's file with the header head and the body.
func defText(head, body string) string { return "---\n" + head + "---\n" + body + "\n" }

// opExts are the extensions of an operator's definition.
var opExts = ExtensionNames(KindOperator)

func writeFile(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A file that asks for what Automan never grants, or is not a definition, is
// refused with a reason a person can act on.
func TestParseDefinitionRefuses(t *testing.T) {
	const ok = "name: mine\ndescription: Does it my way.\nextensions: [phone, finish]\n"
	for _, c := range []struct{ name, file, head, body, want string }{
		{"phone_connect by name", "mine.md", ok + "tools: [phone_tap, phone_connect]\n", "", "never gives phone_connect"},
		{"phone_release by name", "mine.md", ok + "tools: [phone_release]\n", "", "never gives phone_release"},
		{"a task tool by name", "mine.md", ok + "tools: [phone_task_run]\n", "", "never gives phone_task_run"},
		{"a tool that exists nowhere", "mine.md", ok + "tools: [phone_tapp]\n", "", `no tool named "phone_tapp"`},
		{"a removal that names nothing", "mine.md", ok + "tools: [phone_*, -phone_tapp]\n", "", `no tool named "phone_tapp"`},
		{"a broken pattern", "mine.md", ok + "tools: ['phone_[']\n", "", "not a pattern"},
		{"a field Automan does not know", "mine.md", ok + "rules: off\n", "", `unknown field "rules"`},
		{"a name with capitals", "Mine.md", "name: Mine\ndescription: d\n", "", `name "Mine"`},
		{"a doubled hyphen", "my--agent.md", "name: my--agent\ndescription: d\n", "", "none doubled"},
		{"a name that is not the file's", "other.md", ok, "", "not the file's name"},
		{"a built-in's name", "operator.md", "name: operator\ndescription: d\n", "", "built in"},
		{"the orchestrator", "mine.md", ok + "kind: orchestrator\n", "", "Automan's own"},
		{"another kind", "mine.md", ok + "kind: pirate\n", "", "only operator"},
		{"no description", "mine.md", "name: mine\n", "", "no description"},
		{"a long description", "mine.md", "name: mine\ndescription: " + strings.Repeat("x", 301) + "\n", "", "300 at most"},
		{"no prompt", "mine.md", ok, " ", "no prompt"},
		{"a long prompt", "mine.md", ok, strings.Repeat("x", 8001), "8000 at most"},
		{"the rules twice", "mine.md", ok, "{{rules}} and {{rules}}", "more than once"},
		{"steps over the limit", "mine.md", ok + "limits: {steps: 501}\n", "", "steps"},
		{"minutes over the limit", "mine.md", ok + "limits: {minutes: 241}\n", "", "minutes"},
		{"cost over the limit", "mine.md", ok + "limits: {cost: 50.5}\n", "", "cost"},
		{"a limit Automan does not know", "mine.md", ok + "limits: {hours: 2}\n", "", `unknown field "hours"`},
	} {
		body := c.body
		if body == "" {
			body = "Be brief."
		}
		_, err := ParseDefinition(c.file, []byte(defText(c.head, body)), false)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", c.name, err, c.want)
		}
	}
}

// What a definition may say is read as written: patterns, limits, the
// skills it has (none, which is not all), and "inherit".
func TestParseDefinition(t *testing.T) {
	text := defText(`name: quick-look
description: Looks and reports.
extensions: [phone, finish]
tools: [phone_*, -phone_app, remember]
model: claude-sonnet-5-5
limits: {steps: 12, minutes: 5, cost: 0.5}
skills: []
`, "\nLook.\n\n")
	got, err := ParseDefinition("/data/agents/quick-look.md", []byte(text), false)
	if err != nil {
		t.Fatal(err)
	}
	want := Definition{Name: "quick-look", Description: "Looks and reports.", Kind: KindOperator,
		Tools: []string{"phone_*", "-phone_app", "remember"}, Model: "claude-sonnet-5-5", Steps: 12, Minutes: 5, Cost: 0.5,
		Extensions: []string{"phone", "finish"}, Skills: []string{}, Body: "Look.", Path: "/data/agents/quick-look.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	text = defText("name: plain\ndescription: d\nextensions: [phone]\nmodel: inherit\nlimits: inherit\n", "Be brief.")
	got, err = ParseDefinition("plain.md", []byte(text), false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "" || got.Steps != 0 || got.Minutes != 0 || got.Cost != 0 || got.Skills != nil {
		t.Errorf("inherit and no skills: %+v", got)
	}
}

// The folder's list: the built-ins first, the person's by name, and each
// file that was refused with why; what is not a definition file is left
// alone.
func TestDefinitionsList(t *testing.T) {
	dir := t.TempDir()
	good := func(name string) string {
		return defText("name: "+name+"\ndescription: d\nextensions: [phone]\n", "Be brief.")
	}
	writeFile(t, dir, "zebra.md", good("zebra"))
	writeFile(t, dir, "apple.md", good("apple"))
	writeFile(t, dir, "bad.md", defText("name: bad\ndescription: d\nrules: off\n", "Be brief."))
	writeFile(t, dir, "ghost.md", good("other"))
	writeFile(t, dir, "notes.txt", "not a definition")
	writeFile(t, dir, ".hidden.md", good("hidden"))
	if err := os.Mkdir(filepath.Join(dir, "sub.md"), 0o700); err != nil {
		t.Fatal(err)
	}

	defs, problems := OpenDefinitions(dir).List()
	var names []string
	for _, d := range defs {
		names = append(names, d.Name)
	}
	if strings.Join(names, " ") != "operator orchestrator desk apple zebra" || !defs[0].Builtin || !defs[2].Builtin || defs[3].Builtin || defs[3].Path != filepath.Join(dir, "apple.md") {
		t.Errorf("definitions %v: %+v", names, defs)
	}
	got := map[string]string{}
	for _, p := range problems {
		got[p.File] = p.Err.Error()
	}
	if len(got) != 2 || got["bad.md"] != `unknown field "rules"` || !strings.Contains(got["ghost.md"], "not the file's name") {
		t.Errorf("problems %v", got)
	}

	// No folder, or none yet: the built-ins, and nothing to report.
	for _, d := range []string{"", filepath.Join(dir, "none")} {
		defs, problems := OpenDefinitions(d).List()
		if len(defs) != 3 || defs[0].Name != operatorName || defs[1].Name != orchestratorName || defs[2].Name != deskName || len(problems) != 0 {
			t.Errorf("%q: %v, %v", d, defs, problems)
		}
	}
}

func TestDefinitionsWriteAndDelete(t *testing.T) {
	dir := t.TempDir()
	d := OpenDefinitions(filepath.Join(dir, "agents"))
	def := Definition{Name: "quick-look", Description: "Looks: and reports.", Extensions: opExts, Tools: []string{"phone_*", "-phone_app", "remember"},
		Model: "claude-sonnet-5-5", Steps: 12, Minutes: 5, Cost: 0.5, Skills: []string{}, Body: "Look.\n\n---\nThen stop."}
	if err := d.Write("", def); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "agents", "quick-look.md")
	if fi, err := os.Stat(file); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v, %v", fi, err)
	}
	if es, _ := os.ReadDir(filepath.Join(dir, "agents")); len(es) != 1 {
		t.Errorf("the folder holds %d files, want the one", len(es))
	}
	got, ok := d.Get("quick-look")
	def.Kind, def.Path = KindOperator, file
	if !ok || !reflect.DeepEqual(got, def) {
		t.Errorf("read back %+v, wrote %+v", got, def)
	}
	// Writing it with its own name as old edits it.
	def.Description = "Looks."
	if err := d.Write("quick-look", def); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Get("quick-look"); got.Description != "Looks." {
		t.Errorf("description %q after the second write", got.Description)
	}
	if err := d.Delete("quick-look"); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Get("quick-look"); ok {
		t.Error("still there after Delete")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("file after Delete: %v", err)
	}
}

// Write judges a definition as reading its file would, and writes nothing
// it refuses; Delete leaves the built-ins and anything outside the folder.
func TestDefinitionsRefusals(t *testing.T) {
	dir := t.TempDir()
	d := OpenDefinitions(dir)
	ok := Definition{Name: "mine", Description: "d", Extensions: opExts, Body: "Be brief."}
	for _, c := range []struct {
		name string
		edit func(*Definition)
		want string
	}{
		{"a built-in's name", func(d *Definition) { d.Name = "operator" }, "built in"},
		{"a built-in's name marked as one", func(d *Definition) { d.Name, d.Builtin = "operator", true }, "built in"},
		{"a tool never granted", func(d *Definition) { d.Tools = []string{"phone_release"} }, "never gives"},
		{"the orchestrator", func(d *Definition) { d.Kind = "orchestrator" }, "Automan's own"},
		{"a name that leaves the folder", func(d *Definition) { d.Name = "../mine" }, "name"},
	} {
		def := ok
		c.edit(&def)
		if err := d.Write("", def); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Write, %s: %v, want one with %q", c.name, err, c.want)
		}
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Errorf("a refused Write left %d files", len(es))
	}
	if err := OpenDefinitions("").Write("", ok); err == nil {
		t.Error("Write without a folder")
	}
	for _, name := range []string{"operator", "missing", "../operator", ".hidden", ""} {
		if err := d.Delete(name); err == nil {
			t.Errorf("Delete(%q) succeeded", name)
		}
	}
}

// Write creates only what is not there, edits what old names, and renames
// without losing the old file when the new name is taken.
func TestDefinitionsWriteOld(t *testing.T) {
	dir := t.TempDir()
	d := OpenDefinitions(dir)
	def := func(name string) Definition {
		return Definition{Name: name, Description: "d " + name, Extensions: opExts, Body: "Be brief."}
	}
	for _, name := range []string{"a", "b"} {
		if err := d.Write("", def(name)); err != nil {
			t.Fatal(err)
		}
	}
	// A refused file holds its name too.
	if err := os.WriteFile(filepath.Join(dir, "broken.md"), []byte("no header"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ old, name string }{{"", "a"}, {"", "broken"}, {"a", "b"}, {"a", "broken"}} {
		if err := d.Write(c.old, def(c.name)); !errors.Is(err, ErrDefinitionExists) {
			t.Errorf("Write(%q, %q) = %v, want ErrDefinitionExists", c.old, c.name, err)
		}
	}
	for _, old := range []string{"missing", "../a", ".a"} {
		if err := d.Write(old, def("c")); !errors.Is(err, ErrDefinitionNotFound) {
			t.Errorf("Write(%q, c) = %v, want ErrDefinitionNotFound", old, err)
		}
	}
	if err := d.Write("a", def("c")); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Get("a"); ok {
		t.Error("the old file is still there after the rename")
	}
	if got, ok := d.Get("c"); !ok || got.Description != "d c" {
		t.Errorf("renamed: %+v, %v", got, ok)
	}
	if got, _ := d.Get("b"); got.Description != "d b" {
		t.Errorf("a refused rename changed b: %+v", got)
	}
}

// agentsAndSkills returns a Runner over skills a and b and over agents that
// list them in the ways that matter, with the agents' folder.
func agentsAndSkills(t *testing.T) (*Runner, string) {
	t.Helper()
	store, sdir := openSkills(t)
	keep(t, sdir, "a", skillText("a", "A.", "", "a"), nil)
	keep(t, sdir, "b", skillText("b", "B.", "", "b"), nil)
	dir := t.TempDir()
	defs := OpenDefinitions(dir)
	for name, list := range map[string][]string{
		"lists-a":    {"a", "b"},
		"lists-only": {"a"},
		"lists-b":    {"b"},
		"lists-new":  {"c", "a"},
		"lists-none": {},
		"lists-all":  nil,
	} {
		if err := defs.Write("", Definition{Name: name, Description: "d", Extensions: opExts, Body: "Be brief.", Skills: list}); err != nil {
			t.Fatal(err)
		}
	}
	// A refused file that lists a is kept as it is.
	writeFile(t, dir, "refused.md", defText("name: refused\ndescription: d\nskills: [a]\nbogus: 1\n", "Be brief."))
	r := New(Options{Skills: store, Definitions: defs})
	t.Cleanup(r.Close)
	return r, dir
}

func agentSkills(t *testing.T, r *Runner, name string) []string {
	t.Helper()
	d, ok := r.Definitions().Get(name)
	if !ok {
		t.Fatalf("no agent %s", name)
	}
	return d.Skills
}

// Renaming a skill renames it in the agents that list it and leaves the
// other agents, and the refused file, as they were.
func TestWriteSkillRenamesInAgents(t *testing.T) {
	r, dir := agentsAndSkills(t)
	refused, _ := os.ReadFile(filepath.Join(dir, "refused.md"))
	if err := r.WriteSkill("a", edit("renamed", "A.", "a")); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"lists-a":    {"renamed", "b"},
		"lists-only": {"renamed"},
		"lists-b":    {"b"},
		"lists-new":  {"c", "renamed"},
		"lists-none": {},
	} {
		if got := agentSkills(t, r, name); !slices.Equal(got, want) || got == nil {
			t.Errorf("%s skills = %#v, want %v", name, got, want)
		}
	}
	if got := agentSkills(t, r, "lists-all"); got != nil {
		t.Errorf("lists-all skills = %#v, want nil", got)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "refused.md")); string(now) != string(refused) {
		t.Errorf("the refused file changed:\n%s", now)
	}
}

// A skill renamed onto a name an agent already lists is listed once.
func TestWriteSkillRenameOntoListedName(t *testing.T) {
	r, _ := agentsAndSkills(t)
	if err := r.WriteSkill("a", edit("c", "A.", "a")); err != nil {
		t.Fatal(err)
	}
	if got := agentSkills(t, r, "lists-new"); !slices.Equal(got, []string{"c"}) {
		t.Errorf("lists-new skills = %v, want [c]", got)
	}
}

// A skill that cannot be renamed changes no agent, and editing a skill in
// place does not touch them.
func TestWriteSkillRefusedChangesNoAgent(t *testing.T) {
	r, dir := agentsAndSkills(t)
	read := func() map[string]string {
		out := map[string]string{}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			out[e.Name()] = string(data)
		}
		return out
	}
	before := read()
	if err := r.WriteSkill("a", edit("b", "A.", "a")); !errors.Is(err, skills.ErrExists) {
		t.Fatalf("onto a taken name: error = %v", err)
	}
	if err := r.WriteSkill("a", edit("a", "Edited.", "a")); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read(), before) {
		t.Error("an agent file changed")
	}
}

// Delete takes a file List refused, by the name List gives: one with no
// valid name, and one named as a built-in.
func TestDefinitionsDeleteRefused(t *testing.T) {
	dir := t.TempDir()
	d := OpenDefinitions(dir)
	for _, name := range []string{"Bad Name.md", "operator.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("no header"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, problems := d.List()
	if len(problems) != 2 {
		t.Fatalf("problems: %v", problems)
	}
	for _, p := range problems {
		if err := d.Delete(p.Name); err != nil {
			t.Errorf("Delete(%q): %v", p.Name, err)
		}
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Errorf("%d files left", len(es))
	}
}

// server is the tools the MCP server offers, as a task lists them.
func server(t *testing.T) []ai.Tool {
	t.Helper()
	var out []ai.Tool
	for _, n := range mcp.ToolNames() {
		out = append(out, ai.Tool{Name: n})
	}
	return out
}

func toolNames(ts []ai.Tool) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Name)
	}
	return out
}

// What a definition's patterns give a task: the forbidden set never,
// whatever they say, finish always and last, remember when the task uses
// notes and the file asks for it, skill always, just before finish,
// phone_handoff not when nobody watches, and for a row of a job no phone_app,
// no notes and, when it types secrets, none of the tools that read beyond the screen.
func TestDefinitionTools(t *testing.T) {
	unattended := &Scheduled{Unattended: true}
	for _, c := range []struct {
		name    string
		tools   []string
		memory  bool
		sch     *Scheduled
		job     *jobRef
		has     []string
		lacks   []string
		exactly []string
	}{
		{name: "phone_*", tools: []string{"phone_*"}, has: []string{"phone_tap", "phone_app", "phone_handoff", skillName}, lacks: []string{rememberName}},
		{name: "* with notes", tools: []string{"*"}, memory: true, has: []string{"phone_tap", rememberName, skillName}},
		{name: "* without notes", tools: []string{"*"}, has: []string{"phone_tap"}, lacks: []string{rememberName}},
		{name: "notes the file does not ask for", tools: []string{"phone_*"}, memory: true, lacks: []string{rememberName}},
		{name: "a removal", tools: []string{"phone_*", "-phone_app", "-phone_logs"}, has: []string{"phone_tap"}, lacks: []string{"phone_app", "phone_logs"}},
		{name: "a removal first does nothing", tools: []string{"-phone_app", "phone_*"}, has: []string{"phone_app"}},
		{name: "unattended", tools: []string{"phone_*"}, sch: unattended, has: []string{"phone_request_approval"}, lacks: []string{"phone_handoff"}},
		{name: "unattended by name", tools: []string{"phone_handoff", "phone_tap"}, sch: unattended, exactly: []string{"phone_tap", skillName, finishName}},
		{name: "a task tool by glob", tools: []string{"phone_task_*", "phone_tap"}, exactly: []string{"phone_tap", skillName, finishName}},
		{name: "skill taken out is still there", tools: []string{"phone_tap", "-skill"}, exactly: []string{"phone_tap", skillName, finishName}},
		{name: "a row of a job", tools: []string{"*"}, memory: true, job: &jobRef{}, has: []string{"phone_tap", "phone_traffic"}, lacks: []string{"phone_app", rememberName}},
		{name: "none", exactly: []string{skillName, finishName}},
	} {
		// A phone_task_ tool added to the server later is never given either.
		offered := append(server(t), ai.Tool{Name: "phone_task_later"})
		got := toolNames(Definition{Tools: c.tools}.tools(offered, c.sch, c.job, c.memory))
		for _, n := range got {
			if forbidden(n) {
				t.Errorf("%s: %s offered", c.name, n)
			}
		}
		if got[len(got)-1] != finishName || slices.Index(got, finishName) != len(got)-1 {
			t.Errorf("%s: finish is not last, once: %v", c.name, got)
		}
		for _, n := range orchestratorNames {
			if slices.Contains(got, n) {
				t.Errorf("%s: the orchestrator's %s in %v", c.name, n, got)
			}
		}
		for _, n := range c.has {
			if !slices.Contains(got, n) {
				t.Errorf("%s: no %s in %v", c.name, n, got)
			}
		}
		for _, n := range c.lacks {
			if slices.Contains(got, n) {
				t.Errorf("%s: %s in %v", c.name, n, got)
			}
		}
		if c.exactly != nil && !slices.Equal(got, c.exactly) {
			t.Errorf("%s: %v, want %v", c.name, got, c.exactly)
		}
	}
	// remember and skill go just before finish, after the phone's tools.
	got := toolNames(Definition{Tools: []string{"*"}}.tools(server(t), nil, nil, true))
	if n := len(got); got[n-3] != rememberName || got[n-2] != skillName || got[n-1] != finishName {
		t.Errorf("order %v", got)
	}
}

// Automan's rules are in every prompt: where the body puts them, or before
// the body when it does not.
func TestSystemPromptRules(t *testing.T) {
	cfg := Config{Provider: providers.Anthropic, MaxSteps: 7}
	inside := Definition{Body: "Intro.\n\nRules:\n{{rules}}\n- Mine.\n\nStay within {{steps}} steps."}
	want := "Intro.\n\nRules:\n" + rules + "\n- Mine.\n\nStay within 7 steps."
	if got := systemPrompt(inside, cfg, false, "", nil); got != want {
		t.Errorf("rules inside the body:\n%s\nwant:\n%s", got, want)
	}
	before := Definition{Body: "Be brief."}
	want = "Automan's rules:\n" + rules + "\n\nBe brief."
	if got := systemPrompt(before, cfg, false, "", nil); got != want {
		t.Errorf("rules before the body:\n%s\nwant:\n%s", got, want)
	}
	// What follows, in order: the notes, then the schedule's rules.
	got := systemPrompt(before, cfg, true, "", &Scheduled{Unattended: true})
	i, j, k := strings.Index(got, "Be brief."), strings.Index(got, "\n\nNotes:\n"), strings.Index(got, "This task was scheduled")
	if i < 0 || j < i || k < j {
		t.Errorf("order of body, notes and schedule: %d %d %d", i, j, k)
	}
}

func TestAPersonsDefinitionRunsATask(t *testing.T) {
	defs := OpenDefinitions(t.TempDir())
	err := defs.Write("", Definition{Name: "quick-look", Description: "Looks.", Extensions: opExts, Tools: []string{"phone_observe"},
		Model: "anthropic/claude-sonnet-5-5", Steps: 7, Body: "You only look. Stay within {{steps}} steps."})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := newHarnessWith(t, func(o *Options) {
		o.TranscriptDir, o.Definitions = dir, defs
		o.Model = func(ref string) (ai.Model, bool) {
			return ai.Model{Provider: providers.Anthropic, ID: "claude-sonnet-5-5"}, ref == "anthropic/claude-sonnet-5-5"
		}
	})
	h.api.turns = []turn{finishes("Looked.")}
	st := h.run(t, Config{Provider: providers.Anthropic, Agent: "quick-look"}, "Look at the screen")
	if st.End != hrt.Done || st.Config.MaxSteps != 7 || st.Config.Model != "claude-sonnet-5-5" {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 1 || reqs[0].body["model"] != "claude-sonnet-5-5" {
		t.Fatalf("requests: %v", reqs)
	}
	got := describeOperator(t, reqs[0].raw)
	for _, want := range []string{"You only look. Stay within 7 steps.", "Automan's rules:\n" + rules, "=== tool names\nphone_observe\nskill\nfinish\n\n=== tool skill"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "You are Automan, operating") {
		t.Errorf("the operator's prompt in\n%s", got)
	}
	h2 := onlyTranscript(t, dir).Header
	if h2.Agent != "quick-look" || h2.Model.ID != "claude-sonnet-5-5" || h2.Limits.Steps != 7 {
		t.Errorf("header: %+v", h2)
	}
}

// A task that names a definition that is gone or refused does not start its
// model: it ends as an error with the reason.
func TestATaskNamingAnUnrunnableDefinitionFails(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "broken.md", defText("name: broken\ndescription: d\nrules: off\n", "Be brief."))
	h := newHarnessWith(t, func(o *Options) { o.Definitions = OpenDefinitions(dir) })
	for agent, want := range map[string]string{"gone": `no agent named "gone"`, "broken": `unknown field "rules"`,
		orchestratorName: "does no task on a phone"} {
		st := h.run(t, Config{Provider: providers.Anthropic, Agent: agent}, "Look at the screen")
		if st.End != hrt.Error || !strings.Contains(st.Summary, want) {
			t.Errorf("%s: %v %q, want an error with %q", agent, st.End, st.Summary, want)
		}
	}
	if n := len(h.api.requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// An agent's task (phone_task_run) runs the built-in operator, whatever
// agent Ask Automan's settings name.
func TestStartForRunsTheBuiltInOperator(t *testing.T) {
	defs := OpenDefinitions(t.TempDir())
	if err := defs.Write("", Definition{Name: "quick-look", Description: "Looks.", Extensions: opExts, Body: "You only look."}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	h := newHarnessWith(t, func(o *Options) { o.TranscriptDir, o.Definitions = dir, defs },
		func(o *gateway.Options) { o.TrustNewAgents = true })
	h.api.turns = []turn{finishes("Looked.")}
	if _, err := h.r.StartFor(Config{Provider: providers.Anthropic, Agent: "quick-look"}, Request{Device: "pixel", Task: "Look", Agent: gateway.AgentInfo{Name: "Claude Code"}}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != hrt.Done || st.Config.Agent != "" {
		t.Fatalf("status: %+v", st)
	}
	if got := describeOperator(t, h.api.requests()[0].raw); !strings.Contains(got, "You are Automan, operating") || strings.Contains(got, "You only look.") {
		t.Errorf("not the operator's prompt:\n%s", got)
	}
	if a := onlyTranscript(t, dir).Header.Agent; a != operatorName {
		t.Errorf("header agent %q", a)
	}
}

// A conversation cut off by a restart can be continued when its operator
// definition is still there; one whose definition is gone or refused opens
// but cannot be continued.
func TestRestoreSkipsAMissingDefinition(t *testing.T) {
	defs := t.TempDir()
	writeFile(t, defs, "mine.md", defText("name: mine\ndescription: d\nextensions: [phone]\n", "Be brief."))
	writeFile(t, defs, "broken.md", defText("name: broken\ndescription: d\nrules: off\n", "Be brief."))
	dir := t.TempDir()
	for i, c := range []struct{ agent, device string }{
		{operatorName, "a"}, {"mine", "b"}, {"gone", "c"}, {"broken", "d"},
		{"mine", "e"}, {"gone", "e"}, // e: the newer conversation's agent is gone
	} {
		tr, err := session.Create(dir, session.Header{Agent: c.agent, Ref: fmt.Sprintf("t_%d", i), Words: c.device, Meta: meta{Device: c.device}.raw(),
			Created: time.Now().Add(-time.Hour * time.Duration(10-i)), Model: session.Model{Provider: "anthropic", ID: "claude-opus-5-5"}})
		if err != nil {
			t.Fatal(err)
		}
		tr.Close()
	}
	r := New(Options{TranscriptDir: dir, Definitions: OpenDefinitions(defs)})
	t.Cleanup(r.Close)
	got := map[string]string{}
	for _, device := range []string{"a", "b", "c", "d", "e"} {
		if st, ok := convOf(t, r, device); ok && st.Continuable {
			got[device] = st.Config.Agent
		}
	}
	if len(got) != 2 || got["a"] != operatorName || got["b"] != "mine" {
		t.Errorf("continuable %v, want a (operator) and b (mine)", got)
	}
}

// An operator has the tools of Automan's server and its own three: a name
// that is neither is refused, the names of the orchestrator's tools included,
// and what Automan never grants is refused by name, not as a removal.
func TestOperatorToolNames(t *testing.T) {
	for _, c := range []struct{ tool, want string }{
		{"phone_tap", ""},
		{"phone_*", ""},
		{"-phone_app", ""},
		{"-phone_connect", ""},
		{"remember", ""},
		{"skill", ""},
		{"finish", ""},
		{"phone_connect", "never gives phone_connect"},
		{"phone_task_run", "never gives phone_task_run"},
		{"phones", `no tool named "phones"`},
		{"rows", `no tool named "rows"`},
		{"subagent", `no tool named "subagent"`},
		{"batch", `no tool named "batch"`},
		{"wait", `no tool named "wait"`},
		{"steer", `no tool named "steer"`},
		{"cancel", `no tool named "cancel"`},
		{"-subagent", `no tool named "subagent"`},
	} {
		_, err := check(Definition{Name: "mine", Description: "d", Extensions: opExts, Body: "b", Tools: []string{c.tool}})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", c.tool, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want one with %q", c.tool, err, c.want)
		}
	}
}

// The built-in orchestrator has exactly its own tools, in the order a request
// lists them, and no tool of a phone; its limits are its own.
func TestBuiltinOrchestrator(t *testing.T) {
	def, ok := OpenDefinitions("").Get(orchestratorName)
	if !ok || def.Kind != KindOrchestrator || !def.Builtin {
		t.Fatalf("%+v", def)
	}
	want := append(slices.Clone(orchestratorNames), skillName, finishName)
	if got := toolNames(def.orchestratorTools()); !slices.Equal(got, want) {
		t.Errorf("tools %v, want %v", got, want)
	}
	if def.Steps != 60 || def.Minutes != 30 || def.Cost != 1 {
		t.Errorf("limits %d steps, %d minutes, US$%v", def.Steps, def.Minutes, def.Cost)
	}
	if cfg, _ := def.apply(Config{Provider: providers.Anthropic, MaxSteps: 100}.Normalize(), nil); cfg.MaxSteps != 60 || cfg.MaxTime != 30*time.Minute || cfg.MaxCost != 1 {
		t.Errorf("config %+v", cfg)
	}
	// A pattern of phone tools picks none of them, and a removal drops one.
	narrow := Definition{Tools: []string{"*", "-wait"}}.orchestratorTools()
	if got := toolNames(narrow); slices.Contains(got, waitName) || !slices.Contains(got, subagentName) || slices.ContainsFunc(got, forbidden) {
		t.Errorf("tools %v", got)
	}
}

// An orchestrator's tools are its own: a phone's tool, one Automan never
// grants and the operator's note are refused whatever the file says, and the
// kind is Automan's: a person's file of it is refused.
func TestOrchestratorToolNames(t *testing.T) {
	for _, c := range []struct{ tool, want string }{
		{"phones", ""},
		{"subagent", ""},
		{"-wait", ""},
		{"skill", ""},
		{"finish", ""},
		{"*", ""},
		{"phone_*", ""},
		{"phone_tap", `no tool named "phone_tap"`},
		{"phone_connect", `no tool named "phone_connect"`},
		{"phone_task_run", `no tool named "phone_task_run"`},
		{"-phone_tap", `no tool named "phone_tap"`},
		{"remember", `no tool named "remember"`},
	} {
		_, err := check(Definition{Name: "orchestrator", Kind: KindOrchestrator, Builtin: true, Description: "d", Extensions: ExtensionNames(KindOrchestrator), Body: "b", Tools: []string{c.tool}})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", c.tool, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error %v, want one with %q", c.tool, err, c.want)
		}
	}
	dir := t.TempDir()
	writeFile(t, dir, "mine.md", defText("name: mine\nkind: orchestrator\ndescription: d\n", "Be brief."))
	defs, problems := OpenDefinitions(dir).List()
	if len(problems) != 1 || len(defs) != 3 {
		t.Errorf("%d definitions, problems %v", len(defs), problems)
	}
}

// A definition's model is a model of Settings › Providers, provider/model,
// with its address, API and price; one that is not on there is an error,
// not a model of another provider.
func TestDefinitionModel(t *testing.T) {
	gw := ai.Model{Provider: "custom-a1", API: ai.APIOpenAIResponses, ID: "big", BaseURL: "https://gw.example/v1", Cost: &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: 1, Output: 2}}}
	resolve := func(ref string) (ai.Model, bool) { return gw, ref == "custom-a1/big" }
	base := Config{Provider: "deepseek", Model: "deepseek-flash", Price: &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: 9, Output: 9}}}.Normalize()
	if cfg, err := (Definition{Model: "custom-a1/big"}).apply(base, resolve); err != nil || !reflect.DeepEqual(cfg.LLM(), gw) {
		t.Fatalf("resolved: %+v %v", cfg, err)
	}
	for _, m := range []string{"deepseek-pro", "custom-a1/small"} {
		if _, err := (Definition{Name: "mine", Model: m}).apply(base, resolve); err == nil || !strings.Contains(err.Error(), "Settings › Providers") {
			t.Errorf("%s: %v", m, err)
		}
	}
	if cfg, err := (Definition{}).apply(base, resolve); err != nil || !reflect.DeepEqual(cfg.LLM(), base.LLM()) {
		t.Errorf("no model: %+v %v", cfg, err)
	}
}
