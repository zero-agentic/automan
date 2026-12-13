package lint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

// validFlow lints clean; each case breaks one thing in a copy.
func validFlow() spec.Flow {
	return spec.Flow{Version: spec.Version, Name: "F", Steps: []spec.Step{
		{ID: "s", Kind: spec.KindBatch, Batch: []spec.Op{{Tool: "tap", Find: "OK"}}},
	}}
}

func textShown() spec.Check { return spec.Check{Kind: spec.CheckTextShown, Text: "x"} }

// TestCodes covers every code with a flow that reports it at its Ref.
func TestCodes(t *testing.T) {
	op := func(o spec.Op) func(*spec.Flow) {
		return func(f *spec.Flow) { f.Steps[0].Batch[0] = o }
	}
	step := func(fn func(*spec.Step)) func(*spec.Flow) {
		return func(f *spec.Flow) { fn(&f.Steps[0]) }
	}
	cases := []struct {
		name   string
		mutate func(*spec.Flow)
		opts   Options
		code   Code
		ref    string
	}{
		{"version", func(f *spec.Flow) { f.Version = 2 }, Options{}, CodeBadVersion, "version"},
		{"name", func(f *spec.Flow) { f.Name = " " }, Options{}, CodeMissingName, "name"},
		{"platform", func(f *spec.Flow) { f.Platform = "web" }, Options{}, CodeBadPlatform, "platform"},
		{"transport", func(f *spec.Flow) { f.Transport = "wifi" }, Options{}, CodeBadTransport, "transport"},
		{"no steps", func(f *spec.Flow) { f.Steps = nil }, Options{}, CodeNoSteps, "steps"},
		{"on_dirty", func(f *spec.Flow) { f.Preflight = &spec.Preflight{OnDirty: "retry"} }, Options{}, CodeBadOnDirty, "preflight.on_dirty"},
		{"preflight teardown", func(f *spec.Flow) { f.Preflight = &spec.Preflight{OnDirty: spec.PreflightRunTeardown} }, Options{},
			CodePreflightTeardownEmpty, "preflight.on_dirty"},
		{"popup name", func(f *spec.Flow) { f.Popups = []spec.Popup{{When: textShown(), Action: spec.PopupFailFast}} }, Options{},
			CodePopupNoName, "popups[0].name"},
		{"popup target", func(f *spec.Flow) {
			f.Popups = []spec.Popup{{Name: "p", When: textShown(), Action: spec.PopupTapLabel}}
		}, Options{},
			CodePopupNoTarget, "popups[0].target"},
		{"popup action", func(f *spec.Flow) { f.Popups = []spec.Popup{{Name: "p", When: textShown(), Action: "ignore"}} }, Options{},
			CodePopupBadAction, "popups[0].action"},
		{"step id", step(func(s *spec.Step) { s.ID = "" }), Options{}, CodeStepNoID, "steps[0].id"},
		{"dup step id", func(f *spec.Flow) { f.Teardown = []spec.Step{f.Steps[0]} }, Options{}, CodeDupStepID, "teardown[0].id"},
		{"step kind", step(func(s *spec.Step) { s.Kind = "loop" }), Options{}, CodeBadStepKind, "steps[0].kind"},
		{"mismatch policy", step(func(s *spec.Step) { s.OnBatchMismatch = "retry" }), Options{}, CodeBadMismatchPolicy, "steps[0].on_batch_mismatch"},
		{"failure policy", step(func(s *spec.Step) { s.OnFailure = "retry" }), Options{}, CodeBadFailurePolicy, "steps[0].on_failure"},
		{"retries", step(func(s *spec.Step) { s.Retries = 6 }), Options{}, CodeBadRetries, "steps[0].retries"},
		{"disjoint apps", func(f *spec.Flow) {
			f.Guards.Apps = []string{"A"}
			f.Steps[0].Guards.Apps = []string{"B"}
		}, Options{}, CodeDisjointApps, "steps[0].guards.apps"},
		{"goal", step(func(s *spec.Step) { s.Kind = spec.KindAgent }), Options{}, CodeMissingGoal, "steps[0].agent.goal"},
		{"handoff", step(func(s *spec.Step) { s.Kind = spec.KindHandoff }), Options{}, CodeMissingHandoff, "steps[0].handoff.message"},
		{"action", step(func(s *spec.Step) { s.Kind = spec.KindAction }), Options{}, CodeMissingAction, "steps[0].action"},
		{"action tool", step(func(s *spec.Step) {
			s.Kind, s.Action = spec.KindAction, &spec.Action{Tool: "phone_key", Args: map[string]any{"key": "home"}}
		}), Options{}, CodeMissingAction, "steps[0].action"},
		{"action args", step(func(s *spec.Step) {
			s.Kind, s.Action = spec.KindAction, &spec.Action{Tool: spec.DeviceTool}
		}), Options{}, CodeMissingAction, "steps[0].action"},
		{"batch", step(func(s *spec.Step) { s.Batch = nil }), Options{}, CodeMissingBatch, "steps[0].batch"},
		{"unknown op", op(spec.Op{Tool: "drag", Find: "OK"}), Options{}, CodeUnknownOp, "steps[0].batch[0].tool"},
		{"unknown phone_ op", op(spec.Op{Tool: "phone_tap", Find: "OK"}), Options{}, CodeUnknownOp, "steps[0].batch[0].tool"},
		{"pinch find", op(spec.Op{Tool: "pinch", Scale: 2}), Options{}, CodeOpMissingField, "steps[0].batch[0].find"},
		{"pinch scale", op(spec.Op{Tool: "pinch", Find: "Map"}), Options{}, CodeOpMissingField, "steps[0].batch[0].scale"},
		{"app action", op(spec.Op{Tool: "app", App: "X"}), Options{}, CodeOpMissingField, "steps[0].batch[0].action"},
		{"app app", op(spec.Op{Tool: "app", Action: "stop", App: " "}), Options{}, CodeOpMissingField, "steps[0].batch[0].app"},
		{"wait text", op(spec.Op{Tool: "wait_for"}), Options{}, CodeOpMissingField, "steps[0].batch[0].text"},
		{"swipe until", op(spec.Op{Tool: "swipe", Direction: "up", MaxSwipes: 3}), Options{}, CodeOpMissingField, "steps[0].batch[0].until"},
		{"scale range", op(spec.Op{Tool: "pinch", Find: "Map", Scale: 5}), Options{}, CodeOpBadValue, "steps[0].batch[0].scale"},
		{"scale one", op(spec.Op{Tool: "pinch", Find: "Map", Scale: 1}), Options{}, CodeOpBadValue, "steps[0].batch[0].scale"},
		{"max_swipes", op(spec.Op{Tool: "swipe", Direction: "up", Until: "End", MaxSwipes: 31}), Options{}, CodeOpBadValue, "steps[0].batch[0].max_swipes"},
		{"timeout_ms", op(spec.Op{Tool: "wait_for", Text: "x", TimeoutMS: 45001}), Options{}, CodeOpBadValue, "steps[0].batch[0].timeout_ms"},
		{"key", op(spec.Op{Tool: "key", Key: "power"}), Options{}, CodeOpBadValue, "steps[0].batch[0].key"},
		{"role", op(spec.Op{Tool: "tap", Find: "OK", Role: "slider"}), Options{}, CodeOpBadValue, "steps[0].batch[0].role"},
		{"direction", op(spec.Op{Tool: "swipe", Direction: "north"}), Options{}, CodeOpBadValue, "steps[0].batch[0].direction"},
		{"app install", op(spec.Op{Tool: "app", Action: "install", App: "X"}), Options{}, CodeOpBadValue, "steps[0].batch[0].action"},
		{"ios clear", func(f *spec.Flow) {
			f.Platform = "ios"
			f.Steps[0].Batch[0] = spec.Op{Tool: "app", Action: "clear", App: "X"}
		}, Options{}, CodeOpBadValue, "steps[0].batch[0].action"},
		{"app find", op(spec.Op{Tool: "app", Action: "stop", App: "X", Find: "Y"}), Options{}, CodeOpBadValue, "steps[0].batch[0].find"},
		{"tap action", op(spec.Op{Tool: "tap", Find: "OK", Action: "stop"}), Options{}, CodeOpBadValue, "steps[0].batch[0].action"},
		{"wait find", op(spec.Op{Tool: "wait_for", Text: "x", Find: "y"}), Options{}, CodeOpBadValue, "steps[0].batch[0].find"},
		{"swipe role", op(spec.Op{Tool: "swipe", Direction: "up", Role: "list"}), Options{}, CodeOpBadValue, "steps[0].batch[0].role"},
		{"tap language", op(spec.Op{Tool: "tap", Find: "OK", Language: "ja"}), Options{}, CodeOpBadValue, "steps[0].batch[0].language"},
		{"blank condition", op(spec.Op{Tool: "tap", Find: "OK", IfShown: " "}), Options{}, CodeOpBadValue, "steps[0].batch[0].if_shown"},
		{"too many ops", step(func(s *spec.Step) {
			for range spec.MaxOps {
				s.Batch = append(s.Batch, spec.Op{Tool: "key", Key: "home"})
			}
		}), Options{}, CodeOpBadValue, "steps[0].batch"},
		{"type without text", op(spec.Op{Tool: "type", Find: "Name"}), Options{}, CodeOpMissingField, "steps[0].batch[0].text"},
		{"two conditions", op(spec.Op{Tool: "tap", Find: "OK", IfShown: "OK", IfOff: "Wi-Fi"}), Options{}, CodeOpTwoConditions, "steps[0].batch[0].if_off"},
		{"check kind", step(func(s *spec.Step) { s.Verify = []spec.Check{{Kind: "pixel"}} }), Options{}, CodeBadCheckKind, "steps[0].verify[0].kind"},
		{"verify app", step(func(s *spec.Step) { s.Verify = []spec.Check{{Kind: spec.CheckAppForeground}} }), Options{},
			CodeCheckMissingField, "steps[0].verify[0].app"},
		{"precheck text", step(func(s *spec.Step) { s.Precheck = []spec.Check{{Kind: spec.CheckSwitchOn}} }), Options{},
			CodeCheckMissingField, "steps[0].precheck[0].text"},
		{"preflight prompt", func(f *spec.Flow) {
			f.Preflight = &spec.Preflight{Checks: []spec.Check{{Kind: spec.CheckVisualAssert}}}
		}, Options{}, CodeCheckMissingField, "preflight.checks[0].prompt"},
		{"popup when", func(f *spec.Flow) {
			f.Popups = []spec.Popup{{Name: "p", When: spec.Check{Kind: spec.CheckTextShown}, Action: spec.PopupFailFast}}
		}, Options{}, CodeCheckMissingField, "popups[0].when.text"},
		{"teardown", op(spec.Op{Tool: "app", Action: "uninstall", App: "X"}), Options{}, CodeMissingTeardown, "teardown"},
		{"proxy", func(f *spec.Flow) { f.Guards.Apps = []string{"Shadowrocket"} }, Options{}, CodeProxyWithoutUSB, "transport"},
		{"blocked", func(f *spec.Flow) { f.Guards.Apps = []string{"Bank"} },
			Options{Blocked: func(screen.App) bool { return true }}, CodeBlockedAppConflict, "guards.apps"},
		{"sensitive", step(func(s *spec.Step) { s.Sensitive = true }), Options{}, CodeSensitiveNoVerify, "steps[0].verify"},
	}
	covered := map[Code]bool{}
	for _, tc := range cases {
		f := validFlow().Clone()
		tc.mutate(&f)
		diags := Lint(f, tc.opts)
		found := false
		for _, d := range diags {
			if d.Code == tc.code && d.Ref.String() == tc.ref {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %s at %s, got %+v", tc.name, tc.code, tc.ref, diags)
		}
		covered[tc.code] = true
	}
	for _, c := range declaredCodes(t) {
		if !covered[c] {
			t.Errorf("code %s has no case", c)
		}
	}
	if diags := Lint(validFlow(), Options{}); len(diags) != 0 {
		t.Fatalf("valid flow: %+v", diags)
	}
}

// declaredCodes are the Code constants of codes.go.
func declaredCodes(t *testing.T) []Code {
	file, err := parser.ParseFile(token.NewFileSet(), "codes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []Code
	ast.Inspect(file, func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok && len(v.Values) == 1 {
			if lit, ok := v.Values[0].(*ast.BasicLit); ok {
				s, _ := strconv.Unquote(lit.Value)
				out = append(out, Code(s))
			}
		}
		return true
	})
	return out
}
