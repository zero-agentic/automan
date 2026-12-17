package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/i18n"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/internal/dataset"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/policy"
)

// How the client reads a step. The gateway writes steps in plain words;
// these conventions decide the mark beside each (see docs/notes/client.md):
//
//   - status "approval_pending": waiting for the person
//   - status "user", or no tool and text starting "You ": the person's own step
//   - status "" or "running" on the last step of a running task: in progress
//   - anything else: done
//
// A step's text may hold a second line, after a newline, shown smaller.
type stepKind int

const (
	stepDone stepKind = iota
	stepWait
	stepNow
	stepYou
)

func kindOf(t gateway.TaskView, i int) stepKind {
	s := t.Steps[i]
	switch {
	case s.Status == "approval_pending":
		return stepWait
	case s.Status == "user" || (s.Tool == "" && strings.HasPrefix(s.Text, "You ")):
		return stepYou
	case (s.Status == "" || s.Status == "running") && i == len(t.Steps)-1 && running(t.State):
		return stepNow
	}
	return stepDone
}

// splitStep returns a step's first line and the rest.
func splitStep(text string) (string, string) {
	first, rest, _ := strings.Cut(text, "\n")
	return first, strings.TrimSpace(rest)
}

// withSub puts the client's line about a step above the step's own second
// line, when it has one.
func withSub(line, sub string) string {
	if sub == "" {
		return line
	}
	return line + "\n" + sub
}

func running(s gateway.TaskState) bool {
	return s == gateway.TaskWorking || s == gateway.TaskWaiting || s == gateway.TaskPaused
}

// denied reports whether the person said no in the task, which then ended
// "after your answer".
func denied(t gateway.TaskView) bool {
	for _, s := range t.Steps {
		if s.Status == "approval_denied" || strings.HasPrefix(s.Text, "You denied") {
			return true
		}
	}
	return false
}

// approvals counts the times the task asked the person.
func approvals(t gateway.TaskView) int {
	n := 0
	for _, s := range t.Steps {
		if s.Status == "approval_pending" || s.Status == "approval_denied" ||
			strings.HasPrefix(s.Text, "You allowed") || strings.HasPrefix(s.Text, "You denied") {
			n++
		}
	}
	return n
}

// appOf guesses the app a task used from its first launch, for the icon
// beside it in Activity.
func appOf(t gateway.TaskView) string {
	for _, s := range t.Steps {
		if s.Tool == "phone_launch" && s.Args != "" {
			var a struct {
				App string `json:"app"`
			}
			if json.Unmarshal([]byte(s.Args), &a) == nil && a.App != "" {
				return a.App
			}
		}
		if rest, ok := strings.CutPrefix(s.Text, "Opened "); ok && rest != "" && !strings.Contains(rest, " ") {
			return rest
		}
	}
	return ""
}

// appColors are the colors of the letter icons of apps.
var appColors = []string{"#c2410c", "#2563eb", "#7c3aed", "#0f766e", "#b45309", "#be185d", "#4d7c0f", "#1e3a8a"}

func appColor(name string) string {
	h := fnv.New32a()
	h.Write([]byte(name))
	return appColors[h.Sum32()%uint32(len(appColors))]
}

// nbsp is a no-break space: a line never breaks at it, so a number stays
// with its unit ("38 s", not "38" at the end of one line and "s" on the
// next).
const nbsp = "\u00a0"

// elapsed formats a duration as the prototype does: "38 s", "1 min 02 s",
// joined with no-break spaces so it never wraps.
func elapsed(d time.Duration) string { return elapsedIn(locales.In(i18n.Locale()), d) }

// elapsedIn formats a duration in the language of m.
func elapsedIn(m locales.Messages, d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return m.TimeSeconds(strconv.Itoa(s))
	case s < 3600:
		return m.TimeMinutes(strconv.Itoa(s/60), fmt.Sprintf("%02d", s%60))
	}
	return m.TimeHours(strconv.Itoa(s/3600), fmt.Sprintf("%02d", s%3600/60))
}

