package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

const onboardingYAML = `
version: 1
name: iPhone Onboarding
platform: ios
transport: usb_only
model: anthropic/claude-sonnet-4-5
verifier_model: google/gemini-2.5-flash
guards:
  apps: [com.apple.AppStore, com.anthropic.claude]
  deny_blind_tap: true
steps:
  - id: login
    title: Sign in
    kind: agent
    sensitive: true
    guards:
      apps: [com.apple.AppStore]
      deny_labels: ["Upgrade", "升级"]
    agent:
      goal: "Sign in as {{email}}"
    verify:
      - { kind: text_shown, text: "{{email}}" }
teardown:
  - id: uninstall
    kind: action
    action:
      tool: phone_app
      args: { action: uninstall, app: com.anthropic.claude }
    verify:
      - { kind: app_not_installed, app: com.anthropic.claude }
`

func TestStoreRoundTrip(t *testing.T) {
	f, err := spec.ParseYAML([]byte(onboardingYAML))
	if err != nil {
		t.Fatalf("ParseYAML: %v", err)
	}
	st := OpenStore(t.TempDir())
	saved, err := st.Save(f)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if saved.ID != "iphone-onboarding" {
		t.Fatalf("slug id = %q, want iphone-onboarding", saved.ID)
	}
	loaded, err := st.Get(saved.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if loaded.Name != f.Name || len(loaded.Steps) != 1 || len(loaded.Teardown) != 1 {
		t.Fatalf("loaded mismatch: %+v", loaded)
	}
	if _, err := st.Get("../escape"); err == nil {
		t.Fatal("expected path traversal ID to be rejected")
	}
}

func TestStoreSaveNonASCIINames(t *testing.T) {
	st := OpenStore(t.TempDir())
	makeFlow := func(name string) spec.Flow {
		return spec.Flow{
			Version: 1,
			Name:    name,
			Steps: []spec.Step{{
				ID:     "s1",
				Kind:   spec.KindAction,
				Action: &spec.Action{Tool: "phone_launch", Args: map[string]any{"app": "Dinely"}},
			}},
		}
	}
	a, err := st.Save(makeFlow("门店价格每日巡检"))
	if err != nil {
		t.Fatalf("Save CJK #1: %v", err)
	}
	b, err := st.Save(makeFlow("每日截屏归档"))
	if err != nil {
		t.Fatalf("Save CJK #2: %v", err)
	}
	if !ValidID(a.ID) || !ValidID(b.ID) || a.ID == b.ID {
		t.Fatalf("expected distinct valid IDs, got a=%q b=%q", a.ID, b.ID)
	}
	list, problems := st.List()
	if len(problems) != 0 || len(list) != 2 {
		t.Fatalf("expected 2 saved flows, got problems=%v len=%d", problems, len(list))
	}
}

// A file that does not parse is a problem; the other flows still list.
func TestStoreListKeepsReadableFlows(t *testing.T) {
	dir := t.TempDir()
	st := OpenStore(dir)
	good, err := spec.ParseYAML([]byte(onboardingYAML))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Save(good); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old.yaml"), []byte("version: 1\nname: Old\ninputs:\n  - name: keyword\nsteps: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, problems := st.List()
	if len(list) != 1 || list[0].Name != good.Name {
		t.Errorf("list = %+v", list)
	}
	if len(problems) != 1 || problems[0].ID != "old" || problems[0].Err == nil {
		t.Errorf("problems = %+v", problems)
	}
}
