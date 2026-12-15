package ui

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Settings › Safety › Rules: the rules file's rules, which the person adds,
// changes, moves and removes, and the rules Automan adds, read-only. The
// gateway checks and saves them in rules.yaml; the strictest matching rule
// wins. Removing or changing a rule that blocks asks the person first.

// named is an id the gateway uses and how the person reads it.
type named struct {
	id   string
	name func() string
}

// ruleActions are the actions a rule may match, in the form's order: the
// gateway's policy.Actions.
var ruleActionNames = []named{
	{"commit", locales.SettingsRulesActionCommit},
	{"payment", locales.SettingsRulesActionPayment},
	{"send_message", locales.SettingsRulesActionSendMessage},
	{"install_app", locales.SettingsRulesActionInstallApp},
	{"open_url", locales.SettingsRulesActionOpenURL},
	{"call", locales.SettingsRulesActionCall},
	{"change_setting", locales.SettingsRulesActionChangeSetting},
	{"tap", locales.SettingsRulesActionTap},
	{"type", locales.SettingsRulesActionType},
	{"swipe", locales.SettingsRulesActionSwipe},
	{"key", locales.SettingsRulesActionKey},
	{"launch", locales.SettingsRulesActionLaunch},
}

// ruleCategoryNames are the app categories a rule may match: the gateway's
// policy.Categories.
var ruleCategoryNames = []named{
	{"finance", locales.SettingsSafetyKindFinance},
	{"passwords", locales.SettingsSafetyKindPasswords},
	{"messaging", locales.SettingsSafetyKindMessaging},
	{"social", locales.SettingsSafetyKindSocial},
	{"stores", locales.SettingsSafetyKindStores},
	{"browsers", locales.SettingsSafetyKindBrowsers},
	{"phone", locales.SettingsSafetyKindPhone},
	{"settings", locales.SettingsSafetyKindSettings},
	{"system", locales.SettingsSafetyKindSystem},
	{"blocked", locales.RuleBlockedByYou},
}

func nameOf(list []named, id string) string {
	for _, n := range list {
		if n.id == id {
			return n.name()
		}
	}
	return id
}

// decisions are the form's choices, the strictest last: Allow cannot stop
// another rule asking, so it is the last offered.
var decisions = []named{
	{"ask", locales.SettingsRulesAsk},
	{"deny", locales.SettingsRulesDeny},
	{"allow", locales.SettingsRulesAllow},
}

// ruleSummary says what a rule matches: "Chatter · Commits, Sending
// messages · text “delete”".
func ruleSummary(r gateway.RuleView) string {
	if r.Name == "Blocked by you" && len(r.Categories) == 1 && r.Categories[0] == "blocked" && len(r.Apps)+len(r.Actions)+len(r.Labels) == 0 {
		return locales.SettingsRulesBlockedDesc()
	}
	var parts []string
	if len(r.Apps) > 0 {
		parts = append(parts, strings.Join(r.Apps, ", "))
	}
	names := func(list []named, ids []string) string {
		out := make([]string, len(ids))
		for i, id := range ids {
			out[i] = nameOf(list, id)
		}
		return strings.Join(out, ", ")
	}
	if len(r.Categories) > 0 {
		parts = append(parts, names(ruleCategoryNames, r.Categories))
	}
	if len(r.Actions) > 0 {
		parts = append(parts, names(ruleActionNames, r.Actions))
	}
	if len(r.Labels) > 0 {
		parts = append(parts, locales.SettingsRulesLabelsSummary(strings.Join(r.Labels, ", ")))
	}
	return strings.Join(parts, " · ")
}

// ruleForm is the form of a rule being added or changed.
type ruleForm struct {
	name, apps, labels string
	decision           string // "ask", "deny" or "allow"
	actions, cats      map[string]bool
	others             []string // categories the form does not list, as from apps.yaml
}

func newRuleForm(r gateway.RuleView) ruleForm {
	f := ruleForm{name: r.Name, apps: strings.Join(r.Apps, ", "), labels: strings.Join(r.Labels, ", "),
		decision: r.Decision, actions: map[string]bool{}, cats: map[string]bool{}}
	for _, a := range r.Actions {
		f.actions[a] = true
	}
	for _, c := range r.Categories {
		if slices.ContainsFunc(ruleCategoryNames, func(n named) bool { return n.id == c }) {
			f.cats[c] = true
		} else {
			f.others = append(f.others, c)
		}
	}
	return f
}

