package operator

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

var messageBlockRe = regexp.MustCompile(`(?s)<message>.*</message>`)

// modeNoteIn is the mode note of a request's last message, outside the
// person's message block.
func modeNoteIn(t *testing.T, r request, want string) {
	t.Helper()
	text := automanText(t, r)
	if !strings.Contains(text, want) || strings.Contains(strings.Join(messageBlockRe.FindAllString(text, -1), ""), "Permission mode") {
		t.Errorf("no %q outside the message block in:\n%s", want, text)
	}
}

// A stricter mode holds for the step that waits for the person: its
// approval is withdrawn at once, and the model hears the new mode with its
// next request.
func TestModeNarrowsAtOnce(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 20 * time.Millisecond })
	h.dev.Show("cart")
	go func() {
		if _, ok := needsApproval(t, h); ok {
			if err := h.r.SetMode(convID(t, h.r, "pixel"), policy.ModeReadOnly); err != nil {
				t.Error(err)
			}
		}
	}()
	h.api.turns = []turn{
		callsFrom(func(last string) []call { return []call{placeOrder(t, "t1", last)} }),
		func(last string, r *http.Request) any {
			if !strings.Contains(last, "The person changed the mode to Read only.") {
				t.Errorf("after the change:\n%s", last)
			}
			return finishes("Did not order.")(last, r)
		},
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Order lunch")
	if st.End != runtime.Done || taps(h.dev) != 0 || st.Mode != policy.ModeReadOnly || !st.ModeSet {
		t.Fatalf("status: %+v, %d taps", st, taps(h.dev))
	}
	reqs := h.api.requests()
	def := h.g.DefaultMode()
	if first := automanText(t, reqs[0]); !strings.Contains(first, "Permission mode: "+def.Name()+" (the person's default).") {
		t.Errorf("the first request:\n%s", first)
	}
	modeNoteIn(t, reqs[1], "Permission mode: Read only (the person chose it for this conversation).")
	if tv := h.task(t); tv.Mode != policy.ModeReadOnly || tv.ModeFrom != policy.ModeFromSession {
		t.Errorf("task %s from %v", tv.Mode, tv.ModeFrom)
	}
}

// The mode chosen for a conversation and its skills outlive a restart,
// also a change made after it ended; each stretch tells the model its mode,
// and following again tells it what it follows.
func TestModeAndSkillsAfterARestart(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	store := writeSkills(t)
	with := func(t *testing.T) *harness {
		return newHarnessWith(t, func(o *Options) { o.TranscriptDir, o.Skills = dir, store },
			func(o *gateway.Options) { o.DataDir = data })
	}
	h1 := with(t)
	h1.api.turns = []turn{finishes("Done.")}
	if _, err := h1.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look", Skills: []string{"tips"}, Mode: policy.ModeFull}); err != nil {
		t.Fatal(err)
	}
	if st := h1.wait(t); st.Mode != policy.ModeFull || !st.ModeSet {
		t.Fatalf("status: %+v", st)
	}
	id := convID(t, h1.r, "pixel")
	if err := h1.r.SetMode(id, policy.ModeRules); err != nil {
		t.Fatal(err)
	}
	if err := h1.r.SetSkills(id, []string{"sign-in-demo"}); err != nil {
		t.Fatal(err)
	}
	h1.r.Close()

	h2 := with(t)
	if err := h2.r.SetMode(id, policy.ModeAuto); !errors.Is(err, ErrNotLoaded) {
		t.Fatalf("a conversation not open: %v", err)
	}
	if st, _ := convOf(t, h2.r, "pixel"); st.Mode != policy.ModeRules || !st.ModeSet || strings.Join(st.Skills, ",") != "sign-in-demo" {
		t.Fatalf("after the restart: %s set %v, skills %v", st.Mode, st.ModeSet, st.Skills)
	}
	h2.api.turns = []turn{finishes("Done.")}
	continueWith := func(text string) {
		t.Helper()
		if err := h2.r.Continue(id, text, nil, Extra{}); err != nil {
			t.Fatal(err)
		}
		h2.wait(t)
	}
	continueWith("Go on")
	reqs := h2.api.requests()
	modeNoteIn(t, reqs[0], "Permission mode: Rules (the person chose it for this conversation).")
	if first := automanText(t, reqs[0]); !strings.Contains(first, "Added:\n<available_skills>\n- sign-in-demo") {
		t.Errorf("the first request after the restart:\n%s", first)
	}
	if steps := h2.task(t).Steps; len(steps) < 3 || steps[2].Text != "Connected to Pixel 9 for “Look” in Rules" {
		t.Errorf("steps %+v", steps)
	}

	if err := h2.r.SetMode(id, ""); err != nil {
		t.Fatal(err)
	}
	def := h2.g.DefaultMode()
	if st, _ := convOf(t, h2.r, "pixel"); st.Mode != def || st.ModeSet {
		t.Fatalf("following again: %s set %v", st.Mode, st.ModeSet)
	}
	continueWith("Once more")
	modeNoteIn(t, h2.api.requests()[1], "Permission mode: "+def.Name()+" (the person's default).")
}

