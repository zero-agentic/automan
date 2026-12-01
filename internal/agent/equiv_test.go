package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
)

// refConv is conversation.send of internal/harness (conversation.go) as it
// was when the agent core was added, with the request's destination as a
// parameter instead of llm.Send. The agent core must send what it sends:
// that is what keeps the recorded requests of the harness (step 5) as they
// are. The package cannot import the harness, so the code is copied.
type refConv struct {
	model    llm.Model
	system   string
	tools    []llm.Tool
	msgs     []llm.Message
	noImages bool
	session  string
	pending  []llm.Image
	sendFn   func(llm.Request) (*llm.Turn, error)
}

func (c *refConv) send(key string, results []llm.Message, text string) (*llm.Turn, error) {
	c.msgs = append(c.msgs, results...)
	u := llm.Message{Role: llm.RoleUser, Text: text}
	if text != "" {
		u.Images, c.pending = c.pending, nil
	}
	c.msgs = append(c.msgs, u)
	llm.ClearOld(c.model, c.msgs, c.noImages)
	t, err := c.sendFn(llm.Request{Model: c.model, Key: key, System: c.system, Tools: c.tools,
		Messages: c.msgs, Session: c.session, NoImages: c.noImages})
	if t == nil {
		return nil, err
	}
	if t.Replace != nil {
		c.msgs, c.noImages = t.Replace, false
	}
	if t.Message.Role != "" {
		c.msgs = append(c.msgs, t.Message)
	}
	if t.NoImages {
		c.noImages = true
		llm.DropImages(c.msgs)
	}
	return t, err
}

// round is one turn of a scripted conversation: the calls the model makes
// and what comes of them.
type round struct {
	calls   []llm.Call
	results []Result
	// guides, per call, as Automan's own text after a result.
	guides []string
	// said is what the person writes while the turn is answered, with
	// pictures.
	said     string
	saidImgs []llm.Image
	noImages bool
	// failNext makes the request after this turn's results fail once.
	failNext bool
}

var errBoom = errors.New("boom")

// scen is a conversation of many rounds, big enough for the old results to
// be cleared.
type scen struct {
	rounds []round
	ag     *Agent
}

func scenario(n int) *scen {
	sc := &scen{}
	for i := range n {
		rd := round{}
		for j := range 1 + i%2 {
			id := fmt.Sprintf("r%dc%d", i, j)
			rd.calls = append(rd.calls, cl(id, "t"))
			r := Result{Text: fmt.Sprintf("result %s", id)}
			if i%3 == 0 {
				r.Text += strings.Repeat(".", 45_000)
			}
			if (i+j)%2 == 1 {
				r.Images = []llm.Image{png("shot " + id)}
			}
			if i == 4 && j == 0 {
				r.IsError = true
			}
			rd.results = append(rd.results, r)
			g := ""
			if j == 0 && i%2 == 0 {
				g = "guide " + id
			}
			rd.guides = append(rd.guides, g)
		}
		if i%4 == 1 {
			rd.said = fmt.Sprintf("said %d", i)
			if i%8 == 1 {
				rd.saidImgs = []llm.Image{png("said picture")}
			}
		}
		sc.rounds = append(sc.rounds, rd)
	}
	return sc
}

func (sc *scen) lookup(id string) (Result, string) {
	for _, rd := range sc.rounds {
		for j, c := range rd.calls {
			if c.ID == id {
				return rd.results[j], rd.guides[j]
			}
		}
	}
	return Result{Text: "unknown " + id}, ""
}

func (sc *scen) tool() Tool {
	return Tool{Spec: llm.Tool{Name: "t"}, Run: func(_ context.Context, c llm.Call) (Result, error) {
		r, _ := sc.lookup(c.ID)
		return r, nil
	}}
}

func (sc *scen) afterTool(_ context.Context, c llm.Call, _ *Result) []Message {
	if _, g := sc.lookup(c.ID); g != "" {
		return []Message{{Kind: KindGuide, Message: llm.Message{Text: g}}}
	}
	return nil
}

// steps are the model's answers: a turn for each round, a failure after
// those that say so, and a last word.
func (sc *scen) steps() []step {
	var out []step
	for _, rd := range sc.rounds {
		out = append(out, func(context.Context, llm.Request) (*llm.Turn, error) {
			if rd.said != "" && sc.ag != nil {
				sc.ag.Steer(Message{From: "me", Message: llm.Message{Text: rd.said, Images: rd.saidImgs}})
			}
			return &llm.Turn{Message: llm.Message{Role: llm.RoleAssistant, Text: "turn", Calls: rd.calls}, NoImages: rd.noImages}, nil
		})
		if rd.failNext {
			out = append(out, fail(errBoom))
		}
	}
	return append(out, say("end"))
}

func (sc *scen) config(model llm.Model) Config {
	return Config{Model: model, System: "sys", Session: "sess", Tools: []Tool{sc.tool()}, AfterTool: sc.afterTool,
		Key: func(context.Context) (string, error) { return "k", nil }}
}

