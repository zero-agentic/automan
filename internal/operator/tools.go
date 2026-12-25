package operator

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/tools"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
)

// forbidden reports whether Automan never gives a tool of the MCP server to
// the model, whatever a definition says: phone_connect and phone_release,
// which the runner calls itself, and the phone_task_ tools, since Automan's
// own agent hands no task to itself.
func forbidden(name string) bool {
	return name == "phone_connect" || name == "phone_release" || strings.HasPrefix(name, "phone_task_") || strings.HasPrefix(name, "phone_rpa_")
}

// waits are the tools that wait for the person: their time does not count
// against Config.MaxTime.
var waits = map[string]bool{"phone_handoff": true, "phone_request_approval": true}

// freeTool reports whether a tool is one of Automan's own that are no
// steps: remember, skill and finish.
func freeTool(name string) bool {
	return name == rememberName || name == skillName || name == finishName
}

// toolNames are the tools the extensions register: the phone's (the MCP
// server's), Automan's own, pi's file tools, the datasets', the subagent's
// and the jobs'.
func toolNames() []string {
	return slices.Concat(mcp.ToolNames(), []string{rememberName, skillName, finishName}, tools.ToolNames, datasetToolNames, subagentToolNames,
		jobToolNames)
}

// phoneTool reports whether a tool is the phone's: one of the MCP server's.
func phoneTool(name string) bool { return slices.Contains(mcp.ToolNames(), name) }

// finishText is the answer to a finish call: the outcome it gave ends the
// task unless something follows it.
const finishText = "settled\nThe task ends with this outcome."

// fail is a tool's error result, in the form the operators' tools use.
func fail(code, message string) agent.AgentToolResult {
	return answerOf("error: " + code + "\n" + message)
}

// answerOf is a result of text, an error when the text says so.
func answerOf(text string) agent.AgentToolResult {
	r := agent.TextResult(text)
	r.IsError = strings.HasPrefix(text, "error: ")
	return r
}

func argString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func argStrings(m map[string]any, key string) []string {
	var out []string
	list, _ := m[key].([]any)
	for _, v := range list {
		if s, _ := v.(string); strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

// argInt is a number argument, def when it is not there.
func argInt(m map[string]any, key string, def int) int {
	switch n := m[key].(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return def
}

// finished is what the model's finish call said: how the task ended.
type finished struct {
	end     runtime.End
	summary string
}

// phone calls the phone's tool name. A call that met the phone offline
// waits for it, and says how that went (waitBack).
func (s *stretch) phone(name string) func(context.Context, map[string]any) (agent.AgentToolResult, error) {
	return func(ctx context.Context, args map[string]any) (agent.AgentToolResult, error) {
		res := s.ru.call(ctx, s.cs, name, args)
		if res.status == string(gateway.ErrDeviceOffline) {
			s.dropped = true
			res = res.with(s.ru.waitBack(ctx))
		}
		r := agent.TextResult(res.text, res.images...)
		r.IsError, r.Details = res.isError, res
		return r, nil
	}
}

// remember suggests a note.
func (s *stretch) remember(_ context.Context, args map[string]any) (agent.AgentToolResult, error) {
	return answerOf(s.ru.remember(args)), nil
}

// skill reads a skill.
func (s *stretch) skill(_ context.Context, args map[string]any) (agent.AgentToolResult, error) {
	return answerOf(s.ru.skill(args)), nil
}

// finishDetails are what a finish call said: the task's outcome, its
// summary, whether a schedule's condition was met, and a row's values. The
// finish extension settles them when the Run ends.
type finishDetails struct {
	Outcome runtime.End
	Summary string
	Met     *bool
	Values  map[string]Value
}

// finish gives the model's own outcome and summary, which settle the task
// if it stands when the Run ends.
func (s *stretch) finish(ctx context.Context, args map[string]any) (agent.AgentToolResult, error) {
	ru := s.ru
	outcome, _ := args["outcome"].(string)
	summary, _ := args["summary"].(string)
	d := finishDetails{Outcome: runtime.Failed, Summary: strings.TrimSpace(summary)}
	if strings.EqualFold(strings.TrimSpace(outcome), "done") {
		d.Outcome = runtime.Done
	}
	if d.Outcome == runtime.Done {
		if why := s.verifyFinishChecks(ctx); why != "" {
			return answerOf("error: verify_failed\n" + why), nil
		}
	}
	values, why := ru.outputs(args)
	if why != "" {
		return answerOf("error: invalid_argument\n" + why), nil
	}
	d.Values = values
	if sch := ru.status().Scheduled; sch != nil && sch.Condition != "" {
		met, _ := args[conditionMet].(bool)
		d.Met = &met
	}
	res := agent.TextResult(finishText)
	res.Details, res.Terminate = d, true
	return res, nil
}

// settle ends the task as the finish that stands said: its values and
// whether the condition was met, and the app's data cleared after a row.
// The phone is released when the session settles (phoneExtension).
func (s *stretch) settle(ctx context.Context, d finishDetails) {
	ru := s.ru
	if d.Values != nil {
		ru.update(func(st *runtime.Status[taskState]) { st.App.Values = d.Values })
	}
	if d.Met != nil {
		ru.update(func(st *runtime.Status[taskState]) { st.Met = d.Met })
	}
	if ctx.Err() == nil {
		ru.clearAfter(s.cs)
	}
	s.finished = &finished{end: d.Outcome, summary: d.Summary}
}

// release lets go of the phone with the settled outcome. A task the person
// stopped meanwhile ends as stopped; one a limit ended after the finish
// that stood ends as the finish said.
func (s *stretch) release(ctx context.Context) {
	f := s.finished
	if f == nil {
		return
	}
	if _, limited := errors.AsType[runtime.EndCause](context.Cause(ctx)); ctx.Err() != nil && !limited {
		s.finished = nil
		return
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if res := s.ru.call(cctx, s.cs, "phone_release", map[string]any{"outcome": string(f.end), "summary": f.summary}); res.status == "stopped" {
		s.finished = nil
	}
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

// MarshalJSON is what the conversation keeps of the result's details: that
// the person approved the call.
func (p phoneResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(approvalMark{Approved: p.kept != nil && p.kept.Approved})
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

// with is p with a line after its text, in what the transcript keeps too.
func (p phoneResult) with(line string) phoneResult {
	p.text += "\n" + line
	if p.kept != nil {
		k := *p.kept
		k.Kept += "\n" + line
		p.kept = &k
	}
	return p
}

// denial is what an approval_denied result says, with the person's note
// after it, which has a line of its own before the message.
func (p phoneResult) denial() string {
	_, rest, _ := strings.Cut(p.text, "\n")
	note, msg, ok := strings.Cut(rest, "\n")
	if !ok || !strings.HasPrefix(note, "note: ") {
		return p.message()
	}
	msg, _, _ = strings.Cut(msg, "\n")
	return msg + " (" + note + ")"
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

// waitBack waits for the task's phone, which was offline when a call came,
// and says how that went. A phone on Wi-Fi drops off for a moment, and the
// model cannot wait by itself. The wait counts towards the limit of time.
func (ru *run) waitBack(ctx context.Context) string {
	back, step := ru.r.opt.Server.WaitBack(ctx, ru.req.Device)
	switch {
	case back:
		return "Automan waited, and the phone is back. Look at the screen, then go on."
	case step:
		return "Automan waited, and the phone is connected again, but waits for the person to do a step first. Look at the screen: the result says which step. Then ask for it with phone_handoff."
	}
	return "Automan waited, but the phone did not come back. End the task with finish: say what you did and that the phone went offline."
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
