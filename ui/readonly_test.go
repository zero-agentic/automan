package ui

import (
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// A read-only task's card says whose Read only it is and where it changes:
// the agent's mode in Settings › Agents, the agent's own request, or the
// default mode in Settings › Safety (GitHub issue #156).
func TestReadOnlyNote(t *testing.T) {
	agentMode := gateway.TaskView{Agent: "Claude Code", Mode: policy.ModeReadOnly, ModeFrom: policy.ModeFromAgent}
	for _, tc := range []struct {
		name string
		t    gateway.TaskView
		want string
	}{
		{"agent", agentMode, "Settings › Agents"},
		{"asked", gateway.TaskView{Agent: "Claude Code", Mode: policy.ModeReadOnly, ModeFrom: policy.ModeFromTask}, "asked to run this task read-only"},
		{"default", gateway.TaskView{Agent: "Codex", Mode: policy.ModeReadOnly}, "Settings › Safety"},
		{"conversation", gateway.TaskView{Agent: "Codex", Mode: policy.ModeReadOnly, ModeFrom: policy.ModeFromSession}, ""},
		{"rules", gateway.TaskView{Agent: "Codex", Mode: policy.ModeRules, ModeFrom: policy.ModeFromAgent}, ""},
	} {
		got := readOnlyNote(tc.t)
		if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}

	inLanguage(t, "zh-Hans")
	if got := readOnlyNote(agentMode); !strings.Contains(got, "“设置 › 智能体”") {
		t.Errorf("in Chinese: %q", got)
	}
	inLanguage(t, "ja")
	if got := readOnlyNote(agentMode); !strings.Contains(got, "「設定 › エージェント」") {
		t.Errorf("in Japanese: %q", got)
	}
}

// The diagnostics name the agents with a mode of their own and the mode
// of each running task, with where it comes from.
func TestModeDiagnostics(t *testing.T) {
	a := &app{}
	a.agents.loaded = true
	a.agents.list = []gateway.AgentView{
		{Name: "Claude Code", Approved: true, Mode: policy.ModeReadOnly},
		{Name: "Codex", Approved: true},
	}
	a.tasks = []gateway.TaskView{
		{DeviceID: "phone-a", Agent: "Claude Code", State: gateway.TaskWorking, Mode: policy.ModeReadOnly, ModeFrom: policy.ModeFromAgent},
		{DeviceID: "phone-b", Agent: "Codex", State: gateway.TaskWorking, Mode: policy.ModeReadOnly, ModeFrom: policy.ModeFromTask},
		{DeviceID: "phone-c", Agent: "Codex", State: gateway.TaskWorking, Mode: policy.ModeAuto},
	}
	got := strings.Join(a.modeDiagnostics(), "\n")
	want := "Agents with a mode of their own (Settings › Agents): Claude Code read_only\n" +
		"Task on phone-a: read_only, the agent's\n" +
		"Task on phone-b: read_only, the agent asked for read-only\n" +
		"Task on phone-c: auto, the default"
	if got != want {
		t.Errorf("diagnostics\n%s\nwant\n%s", got, want)
	}
}
