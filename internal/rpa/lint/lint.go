// Package lint statically validates RPA flows and audits them for safety risks.
package lint

import (
	"fmt"
	"strings"

	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

// Options supplies optional environment context to Lint.
type Options struct {
	// Blocked reports whether an app is globally blocked by policy.Engine.
	Blocked func(screen.App) bool
}

var proxyAppHints = []string{"shadowrocket", "surge", "clash", "quantumult", "stash", "loon", "wireguard", "v2ray", "sing-box", "vpn"}
var statefulActionHints = []string{"登录", "login", "sign in", "注册", "sign up", "代理", "proxy", "vpn", "安装", "install", "订阅", "subscribe"}

// linter collects the diagnostics of one flow.
type linter struct {
	flow    spec.Flow
	opts    Options
	diags   []Diagnostic
	seenIDs map[string]bool
	// mentionsProxy and stateful feed the flow's risk warnings.
	mentionsProxy, stateful bool
}

func (l *linter) err(code Code, ref spec.Ref, format string, args ...any) {
	l.diags = append(l.diags, Diagnostic{Severity: SeverityError, Code: code, Ref: ref, Message: fmt.Sprintf(format, args...)})
}

func (l *linter) warn(code Code, ref spec.Ref, format string, args ...any) {
	l.diags = append(l.diags, Diagnostic{Severity: SeverityWarning, Code: code, Ref: ref, Message: fmt.Sprintf(format, args...)})
}

// Lint performs static validation and safety auditing on a flow.
func Lint(flow spec.Flow, opts Options) []Diagnostic {
	l := &linter{flow: flow, opts: opts, seenIDs: map[string]bool{}}
	l.lintFields()
	l.lintPreflight()
	l.lintPopups()
	l.lintFlowGuards()
	l.lintSteps(spec.SectionSteps, flow.Steps)
	l.lintSteps(spec.SectionTeardown, flow.Teardown)
	l.lintRisks()
	return l.diags
}

func (l *linter) lintFields() {
	f, at := l.flow, spec.At(spec.SectionFlow)
	if f.Version != 0 && f.Version != spec.Version {
		l.err(CodeBadVersion, at.AtField("version"), "unsupported flow version %d (want %d)", f.Version, spec.Version)
	}
	if strings.TrimSpace(f.Name) == "" {
		l.err(CodeMissingName, at.AtField("name"), "flow needs a name")
	}
	if f.Platform != "" && f.Platform != "ios" && f.Platform != "android" {
		l.err(CodeBadPlatform, at.AtField("platform"), "unknown platform %q (want ios, android, or empty)", f.Platform)
	}
	if f.Transport != "" && f.Transport != "usb_only" {
		l.err(CodeBadTransport, at.AtField("transport"), "unknown transport %q (want usb_only or empty)", f.Transport)
	}
	if len(f.Steps) == 0 {
		l.err(CodeNoSteps, at.AtField("steps"), "flow must define at least one step")
	}
}

func (l *linter) lintPreflight() {
	pf := l.flow.Preflight
	if pf == nil {
		return
	}
	at := spec.At(spec.SectionPreflight)
	if pf.OnDirty != "" && pf.OnDirty != spec.PreflightFail && pf.OnDirty != spec.PreflightRunTeardown {
		l.err(CodeBadOnDirty, at.AtField("on_dirty"), "preflight.on_dirty must be fail or run_teardown")
	}
	if pf.OnDirty == spec.PreflightRunTeardown && len(l.flow.Teardown) == 0 {
		l.err(CodePreflightTeardownEmpty, at.AtField("on_dirty"), "preflight.on_dirty is run_teardown, but flow defines no teardown steps")
	}
	for k, c := range pf.Checks {
		l.lintCheck(c, at.AtCheck(k), "")
	}
}

func (l *linter) lintPopups() {
	for i, p := range l.flow.Popups {
		at := spec.At(spec.SectionPopups).AtStep(i)
		if strings.TrimSpace(p.Name) == "" {
			l.err(CodePopupNoName, at.AtField("name"), "popup rule needs a name")
		}
		l.lintCheck(p.When, at, "when.")
		switch p.Action {
		case spec.PopupTapLabel:
			if strings.TrimSpace(p.Target) == "" {
				l.err(CodePopupNoTarget, at.AtField("target"), "popup rule %q with tap_label needs target", p.Name)
			}
		case spec.PopupHandoff, spec.PopupFailFast:
		default:
			l.err(CodePopupBadAction, at.AtField("action"), "popup rule %q has unknown action %q", p.Name, p.Action)
		}
	}
}

func (l *linter) lintFlowGuards() {
	ref := spec.At(spec.SectionFlow).AtField("guards.apps")
	for _, app := range l.flow.Guards.Apps {
		if containsAnyHint(app, proxyAppHints) {
			l.mentionsProxy = true
		}
		if l.opts.Blocked != nil && l.opts.Blocked(screen.App{ID: app, Name: app}) {
			l.warn(CodeBlockedAppConflict, ref, "flow guards.apps includes %q which is currently blocked by global policy", app)
		}
	}
}

func (l *linter) lintRisks() {
	at := spec.At(spec.SectionFlow)
	if l.stateful && len(l.flow.Teardown) == 0 {
		l.warn(CodeMissingTeardown, at.AtField("teardown"), "flow modifies device/account state but defines no teardown steps to clean up on failure")
	}
	if l.mentionsProxy && l.flow.Transport != "usb_only" {
		l.warn(CodeProxyWithoutUSB, at.AtField("transport"), "flow operates on a proxy/VPN app without transport: usb_only; Wi-Fi device tunnels may disconnect when proxy turns on")
	}
}

func containsAnyHint(s string, hints []string) bool {
	l := strings.ToLower(s)
	for _, h := range hints {
		if strings.Contains(l, h) {
			return true
		}
	}
	return false
}
