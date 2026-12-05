package operator

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/golden"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
)

// A conversation may use the person's skills that are on as it starts, or
// those of them it names; an agent's and a schedule's get the default, and
// a skill switched on later changes none of them.
func TestConversationSkillsAsItStarts(t *testing.T) {
	store := writeSkills(t)
	if err := store.Write("", edit("later", "Switched on later.", "Body.")); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOn("later", false); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWith(t, func(o *Options) { o.Skills = store }, func(o *gateway.Options) { o.TrustNewAgents = true })
	h.api.turns = []turn{finishes("Done.")}
	cfg := Config{Provider: providers.Anthropic}
	var ids []string
	for _, c := range []struct {
		name  string
		start func() (string, error)
		want  string
	}{
		{"default", func() (string, error) { return h.r.Start(cfg, Request{Device: "pixel", Task: "Look"}) }, "sign-in-demo,tips"},
		{"named", func() (string, error) {
			return h.r.Start(cfg, Request{Device: "pixel", Task: "Look", Skills: []string{"tips", "gone", "later"}})
		}, "tips"},
		{"none", func() (string, error) {
			return h.r.Start(cfg, Request{Device: "pixel", Task: "Look", Skills: []string{}})
		}, ""},
		{"agent", func() (string, error) {
			st, err := h.r.StartFor(cfg, Request{Device: "pixel", Task: "Look", Agent: gateway.AgentInfo{Name: "Claude Code"}})
			return st.ID, err
		}, "sign-in-demo,tips"},
		{"scheduled", func() (string, error) {
			return h.r.StartScheduled(cfg, Request{Device: "pixel", Task: "Look"}, Scheduled{Unattended: true})
		}, "sign-in-demo,tips"},
	} {
		id, err := c.start()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if st := h.wait(t); strings.Join(st.Skills, ",") != c.want {
			t.Errorf("%s: skills %v, want %s", c.name, st.Skills, c.want)
		}
		ids = append(ids, id)
	}
	if err := store.SetOn("later", true); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.r.Conversation(ids[len(ids)-1]); strings.Join(st.Skills, ",") != "sign-in-demo,tips" {
		t.Errorf("after a skill was switched on: %v", st.Skills)
	}
}