// rule is the form's rule.
func (f ruleForm) rule() gateway.RuleView {
	r := gateway.RuleView{Name: strings.TrimSpace(f.name), Apps: splitApps(f.apps), Labels: splitApps(f.labels), Decision: f.decision}
	if r.Decision == "" {
		r.Decision = "ask"
	}
	for _, a := range ruleActionNames {
		if f.actions[a.id] {
			r.Actions = append(r.Actions, a.id)
		}
	}
	for _, c := range ruleCategoryNames {
		if f.cats[c.id] {
			r.Categories = append(r.Categories, c.id)
		}
	}
	r.Categories = append(r.Categories, f.others...)
	return r
}

// safetyShared is what Settings › Safety keeps for other screens: the
// rules as the gateway last told them, which the mode menu counts the
// ask rules of (askRules).
type safetyShared struct {
	a     *app
	rules *mg.Signal[rulesNow]
	seq   int // counts the reads, so that a read a change overtook is dropped
}

// rulesNow is the rules as last read, and whether they were.
type rulesNow struct {
	view   gateway.RulesView
	loaded bool
}

func (s *safetyShared) init(a *app) {
	s.a = a
	s.rules = mg.NewSignalFunc(rulesNow{}, func(x, y rulesNow) bool { return x.loaded == y.loaded && reflect.DeepEqual(x.view, y.view) })
}

// readRules reads the rules again, off the main thread.
func (a *app) readRules() {
	ed, ok := a.api.(rulesEditor)
	if !ok {
		return
	}
	readOff(a, &a.safety.seq, ed.Rules, func(v gateway.RulesView) { a.safety.rules.Set(rulesNow{v, true}) })
}

// setRuleFile shows the rules file's rules as list, before the gateway
// read them back; a read under way has the old ones.
func (a *app) setRuleFile(list []gateway.RuleView) {
	r := a.safety.rules.Peek()
	r.view.File = list
	a.safety.rules.Set(r)
	a.safety.seq++
}

// askRules counts the person's ask rules, followed.
func (a *app) askRules() int {
	n := 0
	for _, r := range a.safety.rules.Get().view.File {
		if r.Decision == "ask" {
			n++
		}
	}
	return n
}

// rulesView is Settings › Safety › Rules while it shows: the form of the
// rule being added or changed, and a change waiting for the person's OK.
type rulesView struct {
	v  *settingsView
	a  *app
	ed rulesEditor

	saving *mg.Signal[bool]
	err    *mg.Signal[string] // why the last change of a row was not saved

	// editing is whether the form shows, on the rule edit (an index of the
	// file's rules, or their count for a new one), which had the name
	// editName, to find it again when the rules change.
	editing  *mg.Signal[bool]
	edit     *mg.Signal[int]
	editName string
	formErr  *mg.Signal[string]
	// The form's fields.
	name, apps, labels, decision *mg.Signal[string]
	actions, cats                map[string]*mg.Signal[bool]
	others                       []string

	// confirm holds a change that removes or changes a rule that blocks,
	// until the person confirms it, with the rules it was made from.
	confirm *mg.Signal[bool]
	gone    *mg.Signal[bool]   // removed rather than changed
	rule    *mg.Signal[string] // the rule it is about
	pending rulesChange
}

// rulesChange is a change of the rules: the rules it was made from, the
// rules it makes, the rule it is about, and whether it comes from the form.
type rulesChange struct {
	base, list []gateway.RuleView
	rule       string
	fromForm   bool
}

func (v *settingsView) newRulesView(ed rulesEditor) *rulesView {
	r := &rulesView{v: v, a: v.a, ed: ed, saving: mg.NewSignal(false), err: mg.NewSignal(""),
		editing: mg.NewSignal(false), edit: mg.NewSignal(0), formErr: mg.NewSignal(""),
		name: mg.NewSignal(""), apps: mg.NewSignal(""), labels: mg.NewSignal(""), decision: mg.NewSignal("ask"),
		actions: map[string]*mg.Signal[bool]{}, cats: map[string]*mg.Signal[bool]{},
		confirm: mg.NewSignal(false), gone: mg.NewSignal(false), rule: mg.NewSignal("")}
	for _, n := range ruleActionNames {
		r.actions[n.id] = mg.NewSignal(false)
	}
	for _, n := range ruleCategoryNames {
		r.cats[n.id] = mg.NewSignal(false)
	}
	return r
}

