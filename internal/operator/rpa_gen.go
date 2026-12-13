// Generating a flow with the model from a description or a recorded phone conversation.

package operator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/rpa/lint"
	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// FlowGenRequest describes how to synthesize a flow with the
// configured model: either from a natural-language description or by
// distilling a recorded single-device phone conversation. A flow from a
// conversation runs on its phone's platform; one from a description on
// the platform it names, or on any.
type FlowGenRequest struct {
	Description    string
	ConversationID string
}

// rpaGenHead and rpaGenTail are the generator's system prompt around its
// batch section (batchGuide).
const rpaGenHead = `You author deterministic Automan RPA flow YAML (version: 1).
Output ONLY raw valid YAML (no markdown fences, no commentary, no unknown keys).
Write every field as key: value and double-quote every string value.

Exact allowed schema:
version: 1
name: "<short human-readable title in the user's language>"
platform: "" | "ios" | "android"
transport: "" | "usb_only"   # set "usb_only" whenever VPN/proxy toggling is involved
guards:
  apps: ["<app name or bundle id>"]
  deny_labels: ["<forbidden button text>"]
  ask_labels: ["<ask-before-tap button text>"]
  deny_blind_tap: true
popups:
  - name: "<id>"
    when: { kind: text_shown, any: ["<popup text>"] }
    action: tap_label | handoff | fail_fast
    target: "<button label for tap_label>"
    reason: "<reason for fail_fast/handoff>"
preflight:
  on_dirty: run_teardown | fail
  checks:
    - { kind: transport_usb | app_installed | app_not_installed | app_foreground | text_shown | text_not_shown, app: "...", text: "...", any: [...] }
steps:
  - id: "<kebab-case-id>"
    title: "<concise step title>"
    kind: agent | batch | action | handoff
    sensitive: true | false
    max_steps: 10
    timeout: 90s
    guards: { apps: [...], deny_labels: [...], ask_labels: [...], deny_blind_tap: true }
    agent: { goal: "<clear instructions, with {{name}} for a value given at run time>", outputs: ["<optional output field>"] }
`

const rpaGenTail = `    # OR action: { tool: phone_device, args: { ... } }
    # OR handoff: { message: "..." }
    verify:
      - { kind: app_foreground | app_installed | app_not_installed | text_shown | text_not_shown | switch_on | switch_off | visual_assert, app: "...", text: "...", any: [...], prompt: "..." }
teardown:
  - id: "<kebab-case-id>"
    title: "<cleanup title>"
    kind: agent | batch | action
    on_failure: continue
    # then agent, batch or action as in steps

Rules:
- Write {{name}} wherever a value is given at run time (a search term, an account); the run fills each from a dataset column of that name or a value typed for it.
- Sensitive steps (login, payment, subscription, uninstall) MUST have at least one verify check.
- If the flow signs into accounts, installs apps, or toggles proxy/VPN, include teardown steps to restore the phone cleanly.
- Stop, clear or uninstall apps with batch app ops, never by tapping icons on the home screen. On ios, an app's data cannot be cleared in a batch.
- Use batch for taps, typing and waits whose targets are known; use agent steps only where the screen is uncertain.
- Use kind: action only for phone_device.
- Set platform only when the request names iPhone/iOS or Android; otherwise leave it empty.
- Keep titles and goals concise and in the same language as the user's description.`

// rpaGenPrompt is the generator's system prompt, its batch section from
// the command catalog.
func rpaGenPrompt() string {
	return rpaGenHead + batchGuide() + rpaGenTail
}

