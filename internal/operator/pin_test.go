package operator

import (
	"net/http"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/gateway"
)

// reopened is the status of the conversation id as a Runner made over the
// same folders reads it back.
func reopened(t *testing.T, data, dir, id string) Status {
	t.Helper()
	h := restartHarness(t, data, dir)
	h.r.Open(id)
	var st Status
	eventually(t, "the conversation opens", func() bool { var ok bool; st, ok = h.r.Conversation(id); return ok })
	return st
}

// comparable is st without what the file does not keep as the live
// conversation has it: its log of steps, its version and waits, the times of
// its stretches (the file has when each entry was written), its steps (the
// file counts results), and the definition and notes of its config.
func comparable(st Status) Status {
	st.Log, st.LogFirst, st.Version, st.Waited = nil, 0, 0, 0
	st.Ended, st.Resumed, st.Worked, st.Steps = time.Time{}, time.Time{}, 0, 0
	st.Started = st.Started.Round(0).UTC()
	st.Config.Agent, st.Config.NoMemory = "", false
	for i := range st.Switches {
		st.Switches[i].At = st.Switches[i].At.Round(0).UTC()
	}
	for i, s := range st.Stretches {
		s.Started, s.Ended, s.Steps = time.Time{}, time.Time{}, 0
		st.Stretches[i] = s
	}
	for _, ms := range [][]runtime.Message{st.Steering, st.FollowUp, st.Returned} {
		for i := range ms {
			ms[i].At = ms[i].At.Round(0).UTC()
		}
	}
	return st
}

