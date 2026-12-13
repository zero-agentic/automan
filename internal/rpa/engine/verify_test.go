package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

func TestCheckCaptureEvidence(t *testing.T) {
	rt := &fakeRuntime{
		transport: "usb",
		scr: &screen.Screen{
			App: screen.App{ID: "com.anthropic.claude", Name: "Claude"},
			Elements: []screen.Element{
				{Ref: 1, Role: screen.RoleText, Label: "New chat"},
				{Ref: 2, Role: screen.RoleButton, Label: "Pro"},
			},
		},
	}
	res := EvaluateCheck(context.Background(), rt, spec.Check{
		Kind:    spec.CheckTextShown,
		Text:    "New chat",
		Capture: true,
	}, time.Millisecond, nil)
	if !res.Passed {
		t.Fatalf("expected check to pass, got %+v", res)
	}
	if !strings.Contains(res.Evidence, "com.anthropic.claude") || !strings.Contains(res.Evidence, "New chat") {
		t.Fatalf("expected screen evidence in CheckResult, got %q", res.Evidence)
	}
}
