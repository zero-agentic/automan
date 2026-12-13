package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zero-agentic/automan/internal/gateway"
)

// render turns a gateway result into an MCP tool result. The text is for
// models: the first line is the status (or "error: <code>") with
// "key: value" details separated by " · ", then the message, then the screen
// in full or the lines that changed.
func render(res *gateway.Result) *sdk.CallToolResult {
	var b strings.Builder
	writeResult(&b, res, "")
	out := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: strings.TrimRight(b.String(), "\n")}},
		IsError: res.IsError()}
	if res.Screenshot != nil {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, res.Screenshot, &jpeg.Options{Quality: 80}); err == nil {
			out.Content = append(out.Content, &sdk.ImageContent{Data: buf.Bytes(), MIMEType: "image/jpeg"})
		}
	}
	if res.Kept != nil {
		out.Meta = keptMeta(res)
	}
	return out
}

// MetaKey is the key under the result's _meta that holds what Automan's own
// agent keeps of a call (KeptMeta): its in-memory session gets it, no other
// session does, but for a phone_batch's step outcomes (KeptMeta.Steps),
// which every session gets.
const MetaKey = "automan"

// KeptMeta is the value under MetaKey: the result's text as the transcript
// may keep it (gateway.Result.Kept), whether the call's arguments are secret
// (they carry text typed into a password or code field, or a key of a
// passcode keypad) and, for phone_batch, which of its steps are, by index in
// the call's steps; and whether the person approved it. Steps is a
// phone_batch's outcome of each step that ran, in order.
type KeptMeta struct {
	Kept        string          `json:"kept,omitempty"`
	Secret      bool            `json:"secret,omitempty"`
	SecretSteps []int           `json:"secret_steps,omitempty"`
	Approved    bool            `json:"approved,omitempty"`
	Steps       []BatchStepMeta `json:"steps,omitempty"`
}

