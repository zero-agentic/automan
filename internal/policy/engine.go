package policy

import (
	"fmt"
	"strings"
	"sync"

	"github.com/zero-agentic/automan/internal/screen"
)

// Engine evaluates actions against the rules. It is safe for concurrent use.
type Engine struct {
	mu   sync.RWMutex
	file File
	apps *Apps
	// overrides is apps.yaml; extra holds apps added at run time.
	overrides AppOverrides
	extra     map[string]CategoryEntries

	// rules.yaml and apps.yaml as the engine last read or wrote them, what
	// Refresh has to report, and the files' version (disk.go).
	rulesDisk, appsDisk diskFile
	changes             []FileChange
	version             int
}

// New returns an engine for the given rules and app table. A nil table uses
// the bundled one.
func New(f File, apps *Apps) *Engine {
	if apps == nil {
		apps = BundledApps()
	}
	return &Engine{file: f, apps: apps, extra: map[string]CategoryEntries{}}
}

// Default returns an engine with the bundled rules and app table.
func Default() *Engine { return New(DefaultFile(), nil) }

// Rules returns every rule in evaluation order: Payments, the rules
// file's, then the built-in ones.
func (e *Engine) Rules() []Rule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.rulesLocked()
}

// AddApps puts apps into a category at run time, for tests and fake devices.
func (e *Engine) AddApps(cat string, entries CategoryEntries) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := e.extra[cat]
	x.IDs = append(x.IDs, entries.IDs...)
	x.Names = append(x.Names, entries.Names...)
	e.extra[cat] = x
	e.apps.Add(cat, entries)
}

// Categories returns the categories of an app.
func (e *Engine) Categories(app screen.App) []string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.apps.Categories(app)
}

// IsSystem reports whether the app is a launcher or system UI, which every
// scope and allow-list includes.
func (e *Engine) IsSystem(app screen.App) bool {
	return contains(e.Categories(app), CatSystem)
}

// ForgetDevice drops the Always allow answers about one phone, which the
// person removed from Automan, and saves the rules file.
func (e *Engine) ForgetDevice(deviceID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if deviceID == "" || !e.standsForLocked(deviceID) {
		return nil
	}
	if err := e.syncLocked(&e.rulesDisk); err != nil {
		return err
	}
	if !e.standsForLocked(deviceID) {
		return nil // a hand edit took it out meanwhile
	}
	xs := e.file.AlwaysAllow[:0:0]
	for _, x := range e.file.AlwaysAllow {
		if x.Device != deviceID {
			xs = append(xs, x)
		}
	}
	if len(xs) == 0 {
		xs = nil
	}
	e.file.AlwaysAllow = xs
	return e.saveRulesLocked()
}

// standsForLocked reports whether an Always allow answer names the device.
func (e *Engine) standsForLocked(deviceID string) bool {
	for _, x := range e.file.AlwaysAllow {
		if x.Device == deviceID {
			return true
		}
	}
	return false
}