// file is the rules file's rules, followed.
func (r *rulesView) file() []gateway.RuleView { return r.a.safety.rules.Get().view.File }

// busy reports, followed, whether the rules cannot change now.
func (r *rulesView) busy() bool {
	return !r.a.safety.rules.Get().loaded || r.editing.Get() || r.saving.Get() || r.v.broken(rulesYAML)()
}

// open opens the form on the i-th rule, or on a new one with i the count
// of the file's rules.
func (r *rulesView) open(i int, rule gateway.RuleView) {
	f := newRuleForm(rule)
	r.name.Set(f.name)
	r.apps.Set(f.apps)
	r.labels.Set(f.labels)
	r.decision.Set(f.decision)
	for id, on := range r.actions {
		on.Set(f.actions[id])
	}
	for id, on := range r.cats {
		on.Set(f.cats[id])
	}
	r.others = f.others
	r.editName = ""
	if file := r.a.safety.rules.Peek().view.File; i < len(file) {
		r.editName = file[i].Name
	}
	r.edit.Set(i)
	r.formErr.Set("")
	r.editing.Set(true)
}

// form is the form's rule as filled in.
func (r *rulesView) form() ruleForm {
	f := ruleForm{name: r.name.Peek(), apps: r.apps.Peek(), labels: r.labels.Peek(), decision: r.decision.Peek(),
		actions: map[string]bool{}, cats: map[string]bool{}, others: r.others}
	for id, on := range r.actions {
		f.actions[id] = on.Peek()
	}
	for id, on := range r.cats {
		f.cats[id] = on.Peek()
	}
	return f
}

// rulesSection is Settings › Safety › Rules: the rules are read every
// listRefresh while they show, unless the form or a save holds them, and
// as the rules file is saved.
func (v *settingsView) rulesSection() {
	a := v.a
	ed, ok := a.api.(rulesEditor)
	if !ok {
		return
	}
	r := v.newRulesView(ed)
	readWhileShown(func() {
		if !a.safety.rules.Peek().loaded || !r.editing.Peek() && !r.saving.Peek() {
			a.readRules()
		}
	})
	mg.Watch(v.saved.Get, func(n, _ int) {
		if n > 0 {
			a.readRules()
		}
	})
	// The form follows its rule by name: a hand edit of rules.yaml may have
	// moved it. A rule that is gone is added when the form is saved.
	mg.WatchFunc(r.file, func(file, _ []gateway.RuleView) {
		if !r.editing.Peek() {
			return
		}
		i := slices.IndexFunc(file, func(x gateway.RuleView) bool { return r.editName != "" && x.Name == r.editName })
		if i < 0 {
			i = len(file)
		}
		r.edit.Set(i)
	}, func(x, y []gateway.RuleView) bool { return reflect.DeepEqual(x, y) })

	mg.Column().Style(s.Gap(10)).Label(locales.SettingsRules()).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.End)).Children(func() {
			settingsHeading(locales.SettingsRules(), locales.SettingsRulesIntro()).Style(s.Grow(1), s.MinWidth(0))
			r.commonRules()
			button(locales.SettingsRulesAdd(), btnOpt{small: true, icon: icPlus}).Disabled(r.busy).
				OnClick(func() { r.open(len(a.safety.rules.Peek().view.File), gateway.RuleView{Decision: "ask"}) })
		})
		subHeading(locales.SettingsRulesYours(), locales.SettingsRulesAskInRules())
		group().Children(func() {
			type shown struct {
				file           string
				loaded, adding bool
				edit           int
			}
			mg.DynamicOn(func() shown {
				rr := a.safety.rules.Get()
				editing, edit := r.editing.Get(), r.edit.Get()
				if !editing {
					edit = -1
				}
				return shown{fmt.Sprintf("%q", rr.view.File), rr.loaded, editing && edit >= len(rr.view.File), edit}
			}, func(sh shown) {
				file := a.safety.rules.Peek().view.File
				if sh.loaded && len(file) == 0 && sh.edit < 0 {
					groupRow(mg.Row().Style(s.Align(s.Center)), true).Children(func() {
						mg.Text(locales.SettingsRulesNone()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
					})
				}
				for i, rule := range file {
					if i == sh.edit {
						r.ruleForm()
						continue
					}
					r.ruleRow(file, i, rule, i == len(file)-1 && !sh.adding)
				}
				if sh.adding {
					r.ruleForm()
				}
			})
		})
		redText(r.err)
		subHeading(locales.SettingsRulesBuiltIn(), locales.SettingsRulesBuiltInDesc())
		group().Children(func() {
			type shown struct {
				builtIn string
				loaded  bool
			}
			mg.DynamicOn(func() shown {
				rr := a.safety.rules.Get()
				return shown{fmt.Sprintf("%q", rr.view.BuiltIn), rr.loaded}
			}, func(sh shown) {
				builtIn := a.safety.rules.Peek().view.BuiltIn
				for i, b := range builtIn {
					ruleLine(ruleName(b.Name), ruleSummary(b), func() string { return b.Decision }, i == len(builtIn)-1 && !sh.loaded, nil)
				}
				if sh.loaded {
					// With Allow passwords on phones on, the rule asks on phones
					// (and still refuses the phone's own passcode).
					phone := a.settings.Select(func(s *Settings) bool { return s.PhoneCredentials })
					ruleLine(locales.SettingsRulesCredentials(), locales.SettingsRulesCredentialsDesc(), func() string {
						if phone.Get() {
							return "ask"
						}
						return "deny"
					}, true, nil)
				}
			})
		})
	})
	mg.DynamicOn(r.gone.Get, func(gone bool) {
		title, ok := func() string { return locales.SettingsRulesWeakenTitle(r.rule.Get()) }, locales.SettingsChange()
		if gone {
			title, ok = func() string { return locales.SettingsRulesRemoveTitle(r.rule.Get()) }, locales.SettingsRulesRemoveConfirm()
		}
		mg.AlertDialog(r.confirm, title, locales.SettingsRulesWeakenMessage(),
			mg.AlertButton{Label: locales.SettingsCancel()},
			mg.AlertButton{Label: ok, OnClick: func() { r.save(r.pending) }})
	})
}