// BatchStepMeta is a phone_batch step's outcome, so that a caller can tell
// where a batch stopped and why without reading its text: its status, or
// its error's code, the approval_id it waits on, how it ended
// (gateway.Result.Outcome: done, skipped, missed, unchanged, cut, pending
// or failed), and, for a step that stopped the batch (missed, unchanged,
// failed), its message.
type BatchStepMeta struct {
	Status     string `json:"status,omitempty"`
	Error      string `json:"error,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	Outcome    string `json:"outcome"`
	Message    string `json:"message,omitempty"`
}

// renderBatch is render for phone_batch: its _meta also holds the outcome
// of each step that ran (KeptMeta.Steps).
func renderBatch(res *gateway.Result) *sdk.CallToolResult {
	out := render(res)
	if len(res.Steps) == 0 {
		return out
	}
	m, _ := out.Meta[MetaKey].(KeptMeta)
	for _, st := range res.Steps {
		sm := BatchStepMeta{Status: string(st.Status), Error: string(st.Error), ApprovalID: st.ApprovalID, Outcome: st.Outcome()}
		switch sm.Outcome {
		case "missed", "unchanged", "failed":
			sm.Message = st.Message
		}
		m.Steps = append(m.Steps, sm)
	}
	if out.Meta == nil {
		out.Meta = sdk.Meta{}
	}
	out.Meta[MetaKey] = m
	return out
}

// MaybeSecretSteps are the steps of a phone_batch's arguments that may carry
// a secret when the gateway could not say which (a result without a kept
// form): every type step and every tap after one, as a passcode keypad is
// tapped. Steps are as the call's JSON decoded them.
func MaybeSecretSteps(steps []any) []int {
	var out []int
	typed := false
	for i, v := range steps {
		step, _ := v.(map[string]any)
		switch tool, _ := step["tool"].(string); strings.TrimPrefix(tool, "phone_") {
		case "type":
			out = append(out, i)
			typed = true
		case "tap":
			if typed {
				out = append(out, i)
			}
		}
	}
	return out
}

// firstText is the text of the first text content of res.
func firstText(res *sdk.CallToolResult) string {
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			return t.Text
		}
	}
	return ""
}

// keepSafely makes every tool result of Automan's own agent's session carry
// a kept form (KeptMeta), so that the transcript never has to guess: a
// result the gateway made none for (the SDK's own errors, a call that ended
// before its screen was read) is kept as its status line alone ("error:
// internal" for an error), and is secret when the call may have typed.
func (s *Server) keepSafely(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		res, err := next(ctx, method, req)
		call, ok := req.(*sdk.CallToolRequest)
		out, isResult := res.(*sdk.CallToolResult)
		if err != nil || !ok || !isResult || out == nil {
			return res, err
		}
		if _, kept := out.Meta[MetaKey]; kept {
			return res, err
		}
		s.mu.Lock()
		_, builtin := s.builtin[call.Session]
		s.mu.Unlock()
		if !builtin {
			return res, err
		}
		m := KeptMeta{}
		switch {
		case out.IsError:
			// The text of an error of the SDK's may quote what was sent.
			m.Kept = "error: internal"
		default:
			m.Kept, _, _ = strings.Cut(firstText(out), "\n")
		}
		switch call.Params.Name {
		case "phone_type":
			m.Secret = true
		case "phone_batch":
			var in struct {
				Steps []any `json:"steps"`
			}
			if json.Unmarshal(call.Params.Arguments, &in) == nil {
				m.SecretSteps = MaybeSecretSteps(in.Steps)
			}
		}
		if out.Meta == nil {
			out.Meta = sdk.Meta{}
		}
		out.Meta[MetaKey] = m
		return res, err
	}
}

func keptMeta(res *gateway.Result) sdk.Meta {
	var b strings.Builder
	writeResult(&b, res.Kept, "")
	m := KeptMeta{Kept: strings.TrimRight(b.String(), "\n"), Secret: res.Secret, SecretSteps: res.SecretSteps, Approved: res.Approved}
	return sdk.Meta{MetaKey: m}
}

// StatusLine is the first line of a result.
func StatusLine(res *gateway.Result) string {
	var parts []string
	if res.IsError() {
		parts = append(parts, "error: "+string(res.Error))
	} else {
		parts = append(parts, string(res.Status))
	}
	if res.Skipped {
		parts = append(parts, "skipped")
	}
	if res.DeviceName != "" && !res.IsError() {
		parts = append(parts, res.DeviceName)
	}
	if res.ApprovalID != "" {
		parts = append(parts, "approval_id: "+res.ApprovalID)
	}
	if res.Rule != "" {
		parts = append(parts, "rule: "+res.Rule)
	}
	if res.Decision != "" {
		parts = append(parts, "decision: "+res.Decision)
	}
	if res.Settle != "" {
		parts = append(parts, "settle: "+res.Settle)
	}
	if res.Matched != nil {
		parts = append(parts, fmt.Sprintf("matched: %v", *res.Matched))
	}
	if res.Holder != "" {
		parts = append(parts, "holder: "+res.Holder)
	}
	if res.Setup != "" {
		parts = append(parts, "setup: "+res.Setup)
	}
	if res.Scan != nil {
		parts = append(parts, fmt.Sprintf("pages: %d", res.Scan.Pages))
		parts = append(parts, "stop: "+res.Scan.Stop)
		parts = append(parts, fmt.Sprintf("complete: %v", res.Scan.Complete))
		if res.Scan.Truncated {
			parts = append(parts, "partial: true")
		}
	}
	if !res.Full && res.Screen != nil && len(res.Diff) == 0 && len(res.Steps) == 0 && !res.Early {
		// After a read that settle_ms made early, the action may not have
		// shown yet: "no change" could make the agent repeat it.
		parts = append(parts, "no change")
	}
	return strings.Join(parts, " · ")
}

func writeResult(b *strings.Builder, res *gateway.Result, indent string) {
	line := func(s string) {
		for _, l := range strings.Split(s, "\n") {
			b.WriteString(indent)
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	line(StatusLine(res))
	if res.Note != "" {
		line(fmt.Sprintf("note: %q", res.Note))
	}
	if res.Message != "" {
		line(res.Message)
	}
	if res.Log != "" {
		line(res.Log)
	}
	if res.Task != "" {
		line("device: " + res.Device)
	}
	for _, f := range res.Saved {
		line(fmt.Sprintf("saved: %s · %s", f.Path, gateway.SizeText(f.Size)))
	}
	for i, st := range res.Steps {
		b.WriteString(indent)
		fmt.Fprintf(b, "step %d: ", i+1)
		var sb strings.Builder
		writeResult(&sb, st, "")
		text := strings.TrimRight(sb.String(), "\n")
		first, rest, _ := strings.Cut(text, "\n")
		b.WriteString(first)
		b.WriteByte('\n')
		if rest != "" {
			line(indentLines(rest, "  "))
		}
	}
	if len(res.Steps) > 0 {
		return
	}
	if res.Folder != "" {
		line("folder: " + res.Folder)
		for _, f := range res.Files {
			line(fmt.Sprintf("%s · %s · %s · %s", f.Path, gateway.SizeText(f.Size), f.ModTime.Format("2006-01-02 15:04"), f.Where))
		}
	}
	if a := res.About; a != nil {
		aboutLines(a, line)
	}
	for _, sw := range res.Switches {
		switch {
		case sw.Unsupported != "":
			line(sw.Name + ": unsupported · " + sw.Unsupported)
		case sw.Changed:
			line(sw.Name + ": " + switchValue(sw.Value) + " (was " + switchValue(sw.Was) + ")")
		default:
			line(sw.Name + ": " + switchValue(sw.Value))
		}
	}
	if len(res.Apps) > 0 {
		for _, a := range res.Apps {
			l := a.Name
			if len(a.Aliases) > 0 {
				l += " · " + strings.Join(a.Aliases, " · ")
			}
			l += " (" + a.ID + ")"
			if a.System {
				l += " · system"
			}
			if a.CloneOf != nil {
				l += " · clone of " + a.CloneOf.Name
			}
			line(l)
		}
	}
	if res.Scan != nil {
		for _, page := range res.Scan.Sections {
			line(fmt.Sprintf("screen %d", page.Number))
			for _, content := range page.Lines {
				line("- " + content)
			}
		}
		if res.Scan.Continuation != "" {
			line("continuation: " + res.Scan.Continuation)
		}
	}
	switch {
	case res.Screen == nil:
	case res.Full:
		line(res.Screen.Render())
	case len(res.Diff) > 0:
		line(strings.Join(res.Diff, "\n"))
	}
}

// aboutLines are the phone in a phone_device read: "phone: Pixel 8 ·
// Android 16", "battery: 64%, charging", "storage: 87.7 GB free of 128 GB".
func aboutLines(a *gateway.PhoneAbout, line func(string)) {
	var parts []string
	for _, s := range []string{a.Model, a.OS} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) > 0 {
		line("phone: " + strings.Join(parts, " · "))
	}
	if b := a.Battery; b != nil {
		s := fmt.Sprintf("%d%%", b.Level)
		switch {
		case b.Charging:
			s += ", charging"
		case b.Full && b.Plugged:
			s += ", full, plugged in"
		case b.Plugged:
			s += ", plugged in, not charging"
		}
		if b.TempC > 0 {
			s += fmt.Sprintf(", %.0f °C", b.TempC)
		}
		line("battery: " + s)
	}
	if st := a.Storage; st != nil {
		line(fmt.Sprintf("storage: %s free of %s", gateway.StorageText(st.Free), gateway.StorageText(st.Total)))
	}
}

// switchValue is a switch's value in a phone_device result: none for no
// simulated location.
func switchValue(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

func indentLines(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}
