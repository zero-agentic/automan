package ui

import (
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// TestUnblockCard: the card that asks whether an agent may open a blocked
// app says what allowing does and answers with Allow for this task or
// Deny, nothing else; the floating panel then says what it allowed.
func TestUnblockCard(t *testing.T) {
	n := gateway.NeedView{ID: "ap-unblock", Kind: gateway.NeedApproval, DeviceID: "pixel-9", DeviceName: "Pixel 9",
		App: "Wise", Agent: "Claude Code", Title: "Open Wise?", Detail: "Claude Code · Bookkeeping", Rule: "Finance apps",
		Unblock: true, AllowTask: true, Created: time.Now(), Deadline: time.Now().Add(time.Minute)}
	ta := shotApp(t, gateway.DeviceNeedsYou, n)
	tt := newTester(t, func() { ta.cardAlone(n) }, 420, 640)
	for _, want := range []string{"Open Wise?",
		"Wise is blocked by “Finance apps”. Allowing lets Claude Code open it and read its screen until this task ends.",
		"Deny", "Allow for this task"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("More ways to allow") {
		t.Errorf("the card offers more: %q", tt.Texts())
	}
	tt.Advance(pastGuard)
	press(t, tt, "Allow for this task")
	if x := ta.float.answers.Peek(); len(x) != 1 || x[0].d != gateway.AllowTask {
		t.Fatalf("answered %+v", x)
	}
	ta.show()
	panel := newTester(t, ta.panelView, panelW, 400)
	if !panel.HasText("Allowed for this task") || !panel.HasText("Claude Code can use Wise until this task ends.") {
		t.Errorf("the panel's answer: %q", panel.Texts())
	}
}

// TestNewAgentCardScopes: the first-connection card offers Read only first
// to an agent that asked for it, and says under the menu what the chosen
// scope lets the agent do.
func TestNewAgentCardScopes(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	asked := gateway.NeedView{ID: "ap-agent-1", Kind: gateway.NeedApproval, Rule: "New agent", Agent: "Bookkeeper",
		Title: "Let Bookkeeper use your phones?", ReadOnly: true,
		Detail: "Bookkeeper wants to connect for “Read the balances”."}
	tt := newTester(t, func() { ta.cardAlone(asked) }, 420, 640)
	for _, want := range []string{"Bookkeeper asked to only browse and read.", modeLabel(policy.ModeReadOnly)} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	plain := gateway.NeedView{ID: "ap-agent-2", Kind: gateway.NeedApproval, Rule: "New agent", Agent: "Shopper",
		Title: "Let Shopper use your phones?", Detail: "Shopper wants to connect for “Lunch”."}
	tt = newTester(t, func() { ta.cardAlone(plain) }, 420, 640)
	if tt.HasText("asked to only browse") || tt.HasText(modeLabel(policy.ModeReadOnly)) || !tt.HasText("All apps except blocked ones") ||
		!tt.HasText("It can open any app except blocked ones.") {
		t.Errorf("an agent that did not ask: %q", tt.Texts())
	}
	for _, c := range scopeChoices {
		if scopeHint(c.mode) == "" {
			t.Errorf("no hint for %s", c.mode)
		}
	}
}

// TestReadOnlyTaskRun says in the task's run that the agent asked to run it
// read-only.
func TestReadOnlyTaskRun(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices.Peek()) > 0 })
	d := ta.devices.Peek()[0]
	task := gateway.TaskView{ID: "t1", DeviceID: d.Info.ID, DeviceName: "Pixel 9", Agent: "Claude Code",
		Title: "Read the balances", State: gateway.TaskWorking, Started: time.Now(), Mode: policy.ModeReadOnly, ModeFrom: policy.ModeFromTask}
	th := thread{ref: threadRef{Task: task.ID}, task: &task}
	pp := ta.right.phone(d.Info.ID)
	pp.open.Add(th.ref.key() + "/run:0")
	tt := newTester(t, func() {
		ta.threadPane(pp, mg.NewMemoFunc(func() gateway.DeviceView { return d }, nil), mg.NewMemoFunc(func() thread { return th }, nil))
	}, 400, 500)
	if !tt.HasText("Claude Code · Read only · Pixel 9") {
		t.Errorf("the run reads %q", tt.Texts())
	}
}