// A conversation read back after a restart has the status it had when it
// ended: its model and switches, stretches, counts, ends and the messages
// that wait.
func TestStatusAfterARestart(t *testing.T) {
	kimi := ai.Model{Provider: providers.CustomOpenAI, API: ai.APIOpenAICompletions, ID: "kimi-k2"}
	for name, run := range map[string]func(t *testing.T, h *harness) string{
		"person": func(t *testing.T, h *harness) string {
			h.keys[providers.OpenAI] = "sk-kimi"
			kimi.BaseURL = ai.AnthropicURL + "/v1"
			h.api.turns = []turn{
				then(func() {
					id := convID(t, h.r, "pixel")
					h.r.Steer(id, "Use the blue one", nil, Extra{})
					h.r.Steer(id, "Not this", nil, Extra{})
					h.r.ClearQueue(id)
					h.r.Steer(id, "Use the red one", nil, Extra{})
					if err := h.r.SetModel(id, kimi); err != nil {
						t.Error(err)
					}
				}, calls(tool("t1", "phone_launch", map[string]any{"app": "Dinely"}))),
				func(string, *http.Request) any {
					return chatCall("c2", finishName, `{"outcome":"done","summary":"Opened Dinely."}`)
				},
			}
			st := h.run(t, Config{Provider: providers.Anthropic}, "Open Dinely")
			// The message that comes with finish is read in the same Run,
			// which finishes again.
			h.api.turns = []turn{
				then(func() { h.r.Steer(st.ID, "Waiting for you", nil, Extra{}) },
					func(string, *http.Request) any {
						return chatCall("c3", finishName, `{"outcome":"failed","summary":"No drinks."}`)
					}),
				func(string, *http.Request) any {
					return chatCall("c4", finishName, `{"outcome":"failed","summary":"No drinks."}`)
				},
			}
			if err := h.r.Continue(st.ID, "And order a drink", []string{"Opened Dinely."}, Extra{}); err != nil {
				t.Fatal(err)
			}
			h.wait(t)
			return st.ID
		},
		"scheduled": func(t *testing.T, h *harness) string {
			h.api.turns = []turn{func(string, *http.Request) any {
				return message("tool_use", 100, use("f", finishName, map[string]any{"outcome": "done", "summary": "It is 8.", conditionMet: true}))
			}}
			id, err := h.r.StartScheduled(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Check the price"}, Scheduled{Unattended: true, Condition: "it is under 10"})
			if err != nil {
				t.Fatal(err)
			}
			h.wait(t)
			return id
		},
		"handed": func(t *testing.T, h *harness) string {
			h.api.turns = []turn{calls(tool("t1", "phone_observe", map[string]any{})), finishes("Looked.")}
			st, err := h.r.StartFor(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Look", Apps: []string{"Dinely"}, ReadOnly: true, Agent: gateway.AgentInfo{Name: "Claude Code"}})
			if err != nil {
				t.Fatal(err)
			}
			eventually(t, "the approval", func() bool { return len(h.g.Needs()) == 1 })
			h.g.Decide(h.g.Needs()[0].ID, gateway.AllowOnce, "")
			h.wait(t)
			if s, _ := h.r.Conversation(st.ID); !s.ReadOnly {
				t.Error("a read-only task's status is not read-only")
			}
			return st.ID
		},
		"limit": func(t *testing.T, h *harness) string {
			h.api.turns = []turn{calls(tool("t1", "phone_observe", map[string]any{})), calls(tool("t2", "phone_observe", map[string]any{}))}
			id, err := h.r.Start(Config{Provider: providers.Anthropic, MaxSteps: 1}, Request{Device: "pixel", Task: "Look"})
			if err != nil {
				t.Fatal(err)
			}
			h.wait(t)
			return id
		},
	} {
		t.Run(name, func(t *testing.T) {
			data, dir := t.TempDir(), t.TempDir()
			h := restartHarness(t, data, dir)
			id := run(t, h)
			live, _ := h.r.Conversation(id)
			h.r.Close()
			got := reopened(t, data, dir, id)
			if want := comparable(live); !reflect.DeepEqual(comparable(got), want) {
				t.Errorf("read back:\n%+v\nlive:\n%+v", comparable(got), want)
			}
		})
	}
}

// The texts of the errors people see, which the phones' cores send as they
// are.
func TestErrorTexts(t *testing.T) {
	for err, want := range map[error]string{
		ErrNoTask:           "harness: no task",
		ErrNoModel:          "harness: no model",
		ErrBusy:             "harness: Automan is already doing a task on this phone",
		ErrClosed:           "harness: closed",
		ErrNotFound:         "harness: no such task",
		ErrNotLoaded:        "harness: the conversation is not open",
		ErrEmpty:            "harness: empty message",
		ErrNotRunning:       "harness: the task is not running",
		ErrCannotContinue:   "harness: this task cannot be continued",
		ErrNoKey:            "harness: the model's provider has no API key",
		ErrStoppedByPerson:  "harness: the person stopped this task",
		ErrAgentNotApproved: "harness: the person does not approve this agent",
	} {
		if err.Error() != want {
			t.Errorf("%q, want %q", err.Error(), want)
		}
	}
}

// Each message the person sends or takes back, and each continue, is in the
// transcript before Notify tells the window: the messages the status shows
// queued wait in the file, as they read there, and the file has each
// stretch the status shows.
func TestOnDiskBeforeNotify(t *testing.T) {
	dir := t.TempDir()
	var checking atomic.Bool
	var mu sync.Mutex
	var problems []string
	var h *harness
	check := func() {
		if !checking.Load() {
			return
		}
		id, _ := h.r.Latest("pixel")
		st, ok := h.r.Conversation(id)
		if !ok {
			return
		}
		b, err := session.List(dir, time.Time{})
		if err != nil || len(b) != 1 {
			return
		}
		o, err := session.ReadOutline(b[0].Path, providers.Normalize)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			problems = append(problems, err.Error())
			return
		}
		for _, p := range append(st.Steering, st.FollowUp...) {
			if !slices.ContainsFunc(o.Pending, func(m agent.Message) bool { return m.ID == p.ID && m.Text() == p.Text }) {
				problems = append(problems, "pending "+p.ID+" "+p.Text+" is not in the file")
			}
		}
		if len(o.Stretches) < len(st.Stretches) {
			problems = append(problems, "a stretch is not in the file")
		}
	}
	h = newHarnessWith(t, func(o *Options) {
		o.TranscriptDir = dir
		o.Notify = check
	})
	h.api.turns = []turn{
		then(func() {
			checking.Store(true)
			defer checking.Store(false)
			id := convID(t, h.r, "pixel")
			if _, err := h.r.Steer(id, "Use the blue one", nil, Extra{}); err != nil {
				t.Error(err)
			}
			h.r.FollowUp(id, "Not this", nil, Extra{})
			if got := h.r.ClearQueue(id); len(got) != 2 {
				t.Errorf("taken back %+v", got)
			}
			if _, err := h.r.Steer(id, "Use the red one", nil, Extra{}); err != nil {
				t.Error(err)
			}
		}, finishes("Done.")),
		// The message that came with finish is read in the same Run.
		finishes("Done."),
	}
	st := h.run(t, Config{Provider: providers.Anthropic}, "Pick a color")
	block := make(chan struct{})
	h.api.turns = []turn{then(func() { <-block }, finishes("Again."))}
	checking.Store(true)
	if err := h.r.Continue(st.ID, "Once more", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	checking.Store(false)
	close(block)
	h.wait(t)
	mu.Lock()
	defer mu.Unlock()
	if len(problems) > 0 {
		t.Fatal(problems)
	}
}
