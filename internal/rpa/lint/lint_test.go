package lint

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

func TestLintDiagnostics(t *testing.T) {
	flow := spec.Flow{
		Name: "Proxy Flow",
		Guards: spec.Guard{
			Apps: []string{"com.liguangming.Shadowrocket"},
		},
		Steps: []spec.Step{
			{
				ID:        "enable-proxy",
				Kind:      spec.KindAgent,
				Sensitive: true,
				Agent:     &spec.Agent{Goal: "Enable Shadowrocket and login with {{missing_var}}"},
			},
		},
	}
	diags := Lint(flow, Options{})
	hasCode := func(code Code) bool {
		for _, d := range diags {
			if d.Code == code {
				return true
			}
		}
		return false
	}
	for _, want := range []Code{CodeSensitiveNoVerify, CodeMissingTeardown, CodeProxyWithoutUSB} {
		if !hasCode(want) {
			t.Errorf("expected lint diagnostic %q, got %+v", want, diags)
		}
	}
}

func TestOnboardingExampleParsesAndLints(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "iphone-onboarding.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	flow, err := spec.ParseYAML(raw)
	if err != nil {
		t.Fatalf("ParseYAML: %v", err)
	}
	if flow.Name != "iphone-claude-pro-onboarding" || len(flow.Steps) != 5 || len(flow.Teardown) != 4 {
		t.Fatalf("unexpected parsed flow: name=%q steps=%d teardown=%d", flow.Name, len(flow.Steps), len(flow.Teardown))
	}
	diags := Lint(flow, Options{})
	if errs := Errors(diags); len(errs) > 0 {
		t.Fatalf("example has lint errors: %+v", errs)
	}
}

func TestLintTypeNeedsText(t *testing.T) {
	f := validFlow()
	f.Steps[0].Batch = []spec.Op{{Tool: "type", Submit: true}}
	diags := Lint(f, Options{})
	if len(diags) != 1 || diags[0].Code != CodeOpMissingField || diags[0].Ref.Field != string(spec.FieldText) {
		t.Fatalf("type without text: %+v", diags)
	}
}