// batchGuide lists the ops a batch step takes, as YAML comments: each
// command's tool and the fields that tell it apart, its required fields,
// its optional ones in brackets, then the values and the conditions.
func batchGuide() string {
	var b strings.Builder
	b.WriteString("    # OR batch: a list of ops, each one phone_batch step; required fields, then [optional]:\n")
	for _, c := range spec.Commands() {
		fields := []string{"tool: " + c.Op.Tool}
		listed := slices.Concat(c.Required, c.AnyOf, c.Optional)
		for k, v := range c.Op.ToMap() {
			if k != "tool" && !slices.Contains(listed, spec.Field(k)) {
				fields = append(fields, fmt.Sprintf("%s: %v", k, v))
			}
		}
		slices.Sort(fields[1:])
		fields = append(fields, fieldValues(c.Required)...)
		if len(c.AnyOf) > 0 {
			fields = append(fields, strings.Join(fieldValues(c.AnyOf), " | "))
		}
		line := "    #   - { " + strings.Join(fields, ", ") + " }"
		if len(c.Optional) > 0 {
			line += " [" + strings.Join(fieldValues(c.Optional), ", ") + "]"
		}
		b.WriteString(line + "\n")
	}
	fmt.Fprintf(&b, "    #   role: %s; key: %s; direction: %s\n",
		strings.Join(spec.Roles, "|"), strings.Join(spec.Keys, "|"), strings.Join(spec.Directions, "|"))
	fmt.Fprintf(&b, "    #   scale %g to %g (2 zooms in, 0.5 zooms out); max_swipes 1 to %d (default %d); timeout_ms 0 to %d\n",
		spec.MinScale, spec.MaxScale, spec.MaxSwipes, spec.DefaultMaxSwipes, spec.MaxTimeoutMS)
	fmt.Fprintf(&b, "    #   any op may take one condition, %s: \"<text>\"; the op is skipped when it does not hold\n",
		joinFields(spec.Conditions, " | "))
	return b.String()
}

func joinFields(fields []spec.Field, sep string) string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = string(f)
	}
	return strings.Join(out, sep)
}

// fieldValue is a placeholder value per op field, so the model writes
// key: value; a field not listed takes a quoted "<field>".
var fieldValue = map[spec.Field]string{
	spec.FieldFind:      `"<label>"`,
	spec.FieldRole:      "<role>",
	spec.FieldScale:     "<scale>",
	spec.FieldAny:       `["<text>"]`,
	spec.FieldUntil:     `"<text>"`,
	spec.FieldTimeoutMS: "<ms>",
	spec.FieldAppend:    "true",
	spec.FieldSubmit:    "true",
	spec.FieldDirection: "<direction>",
	spec.FieldMaxSwipes: "<n>",
	spec.FieldKey:       "<key>",
}

// fieldValues writes each field as key: value.
func fieldValues(fields []spec.Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		v, ok := fieldValue[f]
		if !ok {
			v = `"<` + string(f) + `>"`
		}
		out[i] = string(f) + ": " + v
	}
	return out
}