// A task another agent handed Automan runs in that agent's mode, also
// when the person continues it, until the person chooses one.
func TestForPersonStartsAtTheAgentsMode(t *testing.T) {
	h := newHarnessWith(t, nil, func(o *gateway.Options) { o.TrustNewAgents = true })
	if err := h.g.SetAgentMode("Claude Code", policy.ModeReadOnly); err != nil {
		t.Fatal(err)
	}
	h.api.turns = []turn{finishes("Done.")}
	cfg := Config{Provider: providers.Anthropic}
	st, err := h.r.StartFor(cfg, Request{Device: "pixel", Task: "Look", Agent: gateway.AgentInfo{Name: "Claude Code"}})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	const agents = "Permission mode: Read only (the person's choice for this agent)."
	if first := automanText(t, h.api.requests()[0]); !strings.Contains(first, agents) {
		t.Errorf("the agent's stretch:\n%s", first)
	}

	if err := h.r.Continue(st.ID, "Go on", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.Mode != policy.ModeReadOnly || st.ModeSet {
		t.Fatalf("the person's stretch: %s set %v", st.Mode, st.ModeSet)
	}
	if tv := h.task(t); tv.Mode != policy.ModeReadOnly || tv.ModeFrom != policy.ModeFromAgent {
		t.Errorf("the person's stretch: task %s from %v", tv.Mode, tv.ModeFrom)
	}

	if err := h.r.SetMode(st.ID, policy.ModeAuto); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Continue(st.ID, "Once more", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	reqs := h.api.requests()
	modeNoteIn(t, reqs[len(reqs)-1], "Permission mode: Auto (the person chose it for this conversation).")
	if tv := h.task(t); tv.Mode != policy.ModeAuto || tv.ModeFrom != policy.ModeFromSession {
		t.Errorf("after the person chose: task %s from %v", tv.Mode, tv.ModeFrom)
	}
}

// The tasks and batches of a job with a goal run in the job's mode, which
// read_only narrows and nothing the orchestrator asks for widens.
func TestSubtasksRunInTheJobsMode(t *testing.T) {
	for _, c := range []struct {
		name     string
		job      policy.Mode
		readOnly bool
		want     string
	}{
		{"the job's", policy.ModeReadOnly, false, "Permission mode: Read only (the person chose it for this conversation)."},
		{"narrowed", policy.ModeFull, true, "Permission mode: Read only (this task was started read-only)."},
		{"not narrowed", policy.ModeFull, false, "Permission mode: Full access (the person chose it for this conversation)."},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newGoalRig(t, 1)
			ds := g.dataset("pizza")
			g.play(g.block())
			id, err := g.r.StartGoal(Config{Provider: providers.Anthropic}, GoalSpec{Goal: "Look up dinner", Phones: []string{"p1"}, Mode: c.job})
			if err != nil {
				t.Fatal(err)
			}
			o := g.r.findJob(id).orch
			tk := task("p1", "Search for pizza")
			if c.readOnly {
				tk["read_only"] = true
			}
			sub := g.start(o, "single", tk)[0]
			poll(t, "the task", g.subIs(id, sub, SubDone))
			if firsts := g.opFirsts(); len(firsts) != 1 || !strings.Contains(firsts[0], c.want) {
				t.Errorf("the operator was told %q", firsts)
			}
			batch, _ := g.r.Job(g.propose(o, dishes(ds, "p1")))
			if batch.Spec.Mode != c.job {
				t.Errorf("the batch's mode %q", batch.Spec.Mode)
			}
		})
	}
}