// commonRules is Add common rule and its menu of the rule templates
// (policy.Templates); one the rules have by its name is checked.
func (r *rulesView) commonRules() {
	button(locales.SettingsRulesAddCommon(), btnOpt{small: true, icon: icPlus}).Disabled(r.busy).
		PopoverMenuButton(func(m *mg.Menu) {
			view := r.a.safety.rules.Peek().view
			for _, t := range view.Templates {
				have := slices.ContainsFunc(view.File, func(f gateway.RuleView) bool { return strings.EqualFold(f.Name, t.Name) })
				name, desc := ruleName(t.Name), ruleSummary(t)
				it := m.Item(name).Checked(have).Disabled(have)
				if desc != name {
					it.Subtitle(desc)
				}
				it.OnClick(func() {
					file := r.a.safety.rules.Peek().view.File
					r.save(rulesChange{base: file, list: append(slices.Clone(file), t)})
				})
			}
		}, mg.PopoverMenuButtonOptions{Placement: mg.Placement{Align: s.End}})
}

// ruleLine is a rule's row: its name, what it matches, what it does, and
// controls at the end.
func ruleLine(name, summary string, decision func() string, last bool, controls func()) {
	groupRow(mg.Row().Style(s.Gap(sp3), s.Align(s.Center)), last).Children(func() {
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(name).Style(s.FontWeight(fwMedium))
			if summary != "" && summary != name {
				mg.Text(summary).Style(secondary, s.LineHeight(1.4))
			}
		})
		// What the rule does, as a chip in its color: allow, ask, block.
		is := func(d string) func() bool { return func() bool { return decision() == d } }
		mg.Text(func() string { return nameOf(decisions, decision()) }).
			Style(decisionChip, s.When(is("deny"), decisionDeny), s.When(is("ask"), decisionAsk))
		if controls != nil {
			controls()
		}
	})
}