// The model is told of the skills the conversation may use and of every
// guide; the skill tool and /skill:name know no other skill of the
// person's.
func TestConversationSkillsAreAllTheModelSees(t *testing.T) {
	h := newHarnessWith(t, func(o *Options) { o.Skills = writeSkills(t) })
	h.api.turns = []turn{calls(tool("s1", skillName, map[string]any{"name": "sign-in-demo"}), tool("s2", skillName, map[string]any{"name": "tips"})),
		finishes("Done.")}
	cfg := Config{Provider: providers.Anthropic}
	if _, err := h.r.Start(cfg, Request{Device: "pixel", Task: "Tip", Skills: []string{"tips"}}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Done {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	prompt := describeOperator(t, reqs[0].raw)
	if !strings.Contains(prompt, "<available_skills>\n- tips: How the person tips.\n</available_skills>") || strings.Contains(prompt, "sign-in-demo") ||
		!strings.Contains(prompt, "<guide ids>") {
		t.Errorf("the prompt:\n%s", prompt)
	}
	if last := reqs[1].raw; !strings.Contains(last, `No skill named \"sign-in-demo\"`) || !strings.Contains(last, "Round up.") {
		t.Errorf("results:\n%s", last)
	}
	_, err := h.r.Start(cfg, Request{Device: "pixel", Task: "/skill:sign-in-demo Sign in", Skills: []string{"tips"}})
	if no := (*NoSkillError)(nil); !errors.As(err, &no) || no.Name != "sign-in-demo" {
		t.Errorf("a skill the conversation may not use: %v", err)
	}
}

// TestRecordedSkillsChange records a conversation whose skills the person
// changes while it runs and after it ended: the system prompt stays, and
// the change reaches the model as a message of its own with the next
// request.
func TestRecordedSkillsChange(t *testing.T) {
	h := newHarnessWith(t, func(o *Options) { o.Skills = writeSkills(t) })
	k := runnerKindNamed("anthropic")
	answers := func(c acall) any { return json.RawMessage(k.reply(answer{calls: []acall{c}})) }
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return answers(acall{id: "call_1", name: "phone_observe", args: "{}"})
		},
		func(string, *http.Request) any {
			if err := h.r.SetSkills(convID(t, h.r, "pixel"), []string{"sign-in-demo"}); err != nil {
				t.Error(err)
			}
			return answers(acall{id: "call_2", name: "phone_observe", args: "{}"})
		},
		func(string, *http.Request) any {
			return answers(acall{id: "call_3", name: skillName, args: mustJSON(map[string]any{"name": "tips"})})
		},
		func(string, *http.Request) any {
			return answers(acall{id: "call_4", name: finishName, args: mustJSON(map[string]any{"outcome": "done", "summary": "Looked."})})
		},
		func(string, *http.Request) any {
			return answers(acall{id: "call_5", name: finishName, args: mustJSON(map[string]any{"outcome": "done", "summary": "Again."})})
		},
	}
	if _, err := h.r.Start(k.cfg(ai.AnthropicURL), Request{Device: "pixel", Task: "Look", Skills: []string{"tips"}}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Done || strings.Join(st.Skills, ",") != "sign-in-demo" {
		t.Fatalf("status: %+v", st)
	}
	id := convID(t, h.r, "pixel")
	if err := h.r.SetSkills(id, []string{"sign-in-demo", "tips"}); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Continue(id, "Once more.", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Done {
		t.Fatalf("status after continue: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 5 {
		t.Fatalf("%d requests", len(reqs))
	}
	for i, r := range reqs[1:] {
		if describeOperator(t, r.raw) != describeOperator(t, reqs[0].raw) {
			t.Errorf("request %d has another system prompt", i+2)
		}
	}
	if text := automanText(t, reqs[4]); !strings.Contains(text, "Added:\n<available_skills>\n- tips: How the person tips.\n</available_skills>") ||
		strings.Contains(text, "Taken away") {
		t.Errorf("the continue:\n%s", text)
	}
	golden.Compare(t, "testdata/requests/runner-skills.txt", recorded(t, reqs))
}

// The skills a conversation may use outlive a restart, also a change made
// after it ended; Continue tells the model of the change once.
func TestConversationSkillsAfterARestart(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	store := writeSkills(t)
	with := func(t *testing.T) *harness {
		return newHarnessWith(t, func(o *Options) { o.TranscriptDir, o.Skills = dir, store },
			func(o *gateway.Options) { o.DataDir = data })
	}
	h1 := with(t)
	h1.api.turns = []turn{finishes("Done.")}
	if _, err := h1.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look", Skills: []string{"tips"}}); err != nil {
		t.Fatal(err)
	}
	h1.wait(t)
	id := convID(t, h1.r, "pixel")
	if err := h1.r.SetSkills(id, []string{"sign-in-demo"}); err != nil {
		t.Fatal(err)
	}
	h1.r.Close()

	h2 := with(t)
	if err := h2.r.SetSkills(id, nil); !errors.Is(err, ErrNotLoaded) {
		t.Fatalf("a conversation not open: %v", err)
	}
	if st, _ := convOf(t, h2.r, "pixel"); strings.Join(st.Skills, ",") != "sign-in-demo" {
		t.Fatalf("skills after the restart: %v", st.Skills)
	}
	h2.api.turns = []turn{calls(tool("s1", skillName, map[string]any{"name": "tips"})), finishes("Done.")}
	for _, text := range []string{"Go on", "Once more"} {
		if err := h2.r.Continue(id, text, nil, Extra{}); err != nil {
			t.Fatal(err)
		}
		h2.wait(t)
	}
	reqs := h2.api.requests()
	if prompt := describeOperator(t, reqs[0].raw); !strings.Contains(prompt, "- tips: How the person tips.\n</available_skills>") || strings.Contains(prompt, "sign-in-demo") {
		t.Errorf("the prompt after the restart:\n%s", prompt)
	}
	want := "The person changed which of their skills this task may use.\nAdded:\n<available_skills>\n- sign-in-demo: Signs in to Demo App.\n</available_skills>\n" +
		"Taken away, not to be read or followed any more: tips"
	if first := automanText(t, reqs[0]); !strings.Contains(first, want) {
		t.Errorf("the first request after the restart:\n%s", first)
	}
	if !strings.Contains(reqs[1].raw, `No skill named \"tips\"`) {
		t.Errorf("a skill taken away was read:\n%s", reqs[1].raw)
	}
	if again := automanText(t, reqs[len(reqs)-1]); strings.Contains(again, "changed which of their skills") {
		t.Errorf("told again:\n%s", again)
	}
}