// clock formats a duration as a player shows it: "1:48".
func clock(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func taskDuration(t gateway.TaskView, now time.Time) time.Duration {
	if !t.Ended.IsZero() {
		return t.Ended.Sub(t.Started)
	}
	return now.Sub(t.Started)
}

// connectionLine is the header's second line: "Android · USB".
func connectionLine(d gateway.DeviceView) string {
	kind := "Android"
	if d.Info.Platform == driver.IOS {
		kind = "iPhone"
		if strings.HasPrefix(d.Info.Model, "iPad") {
			kind = "iPad"
		}
	}
	if lockedOnWiFi(d) || d.Status == gateway.DeviceConnecting || d.Paused {
		return kind + " · " + statusLine(d)
	}
	if d.Info.Virtual {
		kind += " · " + virtualKind(d.Info.Platform)
	}
	if d.Status == gateway.DeviceOffline || d.Info.State == driver.StateOffline {
		return locales.ConnectionOffline(kind)
	}
	switch {
	case d.Info.Virtual:
		return kind
	case d.Info.Via == driver.ViaTailscale:
		return kind + " · Tailscale"
	case d.Info.Connection == "wifi":
		return kind + " · Wi-Fi"
	case d.Info.Connection == "usb":
		return kind + " · USB"
	case d.Info.Connection == "":
		return kind
	}
	return kind + " · " + d.Info.Connection
}

// osLine is the settings line: "Android 16 · USB".
func osLine(d gateway.DeviceView) string {
	kind := "Android"
	if d.Info.Platform == driver.IOS {
		kind = "iOS"
	}
	s := strings.TrimSpace(kind + " " + d.Info.OSVersion)
	if lockedOnWiFi(d) {
		return s + " · " + statusLine(d)
	}
	if d.Status == gateway.DeviceOffline {
		if d.Info.Detail != "" {
			return s + " · " + lowerFirst(d.Info.Detail)
		}
		return locales.ConnectionOffline(s)
	}
	switch {
	case d.Info.Virtual:
		return s + " · " + virtualKind(d.Info.Platform)
	case d.Info.Via == driver.ViaTailscale:
		return s + " · Tailscale"
	case d.Info.Connection == "wifi":
		return s + " · Wi-Fi"
	case d.Info.Connection == "usb":
		return s + " · USB"
	}
	return s
}

// virtualKind names what a virtual phone is: an iOS Simulator or an
// Android emulator.
func virtualKind(pf driver.Platform) string {
	if pf == driver.IOS {
		return locales.PhoneKindSimulator()
	}
	return locales.PhoneKindEmulator()
}

// dayLabel groups Activity by day.
func dayLabel(t, now time.Time) string {
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return locales.DayToday()
	}
	yd := now.AddDate(0, 0, -1)
	if y, m, d := yd.Date(); y1 == y && m1 == m && d1 == d {
		return locales.DayYesterday()
	}
	if y1 == y2 {
		return locales.DayThisYear(t)
	}
	return locales.DayOtherYear(t)
}

// untilWords says when an unlock window ends, seen at now: "18:30" today,
// "09:30 tomorrow", as a 12 or 24 hour window often ends, and its day
// before the time later on, which only a clock change makes of 24 hours.
func untilWords(until, now time.Time) string {
	until, now = until.Local(), now.Local()
	at := until.Format("15:04")
	switch {
	case sameDay(until, now):
		return at
	case sameDay(until, now.AddDate(0, 0, 1)):
		return locales.UnlockWindowTomorrow(at)
	}
	return dayLabel(until, now) + " " + at
}