// playAgent runs the scenario on the agent core.
func (sc *scen) playAgent(model llm.Model) []llm.Request {
	s := newScript(sc.steps()...)
	a := newAgent(s, sc.config(model))
	sc.ag = a
	end := a.Run(context.Background(), task("task"))
	for n := 0; end.Reason == Failed && n < 100; n++ {
		end = a.Run(context.Background())
	}
	return s.requests()
}

// playReference runs it on the conversation of the harness.
func (sc *scen) playReference(model llm.Model) []llm.Request {
	sc.ag = nil
	s := newScript(sc.steps()...)
	conv := &refConv{model: model, system: "sys", tools: []llm.Tool{{Name: "t"}}, session: "sess",
		sendFn: func(r llm.Request) (*llm.Turn, error) { return s.send(context.Background(), r) }}
	results, text := []llm.Message(nil), "task"
	for n := 0; n < 100; n++ {
		t, err := conv.send("k", results, text)
		if err != nil {
			results, text = nil, ""
			continue
		}
		if len(t.Message.Calls) == 0 {
			break
		}
		results, text = nil, ""
		var guides []string
		for _, c := range t.Message.Calls {
			r, g := sc.lookup(c.ID)
			results = append(results, llm.Message{Role: llm.RoleTool, CallID: c.ID, Text: r.Text, Images: r.Images, IsError: r.IsError})
			if g != "" {
				guides = append(guides, g)
			}
		}
		text = strings.Join(guides, "\n\n")
		for _, rd := range sc.rounds {
			if rd.calls[0].ID == t.Message.Calls[0].ID && rd.said != "" {
				if text != "" {
					text += "\n\n"
				}
				text += rd.said
				conv.pending = append(conv.pending, rd.saidImgs...)
			}
		}
	}
	return s.requests()
}

func TestRequestsEqualThoseOfTheHarnessConversation(t *testing.T) {
	models := map[string]llm.Model{
		"anthropic":            {Provider: llm.Anthropic, Name: "claude-opus-5-5"},
		"anthropic-compatible": {Provider: llm.Anthropic, BaseURL: "http://glm.test", Name: "glm-5"},
		"openai":               openAI,
	}
	for name, model := range models {
		for _, variant := range []string{"plain", "pictures refused", "a request fails"} {
			t.Run(name+"/"+variant, func(t *testing.T) {
				mk := func() *scen {
					sc := scenario(10)
					switch variant {
					case "pictures refused":
						sc.rounds[5].noImages = true
					case "a request fails":
						sc.rounds[2].failNext = true
						sc.rounds[7].failNext = true
					}
					return sc
				}
				got, want := mk().playAgent(model), mk().playReference(model)
				if len(got) != len(want) || len(got) < 11 {
					t.Fatalf("%d requests from the core, %d from the conversation", len(got), len(want))
				}
				for i := range want {
					if !reflect.DeepEqual(got[i], want[i]) {
						t.Fatalf("request %d differs:\n core %q\n conv %q", i, render(got[i].Messages), render(want[i].Messages))
					}
				}
				cleared := false
				for _, m := range got[len(got)-1].Messages {
					cleared = cleared || m.Cleared
				}
				if name != "anthropic" && !cleared {
					t.Error("the scenario never cleared anything")
				}
			})
		}
	}
}

// A conversation that moved to the Responses API: Replace is the same on
// both.
func TestReplaceEqualsThatOfTheHarnessConversation(t *testing.T) {
	answers := func() []step {
		return []step{
			fail(errBoom),
			func(context.Context, llm.Request) (*llm.Turn, error) {
				return &llm.Turn{Replace: []llm.Message{{Role: llm.RoleUser, Text: "merged"}}, Message: llm.Message{Role: llm.RoleAssistant, Text: "hi"}}, nil
			},
			say("end"),
		}
	}
	s := newScript(answers()...)
	a := newAgent(s, Config{Model: openAI, System: "sys", Session: "sess", Tools: []Tool{tool("t", nil)}})
	a.Run(context.Background(), Message{Kind: KindTask, Message: llm.Message{Text: "task"}})
	a.Run(context.Background(), Message{Kind: KindResume, Message: llm.Message{Text: "again"}})
	a.Run(context.Background(), Message{Kind: KindResume, Message: llm.Message{Text: "more"}})

	r := newScript(answers()...)
	conv := &refConv{model: openAI, system: "sys", tools: []llm.Tool{{Name: "t"}}, session: "sess",
		sendFn: func(req llm.Request) (*llm.Turn, error) { return r.send(context.Background(), req) }}
	conv.send("", nil, "task")
	conv.send("", nil, "again")
	conv.send("", nil, "more")
	if !reflect.DeepEqual(s.requests(), r.requests()) {
		t.Errorf("requests differ:\n core %+v\n conv %+v", s.requests(), r.requests())
	}
}
