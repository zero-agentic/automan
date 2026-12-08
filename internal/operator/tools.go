package operator

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/mcp"
)

// forbidden reports whether Automan never gives a tool of the MCP server to
// the model, whatever a definition says: phone_connect and phone_release,
// which the runner calls itself, and the phone_task_ tools, since Automan's
// own agent hands no task to itself.
func forbidden(name string) bool {
	return name == "phone_connect" || name == "phone_release" || strings.HasPrefix(name, "phone_task_")
}

// waits are the tools that wait for the person: their time does not count
// against Config.MaxTime.
var waits = map[string]bool{"phone_handoff": true, "phone_request_approval": true}

// finishNotRun is the answer to a finish call that never ran, because a
// call before it ended the task: it ended here.
const finishNotRun = "settled\nThe task ended here."

// finished is what the model's finish call said: how the task ended.
type finished struct {
	end     runtime.End
	summary string
}

// tools makes the agent's tools of specs: the phone's over the stretch's
// MCP session, remember, skill and finish. Every one is Sequential: the
// calls of a turn run in the model's order, so that a suggestion or a finish
// after a tap sees what the tap did, and finish ends the task before the
// calls after it.
func (s *stretch) tools(specs []ai.Tool) []agent.Tool {
	out := make([]agent.Tool, len(specs))
	for i, spec := range specs {
		switch spec.Name {
		case finishName:
			// Not a step, and the last word of the task.
			out[i] = agent.Tool{Spec: spec, Sequential: true, Free: true, NotRun: finishNotRun, Run: s.finish}
		case rememberName:
			// Not a step: it changes nothing on the phone.
			out[i] = agent.Tool{Spec: spec, Sequential: true, Free: true, Run: s.remember}
		case skillName:
			// Not a step either: it only reads.
			out[i] = agent.Tool{Spec: spec, Sequential: true, Free: true, Run: s.skill}
		default:
			out[i] = agent.Tool{Spec: spec, Sequential: true, Run: s.phone}
		}
	}
	return out
}

// phone calls a tool of the phone.
func (s *stretch) phone(ctx context.Context, c ai.ToolCall) (agent.Result, error) {
	res := s.ru.call(ctx, s.cs, c.Name, c.Arguments)
	return agent.Result{Text: res.text, Images: res.images, IsError: res.isError, Waited: res.waited,
		// The person stopped the task: nothing more is done.
		Terminate: res.status == "stopped", Details: res}, nil
}

// remember suggests a note.
func (s *stretch) remember(_ context.Context, c ai.ToolCall) (agent.Result, error) {
	r := s.ru.remember(c)
	return agent.Result{Text: r, IsError: strings.HasPrefix(r, "error: ")}, nil
}

// skill reads a skill.
func (s *stretch) skill(_ context.Context, c ai.ToolCall) (agent.Result, error) {
	r := s.ru.skill(c)
	return agent.Result{Text: r, IsError: strings.HasPrefix(r, "error: ")}, nil
}

// finish ends the task with the model's own outcome and summary.
func (s *stretch) finish(ctx context.Context, c ai.ToolCall) (agent.Result, error) {
	ru := s.ru
	outcome, _ := c.Arguments["outcome"].(string)
	summary, _ := c.Arguments["summary"].(string)
	summary = ru.scrub(strings.TrimSpace(summary))
	end := runtime.Failed
	if strings.EqualFold(strings.TrimSpace(outcome), "done") {
		end = runtime.Done
	}
	values, why := ru.outputs(c.Arguments)
	if why != "" {
		return agent.Result{Text: "error: invalid_argument\n" + why, IsError: true}, nil
	}
	if values != nil {
		ru.update(func(st *runtime.Status[taskState]) { st.App.Values = values })
	}
	if sch := ru.status().Scheduled; sch != nil && sch.Condition != "" {
		met, _ := c.Arguments[conditionMet].(bool)
		ru.update(func(st *runtime.Status[taskState]) { st.Met = &met })
	}
	if ctx.Err() == nil {
		ru.clearAfter(s.cs)
	}
	res := ru.call(ctx, s.cs, "phone_release", map[string]any{"outcome": string(end), "summary": summary})
	if ctx.Err() == nil && res.status != "stopped" {
		s.finished = &finished{end: end, summary: summary}
	}
	return agent.Result{Terminate: true}, nil
}