var (
	decisionChip = s.Of(s.FontSize(fsCaption), s.FontWeight(fwSemibold), s.Padding(2, sp2), s.Radius(rSmall), s.NoShrink(true),
		s.TextColor(pal.green), s.Background(pal.green.Alpha(0.12)))
	decisionDeny = s.Of(s.TextColor(pal.red), s.Background(pal.redTint))
	decisionAsk  = s.Of(s.TextColor(pal.amber), s.Background(pal.amberTint))
)

// ruleRow is a rule of the file: Change, Move up and down, and Remove,
// which asks first for a rule that blocks.
func (r *rulesView) ruleRow(file []gateway.RuleView, i int, rule gateway.RuleView, last bool) {
	ruleLine(ruleName(rule.Name), ruleSummary(rule), func() string { return rule.Decision }, last, func() {
		mg.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			button(locales.SettingsChange(), btnOpt{small: true}).Label(locales.SettingsRulesChangeLabel(rule.Name)).Disabled(r.busy).
				OnClick(func() { r.open(i, rule) })
			iconButton(icChevU, locales.SettingsRulesMoveUp(rule.Name), locales.SettingsRulesMoveUpTip(), func() bool { return r.busy() || i == 0 }).
				OnClick(func() { r.save(rulesChange{base: file, list: moved(file, i, i-1)}) })
			iconButton(icChevD, locales.SettingsRulesMoveDown(rule.Name), locales.SettingsRulesMoveDownTip(), func() bool { return r.busy() || i == len(file)-1 }).
				OnClick(func() { r.save(rulesChange{base: file, list: moved(file, i, i+1)}) })
			iconButton(icX, locales.SettingsRulesRemove(rule.Name), locales.SettingsRulesRemoveTip(), r.busy).OnClick(func() {
				rest := slices.Delete(slices.Clone(file), i, i+1)
				ch := rulesChange{base: file, list: rest, rule: rule.Name}
				if rule.Decision == "deny" {
					r.ask(ch, true)
					return
				}
				r.save(ch)
			})
		})
	})
}

func moved(list []gateway.RuleView, from, to int) []gateway.RuleView {
	out := slices.Clone(list)
	out[from], out[to] = out[to], out[from]
	return out
}

// ruleForm is the form of the rule being added or changed.
func (r *rulesView) ruleForm() {
	field := func(label string, body func()) {
		mg.Column().Style(s.Gap(sp1)).Children(func() {
			mg.Text(label).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold))
			body()
		})
	}
	checks := func(list []named, on map[string]*mg.Signal[bool]) {
		mg.Row().Style(s.GapX(16), s.GapY(6), s.Wrap(true)).Children(func() {
			for _, n := range list {
				mg.Checkbox(on[n.id], n.name())
			}
		})
	}
	mg.Column().Style(ruleFormBox).Children(func() {
		field(locales.SettingsRulesName(), func() {
			mg.TextInput(r.name).Placeholder(locales.SettingsRulesNamePlaceholder()).AutoFocus().
				Label(locales.SettingsRulesName()).Style(s.MaxWidth(360))
		})
		field(locales.SettingsRulesDecision(), func() {
			ids := make([]string, len(decisions))
			for i, d := range decisions {
				ids[i] = d.id
			}
			name := func(id string) string { return nameOf(decisions, id) }
			choiceSelect(locales.SettingsRulesDecision(), ids, name, r.decision.Get, r.decision.Set).Style(s.MaxWidth(200))
			mg.Show(func() bool { return r.decision.Get() == "allow" }, func() {
				mg.Text(locales.SettingsRulesAllowHint()).Style(s.FontSize(fsSmall), s.TextColor(pal.amber))
			})
		})
		field(locales.SettingsRulesApps(), func() {
			mg.TextInput(r.apps).Placeholder(locales.SettingsRulesAppsPlaceholder()).Label(locales.SettingsRulesApps())
		})
		field(locales.SettingsRulesCategories(), func() { checks(ruleCategoryNames, r.cats) })
		field(locales.SettingsRulesActions(), func() { checks(ruleActionNames, r.actions) })
		field(locales.SettingsRulesLabels(), func() {
			mg.TextInput(r.labels).Placeholder(locales.SettingsRulesLabelsPlaceholder()).Label(locales.SettingsRulesLabels())
		})
		mg.Text(locales.SettingsRulesHowItMatches()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3))
		mg.Show(func() bool { return r.formErr.Get() != "" }, func() {
			mg.Text(r.formErr).Style(s.TextColor(pal.red)).Role(mg.RoleStatus)
		})
		mg.Row().Style(s.Gap(sp2), s.Justify(s.End)).Children(func() {
			button(locales.SettingsCancel(), btnOpt{}).Disabled(r.saving).OnClick(func() {
				r.editing.Set(false)
				r.formErr.Set("")
			})
			button(locales.SettingsSave(), btnOpt{kind: btnPrimary}).Disabled(func() bool { return r.saving.Get() || r.v.broken(rulesYAML)() }).
				OnClick(r.submit)
		})
	})
}

