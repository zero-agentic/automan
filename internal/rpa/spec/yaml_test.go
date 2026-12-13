package spec

import "testing"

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
    kind: batch
    batch:
      - { tool: app, action: uninstall, app: com.anthropic.claude }
    verify:
      - { kind: app_not_installed, app: com.anthropic.claude }
`

func TestParseYAML(t *testing.T) {
	f, err := ParseYAML([]byte(onboardingYAML))
	if err != nil {
		t.Fatalf("ParseYAML: %v", err)
	}
	if f.Model != "anthropic/claude-sonnet-4-5" || f.VerifierModel != "google/gemini-2.5-flash" {
		t.Fatalf("models not parsed: %+v", f)
	}
	if got := f.Steps[0].EffectiveBatchMismatch(); got != MismatchFail {
		t.Fatalf("sensitive step mismatch default = %q, want %q", got, MismatchFail)
	}
}