// sameDay says whether a and b fall on the same date.
func sameDay(a, b time.Time) bool {
	y1, m1, d1 := a.Date()
	y2, m2, d2 := b.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// kindNoun names a rule for "Always allow …": "Payments" → "payments".
func kindNoun(rule string) string { return ruleAction(rule) }

// lockedOnWiFi reports whether a phone waits to be unlocked on Wi-Fi: Automan
// connects to it only once it is unlocked, so as not to wake its screen
// (gateway: lockedOnWiFi). Without an agent waiting for it, the gateway
// shows it at rest, offline, "Locked on Wi-Fi".
func lockedOnWiFi(d gateway.DeviceView) bool {
	return d.Info.State == driver.StateNeedsSetup && d.Info.Setup == driver.SetupUnlock && d.Info.Connection == "wifi"
}

// chosenRow is the index of the row with the key, the first when none has
// it, or -1 when there are no rows.
func chosenRow[T any](rows []T, key string, keyOf func(T) string) int {
	if i := slices.IndexFunc(rows, func(r T) bool { return keyOf(r) == key }); i >= 0 {
		return i
	}
	if len(rows) > 0 {
		return 0
	}
	return -1
}

// checkWait bounds a check from Settings: the request, and reading the
// key before it.
const checkWait = 90 * time.Second

// checkText says how a check went, in the language shown.
func checkText(r ai.CheckResult) string {
	switch r.Problem {
	case "":
		return locales.SettingsAskCheckOK(strconv.FormatFloat(float64(r.Millis)/1000, 'f', 1, 64))
	case ai.CheckNoModel:
		return locales.CheckNoModel()
	case ai.CheckNoKey:
		return locales.CheckNoKey()
	case ai.CheckBadKey:
		return locales.CheckBadKey()
	case ai.CheckForbidden:
		return locales.CheckForbidden()
	case ai.CheckNoCredit:
		return locales.CheckNoCredit()
	case ai.CheckNotFound:
		return locales.CheckNotFound()
	case ai.CheckBusy:
		return locales.CheckBusy()
	case ai.CheckNoTools:
		if r.Status != 0 {
			// The service refused the request: the model never answered.
			return locales.CheckToolsUnsupported()
		}
		return locales.CheckNoTools()
	case ai.CheckToolsAPI:
		return locales.CheckToolsAPI()
	case ai.CheckUnreachable:
		return locales.CheckUnreachable()
	case ai.CheckBadAnswer:
		return locales.CheckBadAnswer()
	}
	return locales.CheckRejected()
}

// checkDetail is what the service said of a failed check, with its HTTP
// status; empty when it said nothing worth showing.
func checkDetail(r ai.CheckResult) string {
	if r.OK || r.Detail == "" || r.Problem == ai.CheckNoTools && r.Status == 0 {
		return ""
	}
	if r.Status != 0 {
		return fmt.Sprintf("HTTP %d · %s", r.Status, r.Detail)
	}
	return r.Detail
}

// tokenCount is a number of tokens, short: 1M, 1.5M, 272K, 900.
func tokenCount(n int64) string {
	switch {
	case n >= 999_500:
		return strconv.FormatFloat(math.Round(float64(n)/1e5)/10, 'f', -1, 64) + "M"
	case n >= 1000:
		return strconv.FormatInt((n+500)/1000, 10) + "K"
	}
	return strconv.FormatInt(n, 10)
}

// capsText says what a model can do: whether it reads pictures and
// reasons, and its context window.
func capsText(info ai.Model) string {
	var parts []string
	if readsPictures(info) {
		parts = append(parts, locales.ProvidersModelPictures())
	}
	if info.Reasoning {
		parts = append(parts, locales.ProvidersModelReasoning())
	}
	if info.ContextWindow > 0 {
		parts = append(parts, locales.ProvidersModelWindow(tokenCount(int64(info.ContextWindow))))
	}
	return strings.Join(parts, " · ")
}

func readsPictures(m ai.Model) bool { return slices.Contains(m.Input, ai.InputImage) }

// reasonLevels are the levels the reasoning menu offers, where the model
// has them, from none to the most.
var reasonLevels = []ai.ThinkingLevel{ai.ThinkingOff, ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh, ai.ThinkingXHigh, ai.ThinkingMax}

// reasonChoices are the levels of the menu m has.
func reasonChoices(m ai.Model) []ai.ThinkingLevel {
	have := ai.SupportedThinkingLevels(m)
	return slices.DeleteFunc(slices.Clone(reasonLevels), func(l ai.ThinkingLevel) bool { return !slices.Contains(have, l) })
}

// levelName is a thinking level as the menu names it.
func levelName(l ai.ThinkingLevel) string {
	switch l {
	case ai.ThinkingOff:
		return locales.ComposerReasonOff()
	case ai.ThinkingMinimal:
		return locales.ComposerReasonMinimal()
	case ai.ThinkingLow:
		return locales.ComposerReasonLow()
	case ai.ThinkingMedium:
		return locales.ComposerReasonMedium()
	case ai.ThinkingHigh:
		return locales.ComposerReasonHigh()
	case ai.ThinkingXHigh:
		return locales.ComposerReasonXHigh()
	case ai.ThinkingMax:
		return locales.ComposerReasonMax()
	}
	return string(l)
}

// dollars is v in US dollars with two decimals; a cost above zero that
// would round to nothing reads "<US$0.01", not "US$0.00".
func dollars(v float64) string {
	if v > 0 && v < 0.005 {
		return "<" + locales.AskDollars("0.01")
	}
	return locales.AskDollars(strconv.FormatFloat(v, 'f', 2, 64))
}

// pilotEnd is how a task of Automan's own agent ended, in the language
// shown: a title ("Stopped") and, when there is more to say, why.
func pilotEnd(s operator.Status) (title, reason string) {
	return pilotEndIn(locales.In(i18n.Locale()), s)
}

// tildePath writes a path in the home folder as ~/…, as people know it.
func tildePath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || p == "" {
		return p
	}
	if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.Join("~", rel)
	}
	return p
}