// While the agent that handed a task drives it, the person's choice only
// narrows the agent's mode: a looser one waits for the person's stretch, a
// stricter one holds at once.
func TestAgentsStretchOnlyNarrows(t *testing.T) {
	h := newHarnessWith(t, nil, func(o *gateway.Options) { o.TrustNewAgents, o.MaxBlock = true, 20*time.Millisecond })
	h.dev.Show("cart")
	var id string
	started := make(chan string, 1)
	go func() {
		id = <-started
		if _, ok := needsApproval(t, h); !ok {
			return
		}
		if err := h.r.SetMode(id, policy.ModeFull); err != nil {
			t.Error(err)
		}
		if st, _ := h.r.Conversation(id); st.Mode != h.g.DefaultMode() || st.ModeSet || len(h.g.Needs()) != 1 {
			t.Errorf("after Full access: %s set %v, %d approvals", st.Mode, st.ModeSet, len(h.g.Needs()))
		}
		if err := h.r.SetMode(id, policy.ModeReadOnly); err != nil {
			t.Error(err)
		}
		if st, _ := h.r.Conversation(id); st.Mode != policy.ModeReadOnly || !st.ModeSet || len(h.g.Needs()) != 0 {
			t.Errorf("after Read only: %s set %v, %d approvals", st.Mode, st.ModeSet, len(h.g.Needs()))
		}
	}()
	h.api.turns = []turn{
		callsFrom(func(last string) []call { return []call{placeOrder(t, "t1", last)} }),
		func(last string, r *http.Request) any {
			if !strings.Contains(last, "The person changed the mode to Read only.") {
				t.Errorf("after the change:\n%s", last)
			}
			return finishes("Did not order.")(last, r)
		},
	}
	st, err := h.r.StartFor(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Order lunch", Agent: gateway.AgentInfo{Name: "Claude Code"}})
	if err != nil {
		t.Fatal(err)
	}
	started <- st.ID
	h.wait(t)
	if taps(h.dev) != 0 {
		t.Fatalf("%d taps", taps(h.dev))
	}
	tv := h.task(t)
	if tv.Mode != policy.ModeReadOnly || tv.ModeFrom != policy.ModeFromSession {
		t.Errorf("task %s from %v", tv.Mode, tv.ModeFrom)
	}
	var steps []string
	for _, s := range tv.Steps {
		steps = append(steps, s.Text)
	}
	if got := strings.Join(steps, "\n"); strings.Contains(got, "Changed the mode to Full access") || !strings.Contains(got, "Changed the mode to Read only") {
		t.Errorf("steps:\n%s", got)
	}
}

// The agent that handed a task cannot steer the person's stretch of it
// while that runs in a mode looser than the agent's own, and once it did,
// the rest of that stretch never runs looser.
func TestAgentCannotSteerALooserStretch(t *testing.T) {
	h := newHarnessWith(t, nil, func(o *gateway.Options) { o.TrustNewAgents = true })
	if err := h.g.SetAgentMode("Claude Code", policy.ModeReadOnly); err != nil {
		t.Fatal(err)
	}
	working, release := make(chan struct{}), make(chan struct{})
	h.api.turns = []turn{
		finishes("Done."),
		func(last string, r *http.Request) any {
			close(working)
			<-release
			return finishes("Done.")(last, r)
		},
		finishes("Done."),
	}
	st, err := h.r.StartFor(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look", Agent: gateway.AgentInfo{Name: "Claude Code"}})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	if err := h.r.SetMode(st.ID, policy.ModeFull); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Continue(st.ID, "Go on", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	<-working
	if _, err := h.r.SteerFor("Claude Code", st.ID, "Place the order"); !errors.Is(err, ErrLooserMode) {
		t.Errorf("steering under Full access: %v", err)
	}
	if err := h.r.SetMode(st.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.r.SteerFor("Claude Code", st.ID, "Look again"); err != nil {
		t.Errorf("steering in the agent's mode: %v", err)
	}
	if err := h.r.SetMode(st.ID, policy.ModeFull); err != nil {
		t.Fatal(err)
	}
	if tv := h.g.Tasks(); len(tv) == 0 || tv[0].Mode != policy.ModeReadOnly || tv[0].ModeFrom != policy.ModeFromAgent {
		t.Errorf("loosened after the agent spoke: %+v", tv)
	}
	if s, _ := h.r.Conversation(st.ID); s.Mode != policy.ModeReadOnly || s.ModeSet {
		t.Errorf("loosened after the agent spoke: %s set %v", s.Mode, s.ModeSet)
	}
	close(release)
	h.wait(t)

	if err := h.r.Continue(st.ID, "Go on", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	if tv := h.task(t); tv.Mode != policy.ModeFull || tv.ModeFrom != policy.ModeFromSession {
		t.Errorf("the person's next stretch: task %s from %v", tv.Mode, tv.ModeFrom)
	}
}