// after adds what follows a result that shows an app: its guide, and the
// person's notes about it, each once a task. They are Automan's own text
// after the results, not a tool's result, so they stay when old results
// are cleared.
func (s *stretch) after(_ context.Context, c ai.ToolCall, r *agent.Result) []agent.Message {
	// What a skill says is not the screen.
	if c.Name == rememberName || c.Name == skillName {
		return nil
	}
	if g := s.ru.guideFor(r.Text); g != "" {
		return []agent.Message{{Kind: kindGuide, Message: ai.UserText(g)}}
	}
	return nil
}

// phoneResult is a tool's result as the model gets it, with its status.
type phoneResult struct {
	text       string
	images     []ai.ImageContent
	isError    bool
	status     string // settled, approval_pending, …, or the error's code
	approvalID string
	// waited is how long the call waited for the person.
	waited time.Duration
	// kept is what Automan's own session says of the result for the
	// transcript (mcp.KeptMeta); nil when it said nothing.
	kept *mcp.KeptMeta
}

// message is what a result says after its status line.
func (p phoneResult) message() string {
	_, rest, _ := strings.Cut(p.text, "\n")
	if rest = strings.TrimSpace(rest); rest != "" {
		line, _, _ := strings.Cut(rest, "\n")
		return line
	}
	return p.status
}

// call calls a tool, waiting on by itself while the person decides on an
// approval or a handoff: the result's approval_id goes back with the same
// call, as the server's instructions tell agents. phone_batch is left to
// the model, whose approval_id goes in the batch's step.
func (ru *run) call(ctx context.Context, cs *sdk.ClientSession, name string, args map[string]any) (out phoneResult) {
	start := time.Now()
	waited := waits[name]
	if waited {
		ru.waiting(waitOf(name))
	}
	defer func() {
		if waited {
			out.waited = time.Since(start)
			d := out.waited
			ru.update(func(st *runtime.Status[taskState]) { st.Waited += d })
			ru.waiting("")
		}
	}()
	for {
		res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			return phoneResult{text: "error: internal\n" + err.Error(), isError: true, status: "internal"}
		}
		p := parse(res)
		if p.status != "approval_pending" {
			return p
		}
		if !waited {
			ru.waiting(WaitApproval)
		}
		waited = true
		if p.approvalID == "" || name == "phone_batch" {
			return p
		}
		a := make(map[string]any, len(args)+1)
		for k, v := range args {
			a[k] = v
		}
		a["approval_id"] = p.approvalID
		args = a
	}
}

// keptOf is the result's _meta under mcp.MetaKey, nil when it has none.
func keptOf(res *sdk.CallToolResult) *mcp.KeptMeta {
	v, ok := res.Meta[mcp.MetaKey]
	if !ok {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var k mcp.KeptMeta
	if json.Unmarshal(b, &k) != nil {
		return nil
	}
	return &k
}

func parse(res *sdk.CallToolResult) phoneResult {
	var p phoneResult
	var texts []string
	for _, c := range res.Content {
		switch c := c.(type) {
		case *sdk.TextContent:
			texts = append(texts, c.Text)
		case *sdk.ImageContent:
			p.images = append(p.images, ai.ImageContent{Data: c.Data, MimeType: c.MIMEType})
		}
	}
	p.text = strings.Join(texts, "\n")
	p.kept = keptOf(res)
	p.isError = res.IsError
	first, _, _ := strings.Cut(p.text, "\n")
	parts := strings.Split(first, " · ")
	p.status = strings.TrimSpace(parts[0])
	if code, ok := strings.CutPrefix(p.status, "error: "); ok {
		p.status, p.isError = code, true
	}
	for _, part := range parts[1:] {
		if id, ok := strings.CutPrefix(part, "approval_id: "); ok {
			p.approvalID = strings.TrimSpace(id)
		}
	}
	return p
}