// kindLabel is the name of a column's kind.
func kindLabel(k dataset.Kind) string {
	switch k {
	case dataset.KindNumber:
		return locales.DatasetsKindNumber()
	case dataset.KindBool:
		return locales.DatasetsKindBool()
	case dataset.KindImage:
		return locales.DatasetsKindImage()
	}
	return locales.DatasetsKindText()
}

// valueText is how an output value reads: a number, Yes or No, the image's
// file, the text.
func valueText(v operator.Value) string {
	switch {
	case v.Number != nil:
		return dataset.FormatNumber(*v.Number)
	case v.Bool != nil:
		if *v.Bool {
			return locales.JobsYes()
		}
		return locales.JobsNo()
	case v.File != "":
		return path.Base(v.File)
	}
	return v.Text
}

// clipTask is a task short enough for a title.
func clipTask(task string) string {
	task = strings.Join(strings.Fields(task), " ")
	if r := []rune(task); len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return task
}

// firstLine is the first line of words, for a title.
func firstLine(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return first
}

// stepDisplay is how a step reads in the client: its text, a smaller
// second line, and its mark. Besides the conventions in format.go it reads
// the gateway's own: an approval's step says "Waiting for you: Tapped …"
// while it waits and keeps that text when it is denied or withdrawn, with
// only its status changing.
func stepDisplay(t gateway.TaskView, i int) (text, sub string, kind stepKind) {
	s := t.Steps[i]
	text, sub = splitStep(s.Text)
	kind = kindOf(t, i)
	action, waiting := strings.CutPrefix(text, "Waiting for you: ")
	if waiting {
		action = actionAsked(action)
	}
	handoff, isHandoff := strings.CutPrefix(text, "Asked you to take over: ")
	asked, isAsk := strings.CutPrefix(text, "Asked you: ")
	sub = stepSub(sub)
	asked2 := func(why string) string { return withSub(locales.StepAsked(why), sub) }
	said := false // text is the client's words, not the gateway's
	set := func(s string) { text, said = s, true }
	switch s.Status {
	case "approval_pending":
		switch {
		case waiting && t.State == gateway.TaskWorking:
			// Answered: the gateway closes the step once the action ran.
			set(locales.StepYouAnswered(action))
			kind = stepYou
		case waiting:
			set(locales.StepWaiting(action))
		}
	case "approval_denied":
		switch {
		case waiting:
			set(locales.StepYouDenied(action))
		case isHandoff:
			set(locales.StepYouDeclined())
			sub = asked2(handoff)
		case isAsk:
			set(locales.StepYouSaidNo(asked))
		}
		if waiting || isHandoff || isAsk {
			kind = stepYou
		}
	case "settled":
		switch {
		case isHandoff:
			set(locales.StepYouHandedBack())
			sub, kind = asked2(handoff), stepYou
		case isAsk:
			set(locales.StepYouAgreed(asked))
			kind = stepYou
		}
	case "user_took_over":
		if waiting {
			set(upperFirst(action))
		}
		sub, kind = locales.StepNotDoneTookOver(), stepYou
	case "paused":
		sub = locales.StepNotDoneInControl()
	case "stopped":
		if waiting {
			set(upperFirst(action))
		}
		sub = locales.StepNotDoneStopped()
	case "stale":
		sub = locales.StepNotDoneStale()
	case "uncertain":
		// The gateway's line under it stays: an Always allow that let the
		// step run without asking.
		sub = withSub(locales.StepMayHaveHappened(), sub)
	case "expired":
		if waiting {
			set(upperFirst(action))
		}
		sub = locales.StepAllowedNotUsed()
	case "device_locked":
		sub = locales.StepPhoneLocked()
	case "device_offline":
		sub = locales.StepPhoneOffline()
	case "device_needs_setup":
		sub = locales.StepPhoneNeedsSetup()
	case "device_busy":
		sub = locales.StepPhoneBusy()
	case "lease_held", "scope_denied", "not_found", "unsupported", "invalid_argument", "internal":
		sub = locales.StepFailedCode(failureName(s.Status))
	}
	switch {
	case said:
	case waiting && kind != stepWait:
		text = upperFirst(action)
	default:
		text = stepText(text)
	}
	return text, sub, kind
}

