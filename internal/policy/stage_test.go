package policy

import (
	"testing"

	"github.com/zero-agentic/automan/internal/screen"
)

func TestStageOverrideTightening(t *testing.T) {
	eng := Default()
	appStore := screen.App{ID: "com.apple.AppStore", Name: "App Store"}
	safari := screen.App{ID: "com.apple.mobilesafari", Name: "Safari"}
	bank := screen.App{ID: "com.chase.sig.android", Name: "Chase"}

	t.Run("deny_labels blocks even in full mode", func(t *testing.T) {
		in := Input{
			Op:     OpTap,
			App:    appStore,
			Target: &screen.Element{Label: "升级帐户安全性"},
			Mode:   ModeFull,
			Stage: &StageOverride{
				StageID:    "login",
				Apps:       []string{"com.apple.AppStore"},
				DenyLabels: []string{"升级", "Upgrade"},
			},
		}
		v := eng.Settle(eng.Evaluate(in), in, Grant{})
		if v.Decision != Deny || v.Rule != RuleStageDeny {
			t.Fatalf("got (%v, %q), want (Deny, %q)", v.Decision, v.Rule, RuleStageDeny)
		}
	})

	t.Run("ask_labels asks in auto mode as AskFixed", func(t *testing.T) {
		in := Input{
			Op:     OpTap,
			App:    appStore,
			Target: &screen.Element{Label: "Continue to Subscribe"},
			Mode:   ModeAuto,
			Stage: &StageOverride{
				StageID:   "sub",
				Apps:      []string{"com.apple.AppStore"},
				AskLabels: []string{"Subscribe"},
			},
		}
		raw := eng.Evaluate(in)
		if raw.Decision != Ask || raw.AskClasses[RuleStageAsk] != AskFixed {
			t.Fatalf("raw got (%v, class=%v), want (Ask, AskFixed)", raw.Decision, raw.AskClasses[RuleStageAsk])
		}
		v := eng.Settle(raw, in, Grant{})
		if v.Decision != Ask {
			t.Fatalf("settled in ModeAuto got %v, want Ask", v.Decision)
		}
	})

	t.Run("stage apps denies outside app tap and launch, allows home key", func(t *testing.T) {
		stage := &StageOverride{StageID: "s1", Apps: []string{"com.apple.AppStore"}}
		tapOutside := eng.Evaluate(Input{Op: OpTap, App: safari, Target: &screen.Element{Label: "Go"}, Stage: stage})
		if tapOutside.Decision != Deny || tapOutside.Rule != RuleStageApps || !tapOutside.Scope {
			t.Fatalf("tap outside: got (%v, %q, scope=%v), want (Deny, %q, true)", tapOutside.Decision, tapOutside.Rule, tapOutside.Scope, RuleStageApps)
		}
		launchOutside := eng.Evaluate(Input{Op: OpLaunch, Launch: safari, Stage: stage})
		if launchOutside.Decision != Deny || launchOutside.Rule != RuleStageApps {
			t.Fatalf("launch outside: got (%v, %q), want (Deny, %q)", launchOutside.Decision, launchOutside.Rule, RuleStageApps)
		}
		launchInside := eng.Evaluate(Input{Op: OpLaunch, App: safari, Launch: appStore, Stage: stage})
		if launchInside.Decision != Allow {
			t.Fatalf("launch inside: got (%v, %q), want Allow", launchInside.Decision, launchInside.Rule)
		}
		homeKey := eng.Evaluate(Input{Op: OpKey, App: safari, Key: "home", Stage: stage})
		if homeKey.Decision != Allow {
			t.Fatalf("home key: got (%v, %q), want Allow", homeKey.Decision, homeKey.Rule)
		}
	})

	t.Run("deny_blind_tap blocks only blind coordinate taps", func(t *testing.T) {
		stage := &StageOverride{StageID: "s1", Apps: []string{"com.apple.AppStore"}, DenyBlindTap: true}
		blind := eng.Evaluate(Input{Op: OpTap, App: appStore, BlindTap: true, Stage: stage})
		if blind.Decision != Deny || blind.Rule != RuleBlindTap {
			t.Fatalf("blind tap: got (%v, %q), want (Deny, %q)", blind.Decision, blind.Rule, RuleBlindTap)
		}
		targeted := eng.Evaluate(Input{Op: OpTap, App: appStore, Target: &screen.Element{Label: "Not Now"}, BlindTap: false, Stage: stage})
		if targeted.Decision != Allow {
			t.Fatalf("targeted tap: got (%v, %q), want Allow", targeted.Decision, targeted.Rule)
		}
	})

	t.Run("stage cannot loosen global finance deny", func(t *testing.T) {
		stage := &StageOverride{StageID: "s1", Apps: []string{bank.ID}}
		v := eng.Evaluate(Input{Op: OpTap, App: bank, Target: &screen.Element{Label: "Transfer"}, Stage: stage})
		if v.Decision != Deny || v.Rule != RuleFinance {
			t.Fatalf("finance app: got (%v, %q), want (Deny, %q)", v.Decision, v.Rule, RuleFinance)
		}
	})

	t.Run("appChange enforces stage apps", func(t *testing.T) {
		stage := &StageOverride{StageID: "teardown", Apps: []string{"com.anthropic.claude"}}
		v := eng.Evaluate(Input{Op: OpUninstall, Launch: safari, Stage: stage})
		if v.Decision != Deny || v.Rule != RuleStageApps {
			t.Fatalf("uninstall outside stage: got (%v, %q), want (Deny, %q)", v.Decision, v.Rule, RuleStageApps)
		}
		vOK := eng.Evaluate(Input{Op: OpUninstall, Launch: screen.App{ID: "com.anthropic.claude", Name: "Claude"}, Stage: stage})
		if vOK.Decision != Ask || vOK.Rule != RuleUninstall {
			t.Fatalf("uninstall inside stage: got (%v, %q), want (Ask, %q)", vOK.Decision, vOK.Rule, RuleUninstall)
		}
	})
}