// GenerateFlow asks the configured model to synthesize a validated
// spec.Flow from a description or recorded phone conversation.
func (r *Runner) GenerateFlow(ctx context.Context, cfg Config, req FlowGenRequest) (spec.Flow, error) {
	cfg = r.resolveFlowConfig(cfg.Normalize(), nil).Normalize()
	if cfg.NoModel() {
		return spec.Flow{}, ErrNoModel
	}
	m := r.resolve(cfg.LLM())
	key := ""
	if r.opt.Key != nil {
		k, err := r.opt.Key(ctx, cfg.KeyName())
		if err != nil && !cfg.KeyOptional() {
			return spec.Flow{}, err
		}
		key = k
	}

	var prompt strings.Builder
	platform, fromConv := "", false
	if id := strings.TrimSpace(req.ConversationID); id != "" {
		trace, device, err := r.conversationTraceText(ctx, id)
		if err != nil {
			return spec.Flow{}, err
		}
		platform, fromConv = r.phonePlatform(device), true
		prompt.WriteString("Distill the following completed phone conversation into a clean, reusable deterministic RPA flow YAML:\n\n")
		prompt.WriteString(trace)
	} else {
		desc := strings.TrimSpace(req.Description)
		if desc == "" {
			return spec.Flow{}, errors.New("description is empty")
		}
		prompt.WriteString("Create a deterministic RPA flow YAML for this request:\n\n")
		prompt.WriteString(desc)
	}

	session := ai.NewSession()
	ask := func(msgs []ai.Message) (ai.AssistantMessage, error) {
		gctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		msg, err := r.opt.Models.Complete(gctx, m, ai.Context{SystemPrompt: rpaGenPrompt(), Messages: msgs}, ai.Options{
			APIKey:     key,
			SessionID:  session,
			HTTPClient: r.opt.HTTPClient,
			Learned:    r.opt.Learned,
		})
		if err == nil {
			r.opt.Usage.Add(time.Now(), m, msg.Usage)
		}
		return msg, err
	}
	parse := func(msg ai.AssistantMessage) (spec.Flow, error) {
		return spec.ParseYAML([]byte(stripCodeFence(textOfAssistant(msg))))
	}
	msgs := []ai.Message{ai.UserText(prompt.String())}
	msg, err := ask(msgs)
	if err != nil {
		return spec.Flow{}, err
	}
	flow, err := parse(msg)
	if err != nil {
		// YAML that does not parse goes back to the model once, with the error.
		msgs = append(msgs, msg, ai.UserText(fmt.Sprintf("That YAML does not parse: %v\nReply with the whole corrected YAML only.", err)))
		if msg, err = ask(msgs); err != nil {
			return spec.Flow{}, err
		}
		if flow, err = parse(msg); err != nil {
			return spec.Flow{}, err
		}
	}
	if strings.TrimSpace(flow.Name) == "" {
		flow.Name = "Flow"
	}
	// The phone's platform wins; a phone the gateway no longer lists keeps
	// what the model read off the conversation.
	if fromConv && platform != "" {
		flow.Platform = platform
	}
	if errs := lint.Errors(lint.Lint(flow, lint.Options{Blocked: r.opt.Blocked})); len(errs) > 0 {
		// Still return the parsed flow if it has steps so the user can fix
		// minor issues inline, or surface the first error if unusable.
		if len(flow.Steps) == 0 {
			return spec.Flow{}, fmt.Errorf("%s", errs[0].Message)
		}
	}
	return flow, nil
}

// phonePlatform is the platform of the phone with that device id, "" for
// one the gateway does not list.
func (r *Runner) phonePlatform(device string) string {
	if r.opt.Phones == nil || device == "" {
		return ""
	}
	for _, d := range r.opt.Phones.Devices() {
		if d.Info.ID == device {
			return string(d.Info.Platform)
		}
	}
	return ""
}

// conversationTraceText is the conversation's task and steps for the
// generator, and the phone it ran on.
func (r *Runner) conversationTraceText(ctx context.Context, convID string) (string, string, error) {
	st, ok := r.Conversation(convID)
	if !ok {
		return "", "", fmt.Errorf("conversation %q not found", convID)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Task: %s\nPhone: %s\n", st.Task, st.Device)
	if st.Summary != "" {
		fmt.Fprintf(&b, "Summary: %s\n", oneLine(st.Summary))
	}
	type taskReader interface {
		Task(context.Context, string) (gateway.TaskView, bool, error)
	}
	if st.TaskID != "" {
		if tr, ok := r.opt.Phones.(taskReader); ok {
			if tv, found, err := tr.Task(ctx, st.TaskID); err == nil && found && len(tv.Steps) > 0 {
				b.WriteString("Executed steps:\n")
				for _, step := range tv.Steps {
					fmt.Fprintf(&b, "- %s (%s): %s", step.Tool, step.Status, oneLine(step.Text))
					if step.Args != "" {
						fmt.Fprintf(&b, " args=%s", cut(oneLine(step.Args), 180))
					}
					b.WriteByte('\n')
				}
			}
		}
	}
	return b.String(), st.Device, nil
}

func textOfAssistant(msg ai.AssistantMessage) string {
	var b strings.Builder
	for _, c := range msg.Content {
		if t, ok := c.(ai.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

func stripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}