// failures name the error codes a step can end with.
var failures = map[string]func() string{
	"lease_held": locales.StepCodeLeaseHeld, "scope_denied": locales.StepCodeScopeDenied,
	"not_found": locales.StepCodeNotFound, "unsupported": locales.StepCodeUnsupported,
	"invalid_argument": locales.StepCodeInvalidArgument, "internal": locales.StepCodeInternal,
}

func failureName(code string) string {
	if f := failures[code]; f != nil {
		return f()
	}
	return strings.ReplaceAll(code, "_", " ")
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// modeDesc says what asks in a permission mode; askRules is how many ask
// rules the person has.
func modeDesc(m policy.Mode, askRules int) string {
	switch m {
	case policy.ModeReadOnly:
		return locales.ModeReadOnlyDesc()
	case policy.ModeRules:
		return locales.ModeRulesDesc(askRules)
	case policy.ModeAuto:
		return locales.ModeAutoDesc()
	}
	return locales.ModeFullDesc()
}

// agentOf names the agent a need is from.
func agentOf(n gateway.NeedView) string {
	if n.Agent != "" {
		return n.Agent
	}
	return locales.AgentGeneric()
}

// agentRequestDetail is a New agent request's second line, with the time
// it was asked.
func agentRequestDetail(n gateway.NeedView) string {
	d := needDetail(n)
	if !n.Created.IsZero() {
		d = strings.TrimSpace(locales.SentencePair(d, locales.AgentRequestAskedAt(n.Created.Format("15:04"))))
	}
	return d
}

// joinList is names as a list in the app's language.
func joinList(names []string) string { return strings.Join(names, locales.ListSeparator()) }

// splitApps reads a field of apps: names separated by commas, including
// the full-width comma and the ideographic comma of Chinese text.
func splitApps(s string) []string {
	var out []string
	for _, a := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\uff0c' || r == '\u3001' }) {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// joinDot joins the parts that are not empty with " · ".
func joinDot(parts ...string) string {
	var out []string
	for _, s := range parts {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · ")
}

func nonEmpty(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

// answerWords say how the person answered a need: a title, what it means,
// and whether it was a yes.
func answerWords(n gateway.NeedView, d gateway.Decision, note string) (title, detail string, yes bool) {
	kind, app := n.Rule, n.App
	agent := agentOf(n)
	withNote := func(s string) string {
		if note != "" {
			return locales.PanelWithNote(s, note)
		}
		return s
	}
	switch {
	case n.Kind == gateway.NeedHandoff:
		return locales.PanelHandedBack(), withNote(locales.PanelHandedBackDetail(agent)), true
	case newAgentNeed(n) && d == gateway.Deny:
		return locales.PanelDenied(), locales.PanelAgentDenied(agent), false
	case newAgentNeed(n):
		return locales.PanelAllowed(), locales.PanelAgentAllowed(agent), true
	case n.Unblock && d != gateway.Deny:
		return locales.PanelAllowedTask(), locales.PanelUnblockedDetail(agent, nonEmpty(app, locales.PanelThisApp())), true
	}
	switch d {
	case gateway.AllowOnce:
		return locales.PanelAllowedOnce(), locales.PanelAllowedOnceDetail(), true
	case gateway.AllowTask:
		return locales.PanelAllowedTask(),
			locales.PanelAllowedTaskDetail(nonEmpty(ruleName(kind), locales.PanelActionsLikeThis()), nonEmpty(app, locales.PanelThisApp())), true
	case gateway.AllowAlways:
		detail = alwaysAllowedDetail(n)
		if detail == "" {
			detail = locales.PanelAlwaysAllowedDetail(nonEmpty(ruleName(kind), locales.PanelActionsLikeThis()), nonEmpty(app, locales.PanelThisApp()))
		}
		return locales.PanelAlwaysAllowed(), detail, true
	}
	if note != "" {
		return locales.PanelDenied(), locales.PanelDeniedDetailNote(agent, note), false
	}
	return locales.PanelDenied(), locales.PanelDeniedDetail(agent), false
}

func clampF(v, lo, hi float32) float32 {
	if hi < lo {
		return lo
	}
	return max(lo, min(v, hi))
}

func lastText(t gateway.TaskView) string {
	if len(t.Steps) == 0 {
		return ""
	}
	return t.Steps[len(t.Steps)-1].Text
}

// allowedLater reports whether the person allowed something after a
// denial, as when the agent fixed what they objected to.
func allowedLater(t gateway.TaskView) bool {
	seenDeny := false
	for _, s := range t.Steps {
		if strings.HasPrefix(s.Text, "You denied") || s.Status == "approval_denied" {
			seenDeny = true
		}
		if seenDeny && strings.HasPrefix(s.Text, "You allowed") {
			return true
		}
	}
	return false
}

// fileName keeps what a file name may hold.
func fileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 0x20 {
			return '-'
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return strings.TrimSpace(s)
}

// foundOnWiFi reports whether a phone waits for the person to say whether
// it is theirs.
func foundOnWiFi(d gateway.DeviceView) bool {
	return d.Status != gateway.DeviceOffline && d.Info.State == driver.StateNeedsSetup && d.Info.Setup == driver.SetupConfirmWiFi
}

// newPhone reports whether a phone Automan has not used waits for the
// person's Use or Ignore because adding new phones automatically is off.
func newPhone(d gateway.DeviceView) bool {
	return d.Status != gateway.DeviceOffline && d.Info.State == driver.StateNeedsSetup && d.Info.Setup == driver.SetupConfirmNew
}

// waitsForUse reports whether a phone waits for the person's Use or
// Ignore: found on Wi-Fi, or new.
func waitsForUse(d gateway.DeviceView) bool { return foundOnWiFi(d) || newPhone(d) }

// lostOnWiFi reports whether the computer's device service lost the phone on
// Wi-Fi though it is on the network (driver.SetupDeviceService).
func lostOnWiFi(d gateway.DeviceView) bool {
	return d.Info.State == driver.StateNeedsSetup && d.Info.Setup == driver.SetupDeviceService
}

// companionManualWhere says where a phone that does not let Automan turn the
// app's service on has its switch, for the maker's system (family, as the
// checkup read it). OriginOS 6's menus could not be checked, so its words
// describe the way rather than quote it.
func companionManualWhere(family string) string {
	if family == "vivo" {
		return locales.CheckCompanionManualVivo()
	}
	return locales.CheckCompanionManualOther()
}

// runCounts is what a conversation's last run did and used so far: the
// conversation's counts less its earlier runs'.
func runCounts(conv operator.Status) (steps int, cost float64, tokens int64) {
	steps, cost, tokens = conv.Steps, conv.Cost, conv.Tokens
	for _, x := range conv.Stretches[:max(0, len(conv.Stretches)-1)] {
		steps, cost, tokens = steps-x.Steps, cost-x.Cost, tokens-x.Tokens
	}
	return steps, cost, tokens
}

// Methods the gateway has beyond gateway.API. The client checks for them
// on the API value and leaves out what they back when they are missing,
// so gateway.API stays as it is. The signatures are internal/gateway's.
type (
	// screenWaker turns on the screen of a phone whose screen is off
	// without a lock screen (DeviceView.ScreenOff). It never unlocks.
	screenWaker interface {
		Wake(deviceID string) error
	}
	usbCapturer interface {
		SetUSBCapture(ctx context.Context, deviceID string, on bool) error
	}
	videoRechecker interface {
		RecheckVideo(ctx context.Context, deviceID string) error
	}
	mediaPather interface {
		MediaPath(ctx context.Context, id string) (string, error)
	}
	agentLister interface {
		Agents(ctx context.Context) ([]gateway.AgentView, error)
	}
	agentScoper interface {
		SetAgentScope(name string, scope gateway.Scope)
	}
	// agentModer sets an agent's permission mode, "" to follow the
	// default.
	agentModer interface {
		SetAgentMode(name string, m policy.Mode) error
	}
	historyWiper interface {
		WipeHistory(ctx context.Context) error
	}
	// taskDeleter deletes finished tasks, for Delete in a task's ⋯ menu in
	// Activity. It refuses a running one (gateway.ErrTaskRunning).
	taskDeleter interface {
		DeleteTasks(ctx context.Context, ids []string) error
	}
	// exemptionKeeper lists the person's Always allow answers for Settings ›
	// Safety, and takes them back.
	exemptionKeeper interface {
		Exemptions() []gateway.Exemption
		RemoveExemption(x gateway.Exemption) error
	}
	// rulesEditor reads and replaces the rules file's rules, for Settings ›
	// Safety › Rules. SetRules takes the rules the change was made from,
	// and refuses it (gateway.ErrRulesChanged) when rules.yaml was edited
	// by hand since.
	rulesEditor interface {
		Rules() gateway.RulesView
		SetRules(base, rules []gateway.RuleView) error
	}
	// fileProblemLister lists the rules files edited by hand that the
	// gateway cannot use, which Settings shows until they are fixed.
	fileProblemLister interface {
		FileProblems() []gateway.FileProblem
	}

	// Round three: pairing, the companion app, background displays,
	// recordings, retention and export.
	pairer interface {
		StartPairing(ctx context.Context) (driver.Pairing, error)
		PairWithCode(ctx context.Context, addr, code string) (driver.Info, error)
	}
	// wifiConnector connects a phone that paired but that Automan could not
	// find on the network, at the address it shows.
	wifiConnector interface {
		ConnectWiFi(ctx context.Context, addr string) (driver.Info, error)
	}
	companionInstaller interface {
		CompanionState(ctx context.Context, deviceID string) (driver.CompanionState, error)
		InstallCompanion(ctx context.Context, deviceID string) error
	}
	// companionReplacer reinstalls a phone's companion app signed with
	// another key, which deletes the app's data, once the person confirmed
	// it (companionDialog).
	companionReplacer interface {
		ReplaceCompanion(ctx context.Context, deviceID string) (driver.CompanionReplace, error)
	}
	// helperInstaller installs the iPhone helper from the window, on a Mac
	// with Xcode (helper.go).
	helperInstaller interface {
		CanInstallHelper() bool
		InstallHelper(ctx context.Context, deviceID, team string, progress func(driver.HelperStep)) error
	}
	backgroundSetter interface {
		SetBackground(deviceID string, on bool) error
		Background(deviceID string) bool
	}
	// unlockWindower opens and ends a phone's unlock window (#231): for 1,
	// 4, 8, 12 or 24 hours, agents' steps that find the phone locked have
	// Automan unlock it without asking (unlockwindow.go). Opening it asks the
	// person to confirm, as an unlock does; DeviceView.UnlockUntil says
	// when it ends.
	unlockWindower interface {
		OpenUnlockWindow(deviceID string, length time.Duration) error
		EndUnlockWindow(deviceID string) error
	}
	// connectionChooser is how Automan connects to a phone, for Settings ›
	// Phones: iPhones can go through CoreDevice or the WebDriverAgent helper.
	connectionChooser interface {
		Connections(ctx context.Context, deviceID string) (driver.Connections, error)
		SetConnection(deviceID, way string) error
	}
	// phoneDefaulter: phoneprefs.go.
	phoneDefaulter interface {
		PhoneDefaults() gateway.PhoneDefaults
		OwnSettings(deviceID string) []gateway.PhoneSetting
		SetDefaultBackground(v gateway.BackgroundDefault) error
		SetDefaultTraffic(on bool) error
		SetDefaultConnection(way string) error
		FollowDefault(deviceID string, s gateway.PhoneSetting) error
	}
	agentStreamer interface {
		AgentStream(ctx context.Context, deviceID string, opt driver.StreamOptions) (driver.Stream, error)
	}
	recordingFinder interface {
		Recordings(ctx context.Context, taskID string) ([]gateway.RecordingView, error)
	}
	recordingSetter interface {
		SetRecording(on bool)
	}
	recordingSizeSetter interface {
		SetSmallerRecordings(on bool)
	}
	retentionSetter interface {
		SetRetention(days int)
	}
	// recordingsDirChecker says why a folder cannot be Settings › Privacy ›
	// Recordings folder (gateway.ErrRecordingsDirInside), before the client
	// keeps it.
	recordingsDirChecker interface {
		CheckRecordingsDir(dir string) error
	}
	historyExporter interface {
		ExportHistory(ctx context.Context, taskIDs []string, dir string) (string, error)
	}
	// recordingPlayer plays a recording without a file, as fakes do; the
	// client plays the others' files with recording.Open.
	recordingPlayer interface {
		OpenRecording(ctx context.Context, rec gateway.RecordingView, from time.Duration) (driver.Stream, error)
	}
	// grouper is the gateway's groups and tags of phones (gateway.Gateway).
	grouper interface {
		Groups() []gateway.GroupView
		SaveGroup(ctx context.Context, id, name string) (gateway.GroupView, error)
		DeleteGroup(ctx context.Context, id string) error
		AddMembers(ctx context.Context, id string, devices []string) error
		RemoveMembers(ctx context.Context, id string, devices []string) error
		SetTags(ctx context.Context, deviceID string, tags []string) error
		ResolveGroup(id string) ([]string, error)
	}
)

var _ grouper = (*gateway.Gateway)(nil)

// groups are the gateway's groups, by name; none where it keeps none.
func (a *app) groups() []gateway.GroupView {
	g, ok := a.api.(grouper)
	if !ok {
		return nil
	}
	list := g.Groups()
	slices.SortFunc(list, func(x, y gateway.GroupView) int {
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return list
}

// groupNamed is the group with that id.
func (a *app) groupNamed(id string) (gateway.GroupView, bool) {
	for _, g := range a.groups() {
		if g.ID == id {
			return g, true
		}
	}
	return gateway.GroupView{}, false
}

// latestSubs is the latest attempt of each row of a batch task, by row,
// from 1; a row with none is the zero SubTask.
func latestSubs(j operator.Job) []operator.SubTask {
	n := len(j.Rows)
	for _, s := range j.Subs {
		n = max(n, s.Row)
	}
	out := make([]operator.SubTask, n)
	for _, s := range j.Subs {
		if s.Row >= 1 {
			out[s.Row-1] = s
		}
	}
	return out
}

// rowLabel is a row's number and name, or "Row N" when it has none.
func rowLabel(n int, s operator.SubTask) string {
	if s.Name == "" {
		return locales.DatasetsRowLabel(n)
	}
	return locales.JobsRowNamed(n, s.Name)
}
