package operator

import (
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/gateway"
)

// convUI is a conversation's UI for its extensions, as pi's RPC mode serves
// one: Confirm asks the person through the approval center (Options.Ask), a
// question bound to the conversation with no phone, answered Allow once or
// Deny, which shows on the conversation's card, Needs you, the approvals
// panel, notifications and the web approvals. Select, Input and Editor have
// no dialog in Automan and come back dismissed; what an extension shows
// (notices, status, widgets, title, the box's text) is not kept.
type convUI struct{ ru *run }

// uiOf is the UI of a stretch the person watches; nil when nobody does: a
// row of a job, a scheduled task nobody started, or a Runner that asks
// nobody.
func (s *stretch) uiOf() extensions.UIContext {
	ru := s.ru
	if ru.r.opt.Ask == nil || ru.req.job != nil || s.sch != nil && s.sch.Unattended {
		return nil
	}
	return convUI{ru}
}

// Confirm asks the person: title is the question, the first line of
// message what it is about (a file), and what follows a blank line the
// change it makes, as a unified diff.
func (u convUI) Confirm(title, message string, o extensions.DialogOptions) (bool, error) {
	ru := u.ru
	detail, diff, _ := strings.Cut(message, "\n\n")
	ctx := o.Context
	if ctx == nil {
		ctx = ru.r.ctx
	}
	agent := ru.req.Agent.Name
	if agent == "" {
		agent = gateway.BuiltinAgent
	}
	ru.waiting(WaitApproval)
	defer ru.waitedSince(time.Now())
	out, err := ru.r.opt.Ask(ctx, approval.Request{TaskID: ru.id, Agent: agent, Rule: "Permission mode", Title: title, Detail: detail, Diff: diff,
		Timeout: o.Timeout})
	return err == nil && out.State == approval.Used && out.Decision.Allows(), err
}

func (convUI) Select(string, []string, extensions.DialogOptions) (string, bool, error) {
	return "", false, nil
}
func (convUI) Input(string, string, extensions.DialogOptions) (string, bool, error) {
	return "", false, nil
}
func (convUI) Editor(string, string) (string, bool, error)          { return "", false, nil }
func (convUI) Notify(string, extensions.NotifyLevel)                {}
func (convUI) SetStatus(string, string)                             {}
func (convUI) SetWidget(string, []string, extensions.WidgetOptions) {}
func (convUI) SetTitle(string)                                      {}
func (convUI) SetEditorText(string)                                 {}
func (convUI) EditorText() string                                   { return "" }