// Blocked reports whether a deny rule blocks the whole app, and names the
// rule. The agent gets neither the screen nor the notifications of a blocked
// app, and its steps are not recorded.
func (e *Engine) Blocked(app screen.App) (rule string, blocked bool) {
	if app.ID == "" && app.Name == "" {
		return "", false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.blockedLocked(app)
}

// Evaluate decides one action by the deny floor, the scopes and every
// rule, without its mode or the person's answers: an Ask verdict goes
// through Settle.
func (e *Engine) Evaluate(in Input) Verdict {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if in.Op.AppChange() {
		return e.appChangeLocked(in)
	}

	app := in.App
	if in.Op == OpLaunch {
		app = in.Launch
	}
	if IsAutomanScreen(app) && !(in.Op == OpKey && in.Key == "home") {
		return Verdict{Decision: Deny, Rule: RuleAutomanApps,
			Reason: "Agents cannot open or act on Automan's own screen: it holds the person's approvals and Stop."}
	}
	cats := e.apps.Categories(app)
	kinds := detect(in, cats)
	press, presses := in.keyPress()
	if presses {
		for _, k := range detect(press, cats) {
			if !hasKind(kinds, k) {
				kinds = append(kinds, k)
			}
		}
	}
	system := contains(cats, CatSystem)

	credAsk := false
	if sign := credentialSignOf(in); sign != "" && !(in.Virtual && e.file.VirtualCredentials) {
		switch {
		case in.Virtual:
			return Verdict{Decision: Deny, Rule: RuleCredentials, Kinds: kinds,
				Reason: "Automan does not type into password or one-time-code fields unless the person allows it; call phone_handoff so the person can fill it. On a virtual phone the person may allow it in Automan's Settings › Safety." + credentialWhy(sign)}
		case !e.file.PhoneCredentials:
			return Verdict{Decision: Deny, Rule: RuleCredentials, Kinds: kinds,
				Reason: "Automan does not type into password or one-time-code fields unless the person allows it; call phone_handoff so the person can fill it. The person may allow it on phones in Automan's Settings › Safety, and then approves it in each app." + credentialWhy(sign)}
		case PhoneLockScreen(in, cats):
			return Verdict{Decision: Deny, Rule: RuleCredentials, Kinds: kinds,
				Reason: "This field may take the phone's own passcode, which Automan never types, whatever its settings; call phone_handoff so the person can enter it." + credentialWhy(sign)}
		}
		// A phone where the person allows it: the person approves, or
		// always allows it in this app.
		credAsk = true
	}
	if in.Op == OpLaunch && in.LaunchURL {
		if why, refused := LinkRefused(in.Link); refused {
			return Verdict{Decision: Deny, Rule: RuleUnsafeLinks, Kinds: kinds, Reason: why}
		}
		if why, refused := linkAppRefused(in.Link, app); refused {
			return Verdict{Decision: Deny, Rule: RuleUnsafeLinks, Kinds: kinds, Reason: why}
		}
	}
	if scoped(in) && !system && !appIn(app, in.ScopeApps) && !(in.Op == OpKey && in.Key == "home") {
		return Verdict{Decision: Deny, Rule: RuleAgentScope, Kinds: kinds, Scope: true,
			Reason: fmt.Sprintf("%s is outside this agent's scope.", appName(app))}
	}
	taskAsk := false
	if len(in.TaskApps) > 0 && !system && !appIn(app, in.TaskApps) {
		switch in.Op {
		case OpLaunch:
			return Verdict{Decision: Deny, Rule: RuleTaskApps, Kinds: kinds, Scope: true,
				Reason: fmt.Sprintf("%s is not in this task's app list (%s).", appName(app), strings.Join(in.TaskApps, ", "))}
		case OpType:
			taskAsk = true
		}
	}

	v := Verdict{Decision: Allow, Kinds: kinds}
	var asks []string
	classes := map[string]AskClass{}
	lift := in.AllowBlocked && !contains(cats, CatPasswords)
	for _, r := range e.rulesLocked() {
		if !r.matches(app, cats, kinds, in) && !(presses && r.matches(app, cats, kinds, press)) {
			continue
		}
		if lift && r.Decision == Deny && r.Match.appLevel() {
			continue // the person allowed this blocked app for the task
		}
		if r.Decision == Ask {
			asks = append(asks, r.Name)
			classes[r.Name] = ruleClass(r.Name)
		}
		if r.Decision > v.Decision || (v.Rule == "" && r.Decision == v.Decision && r.Decision != Allow) {
			v.Decision, v.Rule = r.Decision, r.Name
		}
	}
	if v.Rule != "" {
		v.Reason = reason(v, app)
	}
	if taskAsk {
		asks = append(asks, RuleTaskApps)
		classes[RuleTaskApps] = AskFixed
		if v.Decision < Ask {
			v.Decision, v.Rule = Ask, RuleTaskApps
			v.Reason = askReason(v, app)
		}
	}
	if credAsk && v.Decision <= Ask {
		// The credentials rule asks first, so the approval names it.
		asks = append([]string{RuleCredentials}, asks...)
		classes[RuleCredentials] = AskFixed
		v.Decision, v.Rule = Ask, RuleCredentials
		v.Reason = askReason(v, app)
	}
	if v.Decision == Ask {
		v.Asks, v.AskClasses = asks, classes
	}
	return evaluateStage(in, app, system, v)
}

// ruleClass is the class of a rule's ask: Payments, or the person's own.
func ruleClass(name string) AskClass {
	if name == RulePayments {
		return AskPayment
	}
	return AskPerson
}

// askReason explains an Ask verdict.
func askReason(v Verdict, app screen.App) string {
	switch v.Rule {
	case RuleInstall:
		return "Installing or updating an app from the computer needs the person's approval."
	case RuleUninstall:
		return "Uninstalling an app deletes its data on the phone and needs the person's approval."
	case RuleClear:
		return "Clearing an app's data deletes it on the phone and needs the person's approval."
	case RuleTaskApps:
		return fmt.Sprintf("Typing into %s, which is not in this task's app list.", appName(app))
	case RuleCredentials:
		return fmt.Sprintf("Typing into a password or one-time-code field in %s asks the person, who allows it on phones in Automan's Settings › Safety. Type only what the task gives you.", appName(app))
	}
	return reason(v, app)
}

func reason(v Verdict, app screen.App) string {
	switch {
	case v.Decision == Deny && len(v.Kinds) == 0:
		return fmt.Sprintf("%s is blocked by the rule %q.", appName(app), v.Rule)
	case len(v.Kinds) > 0:
		return fmt.Sprintf("The rule %q matched this action (%s).", v.Rule, kindList(v.Kinds))
	}
	return fmt.Sprintf("The rule %q matched this action.", v.Rule)
}

func appName(app screen.App) string {
	switch {
	case app.Name != "":
		return app.Name
	case app.ID != "":
		return app.ID
	}
	return "This app"
}

func (r Rule) matchesApp(app screen.App, cats []string) bool {
	m := r.Match
	if len(m.App) > 0 && !appIn(app, m.App) {
		return false
	}
	if len(m.Category) > 0 && !anyIn(cats, m.Category) {
		return false
	}
	return true
}

func (r Rule) matches(app screen.App, cats []string, kinds []Kind, in Input) bool {
	m := r.Match
	if !r.matchesApp(app, cats) {
		return false
	}
	// Whole-app rules never stop the agent from pressing Home to leave.
	if m.appLevel() && in.Op == OpKey && in.Key == "home" {
		return false
	}
	if len(m.Action) > 0 {
		ok := false
		for _, a := range m.Action {
			if Op(a) == in.Op || (Op(a) == OpTap && in.mayTap()) || hasKind(kinds, Kind(a)) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if len(m.Label) > 0 {
		if in.Target == nil {
			return false
		}
		l := strings.ToLower(in.Target.Label)
		ok := false
		for _, s := range m.Label {
			if s != "" && strings.Contains(l, strings.ToLower(s)) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// scoped reports whether the agent may use only the apps in in.ScopeApps.
func scoped(in Input) bool { return in.Scoped || len(in.ScopeApps) > 0 }

// appIn reports whether the app matches any entry, by id or by name.
func appIn(app screen.App, list []string) bool {
	id := clonePackage(app.ID)
	for _, x := range list {
		x = clonePackage(strings.TrimSpace(x))
		if x == "" {
			continue
		}
		if id != "" && (x == id || (strings.HasSuffix(x, "*") && strings.HasPrefix(id, strings.TrimSuffix(x, "*")))) {
			return true
		}
		if app.Name != "" && strings.EqualFold(x, app.Name) {
			return true
		}
	}
	return false
}

func anyIn(have, want []string) bool {
	for _, w := range want {
		if contains(have, w) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// FilterEvents removes notifications from blocked apps and masks one-time
// codes in the rest, and in toasts and dialogs, as the rules file says; a
// masked event keeps its text as it was in Unmasked.
func (e *Engine) FilterEvents(events []screen.Event) []screen.Event {
	return e.FilterEventsNamed(events, nil)
}

// FilterEventsNamed is FilterEvents with the display names of the apps
// that posted the notifications: name returns an app id's name, "" when it
// is not known, and may be nil. An app blocked by its name in Settings ›
// Safety, or by a name that says it is a bank, is matched by it as well as
// by its id.
func (e *Engine) FilterEventsNamed(events []screen.Event, name func(id string) string) []screen.Event {
	if len(events) == 0 {
		return events
	}
	e.mu.RLock()
	mask := e.file.MaskCodes == nil || *e.file.MaskCodes
	e.mu.RUnlock()
	out := make([]screen.Event, 0, len(events))
	for _, ev := range events {
		if ev.Kind == screen.EventNotification && e.NotificationBlocked(ev, name) {
			continue
		}
		if mask {
			if m := MaskCodes(ev.Text); m != ev.Text {
				ev.Text, ev.Unmasked = m, ev.Text
			}
		}
		out = append(out, ev)
	}
	return out
}

// NotificationBlocked reports whether a notification event comes from a
// blocked app: by its app's id and name (name may be nil, see
// FilterEventsNamed), or, when the driver could not tell the app, by the
// name that starts its text the way an iPhone's banners do ("Chase, Payment
// received").
func (e *Engine) NotificationBlocked(ev screen.Event, name func(id string) string) bool {
	if ev.Kind != screen.EventNotification {
		return false
	}
	if ev.App == "" {
		n, _, ok := strings.Cut(ev.Text, ", ")
		if !ok {
			return false
		}
		_, blocked := e.Blocked(screen.App{Name: strings.TrimSpace(n)})
		return blocked
	}
	// A driver that knows no id passes the app's name.
	app := screen.App{ID: ev.App, Name: ev.App}
	if name != nil {
		if n := strings.TrimSpace(name(ev.App)); n != "" {
			app.Name = n
		}
	}
	_, blocked := e.Blocked(app)
	return blocked
}

// clonePackage returns the package of an Android app clone's id
// ("com.tencent.mm@999", driver.CloneID), and any other id as it is: the
// rules judge a clone as the app it copies.
func clonePackage(id string) string {
	pkg, user, ok := strings.Cut(id, "@")
	if !ok || pkg == "" || user == "" || strings.Trim(user, "0123456789") != "" {
		return id
	}
	return pkg
}

// kindList joins kinds for a reason: "commit, payment".
func kindList(kinds []Kind) string {
	ks := make([]string, len(kinds))
	for i, k := range kinds {
		ks[i] = string(k)
	}
	return strings.Join(ks, ", ")
}

// credentialSignOf returns what makes the field a typing goes into a
// credential field (CredentialSign), or "" for anything else.
func credentialSignOf(in Input) string {
	if in.Op != OpType {
		return ""
	}
	return CredentialSign(in.Target)
}

// credentialWhy tells a refusal of the credentials rule what made the field
// one, without its text, so that a person can tell a wrong guess apart in
// a report (GitHub issue #67).
func credentialWhy(sign string) string {
	switch sign {
	case SignSecure:
		return " The phone marks this field as a secure one."
	case SignName:
		return " Automan took it for one by its name."
	case SignID:
		return " Automan took it for one by its identifier, which you do not see."
	}
	return ""
}
