package gwtext

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// Helpers the gateway's words share with desktop Automan's own: the rules'
// names, scopes, lists and the cases of a sentence's first letter.

// ruleNames are the built-in rules, the rule templates and the gateway's
// own, as approvals and steps name them.
var ruleNames = map[string]func() string{
	"Payments":           locales.RulePayments,
	"Permission mode":    locales.ComposerMode,
	"Messages":           locales.RuleMessages,
	"Commits":            locales.RuleCommits,
	"Installs and links": locales.RuleInstallsLinks,
	"Calls":              locales.RuleCalls,
	"Settings changes":   locales.RuleSettingsChanges,
	"Phone settings":     locales.RuleSettingsPhone,
	"Blocked by you":     locales.RuleBlockedByYou,
	"credentials":        locales.RuleCredentials,
	"Read-only":          locales.RuleReadOnly,
	"Task apps":          locales.RuleTaskApps,
	"Agent scope":        locales.RuleAgentScope,
	"Finance apps":       locales.RuleFinanceApps,
	"Password managers":  locales.RulePasswordManagers,
	"Unsafe links":       locales.RuleUnsafeLinks,
	"Files":              locales.RuleFiles,
	"Recordings":         locales.RuleRecordings,
	"App logs":           locales.RuleAppLogs,
	"Network traffic":    locales.RuleNetworkTraffic,
	"Agent request":      locales.RuleAgentRequest,
	"After Stop":         locales.RuleAfterStop,

	"Installing from the computer": locales.RuleInstallFromComputer,
	"Uninstalling apps":            locales.RuleUninstallApps,
	"Clearing app data":            locales.RuleClearApps,
	"Automan's own apps":           locales.RuleAutomanApps,
	"System apps":                  locales.RuleSystemApps,
}

// ruleName names a rule as the person reads it: "Payments". A rule of the
// person's own rules file keeps its name.
func ruleName(rule string) string {
	if f := ruleNames[rule]; f != nil {
		return f()
	}
	return rule
}

// joinAnd joins names for a sentence: "Dinely, Chatter and Calendar".
func joinAnd(s []string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	case 2:
		return locales.ListPair(s[0], s[1])
	}
	return locales.ListMany(strings.Join(s[:len(s)-1], locales.ListSeparator()), s[len(s)-1])
}

// imperative turns a step's past tense into what was asked: "Tapped “Pay”"
// becomes "tap “Pay”".
func imperative(s string) string {
	for _, v := range [][2]string{
		{"Long-pressed ", "long-press "}, {"Double-tapped ", "double-tap "}, {"Triple-tapped ", "triple-tap "}, {"Tapped ", "tap "}, {"Typed ", "type "}, {"Swiped ", "swipe "},
		{"Pressed ", "press "}, {"Opened ", "open "}, {"Zoomed ", "zoom "}, {"Turned ", "turn "},
		{"Dragged ", "drag "},
	} {
		if rest, ok := strings.CutPrefix(s, v[0]); ok {
			return v[1] + rest
		}
	}
	return lowerFirst(s)
}

// scopeLine describes a scope in Settings › Agents.
func scopeLine(s gateway.Scope) string {
	switch s.Mode {
	case gateway.ScopeApps:
		if len(s.Apps) == 0 {
			return locales.ScopeLineNoApp()
		}
		return locales.ScopeLineApps(joinAnd(s.Apps))
	}
	return locales.ScopeLineEverything()
}

// modeNames are the permission modes as the gateway names them
// (policy.Mode.Name).
var modeNames = map[string]func() string{
	policy.ModeReadOnly.Name(): locales.ModeReadOnly,
	policy.ModeRules.Name():    locales.ModeRules,
	policy.ModeAuto.Name():     locales.ModeAuto,
	policy.ModeFull.Name():     locales.ModeFull,
}

// modeName says a mode the gateway names in the app's language.
func modeName(name string) string {
	if f := modeNames[name]; f != nil {
		return f()
	}
	return name
}

// newAgentNeed reports an agent's first-connection approval.
func newAgentNeed(n gateway.NeedView) bool {
	return n.Kind == gateway.NeedApproval && n.Rule == "New agent"
}

// lowerFirst lowers a sentence's first letter for use mid-sentence,
// keeping acronyms such as "USB" as they are. It works on runes: text in
// Chinese, Japanese or Russian keeps its first character whole.
func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || !unicode.IsUpper(r) {
		return s
	}
	if next, _ := utf8.DecodeRuneInString(s[n:]); unicode.IsUpper(next) {
		return s // an acronym
	}
	return string(unicode.ToLower(r)) + s[n:]
}