var ruleFormBox = s.Of(s.Gap(sp3), s.Padding(sp4), s.Margin(sp2, sp3), s.Radius(rCard-2), s.BorderWidth(1), s.BorderColor(pal.line2),
	s.Background(pal.panel))

// submit checks the form and saves the rules with it.
func (r *rulesView) submit() {
	rule := r.form().rule()
	view := r.a.safety.rules.Peek().view
	edit := r.edit.Peek()
	if msg := ruleProblem(view, rule, edit); msg != "" {
		r.formErr.Set(msg)
		return
	}
	list := slices.Clone(view.File)
	if edit < len(list) {
		old := list[edit]
		list[edit] = rule
		if old.Decision == "deny" && !sameMatch(old, rule) {
			r.ask(rulesChange{base: view.File, list: list, rule: old.Name, fromForm: true}, false)
			return
		}
	} else {
		list = append(list, rule)
	}
	r.save(rulesChange{base: view.File, list: list, fromForm: true})
}

// ruleProblem says what is wrong with the form's rule, in the person's
// words, or "". The gateway checks again.
func ruleProblem(view gateway.RulesView, r gateway.RuleView, edit int) string {
	if r.Name == "" {
		return locales.SettingsRulesErrName()
	}
	for i, o := range view.File {
		if i != edit && strings.EqualFold(o.Name, r.Name) {
			return locales.SettingsRulesErrNameTaken(r.Name)
		}
	}
	for _, o := range view.BuiltIn {
		if strings.EqualFold(o.Name, r.Name) || strings.EqualFold(ruleName(o.Name), r.Name) {
			return locales.SettingsRulesErrNameTaken(r.Name)
		}
	}
	if len(r.Apps)+len(r.Categories)+len(r.Actions)+len(r.Labels) == 0 {
		return locales.SettingsRulesErrMatch()
	}
	return ""
}

// sameMatch reports whether a change keeps a rule's decision and match:
// a rename, which weakens nothing.
func sameMatch(a, b gateway.RuleView) bool {
	return a.Decision == b.Decision && slices.Equal(a.Apps, b.Apps) && slices.Equal(a.Categories, b.Categories) &&
		slices.Equal(a.Actions, b.Actions) && slices.Equal(a.Labels, b.Labels)
}

// ask asks the person before a change that removes or changes a rule that
// blocks.
func (r *rulesView) ask(ch rulesChange, gone bool) {
	r.pending = ch
	r.rule.Set(ch.rule)
	r.gone.Set(gone)
	r.confirm.Set(true)
}

// save hands the rules to the gateway, with the rules the change was made
// from. A change from the form keeps the form open until the gateway took
// it; the list's own changes show at once. When rules.yaml was edited by
// hand since, nothing is saved: the list shows the file's rules, and the
// form stays open on the rule it changes, to save again.
func (r *rulesView) save(ch rulesChange) {
	a := r.a
	r.saving.Set(true)
	r.err.Set("")
	if !ch.fromForm {
		a.setRuleFile(ch.list)
	} else {
		a.safety.seq++ // a read under way has the old rules
	}
	a.async.Go(func() {
		err := r.ed.SetRules(ch.base, ch.list)
		a.post(func() {
			r.saving.Set(false)
			switch {
			case err != nil:
				msg := locales.SettingsRulesErrSave(err.Error())
				if errors.Is(err, gateway.ErrRulesChanged) {
					msg = locales.SettingsRulesErrChanged()
				}
				if ch.fromForm {
					r.formErr.Set(msg)
				} else {
					r.err.Set(msg)
				}
			case ch.fromForm:
				r.editing.Set(false)
				r.formErr.Set("")
				a.setRuleFile(ch.list)
			}
			// Read the rules back.
			a.readRules()
		})
	})
}
