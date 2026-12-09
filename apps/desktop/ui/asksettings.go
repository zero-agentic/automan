package ui

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// askState is Ask Automan's: the box under the thread that gives Automan's
// own agent a task (Options.Pilot, composer.go), and its part of Settings ›
// Agents. What the person writes is in the drafts (drafts.go).
type askState struct {
	// keys says which services have an API key saved, by the name it is
	// saved under (operator.Config.KeyName), once looked up off the main
	// thread.
	keys     map[string]bool
	checking map[string]bool
	// rechecked is when the last task that ended for want of a working
	// key ended, so that its note has the keychain asked once.
	rechecked time.Time

	// scroll brings Ask Automan's settings into view, from the box's setup
	// link.
	scroll bool

	// usage is what the model used in the last 30 days (PilotUsage), read
	// off the main thread at usageAt.
	usage     []hrt.UsageRow
	usageAt   time.Time
	usageBusy bool

	// The box's menus: its model, its reasoning, its permission mode, its
	// skills, what can go with the message and the context meter's
	// details; mq and sq are the searches of the models and the skills.
	model, reason, mode, skills, attach, meter bool
	mq, sq                                     string
	// fit is how much the toolbar gives up for the model's name to show
	// whole (toolbarFit), and laid the level of the last frame.
	fit, laid int
	// picking says the system's picker of pictures shows; sendMenu that
	// the send button's menu does. taking are the conversations whose
	// returned messages are being taken into their boxes.
	picking  bool
	sendMenu bool
	taking   map[string]bool
}

// modelName is a model as the person reads it: the name its provider
// gives it, or its ID.
func (a *app) modelName(service, model string) string {
	if i := a.prov.find(service); i >= 0 {
		if m, ok := a.prov.list[i].Model(model); ok {
			return m.Label()
		}
	}
	return model
}

// serviceLabel is a service as Settings names it, in the language shown.
func serviceLabel(s providers.Service) string {
	switch {
	case s.ID == providers.CustomOpenAI:
		return locales.SettingsAskServiceOpenAI()
	case s.ID == providers.CustomAnthropic:
		return locales.SettingsAskServiceAnthropic()
	case s.Region == providers.RegionChina:
		return locales.SettingsAskServiceRegion(s.Name, locales.SettingsAskRegionChina())
	case s.Region == providers.RegionGlobal:
		return locales.SettingsAskServiceRegion(s.Name, locales.SettingsAskRegionGlobal())
	}
	return s.Name
}

// askSettings is Ask Automan's part of Settings › Agents: whether the box
// shows, its model, agent and limits, and what the model used.
func (a *app) askSettings(c *mg.Context) {
	if a.opt.Pilot == nil {
		return
	}
	st := &a.ask
	s := &a.settings
	cfg := a.pilotConfig()
	col := mg.Column(c.Key("ask-settings")).Gap(10).Label(locales.AskTitle())
	if st.scroll {
		st.scroll = false
		col.ScrollIntoView()
	}
	col.Children(func() {
		settingsHeading(c, locales.AskTitle(), locales.SettingsAskIntro())
		group(c).Children(func() {
			a.toggleRow(c, "ask-on", locales.SettingsAskOn(), locales.SettingsAskOnDesc(), false, &s.AskAutoman)
			a.pilotModelRow(c)
			a.askAgentRow(c)
			a.askLimitRows(c, cfg)
		})
		a.askUsage(c)
	})
}

// askAgentRow chooses the definition Ask Automan's tasks run. It shows once
// the person has one of their own; one a task names that is gone shows too,
// so that it can be changed.
func (a *app) askAgentRow(c *mg.Context) {
	if a.opt.Pilot == nil || a.opt.Pilot.Definitions() == nil {
		return
	}
	a.readDefs()
	s := &a.settings
	names, builtin, own := a.agentNames()
	if !own && s.PilotAgent == "" {
		return
	}
	cur := nonEmpty(s.PilotAgent, builtin)
	if !slices.Contains(names, cur) {
		names = append(names, cur)
	}
	settingRow(c, locales.SettingsAskAgent(), "", false, func() {
		if mg.Select(c.Key("ask-agent"), &cur, names).Label(locales.SettingsAskAgent()).Changed() {
			s.PilotAgent = cur
			if cur == builtin {
				s.PilotAgent = ""
			}
			a.changed()
		}
	})
}

// agentNames are the operators to choose from, the built-in one's name, and
// whether the person has one of their own.
func (a *app) agentNames() (names []string, builtin string, own bool) {
	for _, d := range a.defs.list {
		if d.Kind != operator.KindOperator {
			continue
		}
		names = append(names, d.Name)
		own = own || !d.Builtin
		if d.Builtin && builtin == "" {
			builtin = d.Name
		}
	}
	return names, builtin, own
}

// keyKeep says where the key stays, in the system's words.
func keyKeep() string {
	switch runtime.GOOS {
	case "darwin":
		return locales.SettingsAskKeyKeepMac()
	case "windows":
		return locales.SettingsAskKeyKeepWindows()
	}
	return locales.SettingsAskKeyKeepOther()
}

// checkWait bounds a check from Settings: the request, and the keychain
// before it.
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

// usageRefresh is how often the client reads usage again.
const usageRefresh = 10 * time.Second

// usageRows are the rows of the last 30 days (PilotUsage), as last read;
// it reads them again off the main thread when they are old.
func (a *app) usageRows() ([]hrt.UsageRow, bool) {
	pu, ok := a.opt.Pilot.(PilotUsage)
	if !ok {
		return nil, false
	}
	st := &a.ask
	if !st.usageBusy && time.Since(st.usageAt) > usageRefresh {
		st.usageBusy = true
		since := time.Now().AddDate(0, 0, -29).Format(time.DateOnly)
		go func() {
			rows := pu.Usage(since)
			a.post(func() {
				st.usage, st.usageAt, st.usageBusy = rows, time.Now(), false
			})
		}()
	}
	return st.usage, true
}

// usageSince sums the rows of the days from since on.
func usageSince(rows []hrt.UsageRow, since string) hrt.UsageTotal {
	var in []hrt.UsageRow
	for _, r := range rows {
		if r.Day >= since {
			in = append(in, r)
		}
	}
	return hrt.Total(in)
}

// usageToday is what the model used today, for the box; false when
// nothing.
func (a *app) usageToday() (string, bool) {
	rows, ok := a.usageRows()
	if !ok {
		return "", false
	}
	t := usageSince(rows, time.Now().Format(time.DateOnly))
	if t.Tokens == 0 {
		return "", false
	}
	return amountText(t.Tokens, t.Cost, t.Unpriced), true
}

// amountText is tokens and, when some had known prices, what they cost:
// "48,210 tokens · US$0.214".
func amountText(tokens int64, cost float64, unpriced int64) string {
	s := locales.AskTokens(int(tokens))
	if unpriced < tokens {
		prec := 2
		if cost < 1 {
			prec = 3
		}
		s += " · " + locales.AskDollars(strconv.FormatFloat(cost, 'f', prec, 64))
	}
	return s
}

// usageDays is how many days of rows Usage lists one by one.
const usageDays = 7

// askUsage is what the model used: today, the last 7 and 30 days, and the
// last days by service and model.
func (a *app) askUsage(c *mg.Context) {
	rows, ok := a.usageRows()
	if !ok {
		return
	}
	p := pal(c)
	now := time.Now()
	subHeading(c, locales.SettingsAskUsage(), locales.SettingsAskUsageDesc())
	group(c).Label(locales.SettingsAskUsage()).Children(func() {
		periods := []struct {
			title string
			days  int
		}{{locales.DayToday(), 0}, {locales.SettingsAskUsageWeek(), 6}, {locales.SettingsAskUsageMonth(), 29}}
		for i, pr := range periods {
			t := usageSince(rows, now.AddDate(0, 0, -pr.days).Format(time.DateOnly))
			v := locales.SettingsAskUsageNone()
			if t.Tokens > 0 {
				v = amountText(t.Tokens, t.Cost, t.Unpriced)
			}
			settingRow(c, pr.title, "", i == len(periods)-1, func() {
				mg.Text(c, v).FontSize(fsSmall).TextColor(p.ink2).FontFeatures("tnum")
			})
		}
	})
	var days []string
	for _, r := range rows {
		if len(days) == 0 || days[len(days)-1] != r.Day {
			days = append(days, r.Day)
		}
	}
	if len(days) > usageDays {
		days = days[:usageDays]
	}
	if len(days) == 0 {
		return
	}
	group(c).Children(func() {
		for i, day := range days {
			t, err := time.ParseInLocation(time.DateOnly, day, time.Local)
			if err != nil {
				continue
			}
			groupRow(c, mg.Column(c).Gap(6), i == len(days)-1).Children(func() {
				mg.Text(c, dayLabel(t, now)).FontWeight(fwMedium)
				for _, r := range rows {
					if r.Day != day {
						continue
					}
					mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
						mg.Text(c, a.usageWho(r)).FontSize(fsSmall).TextColor(p.ink2).SingleLine().Grow(1).Shrink(1).MinWidth(0)
						mg.Text(c, locales.SettingsAskUsageRequests(r.Requests)+" · "+amountText(r.Tokens(), r.Cost, r.Unpriced)).
							FontSize(fsSmall).TextColor(p.ink2).FontFeatures("tnum").Shrink(0)
					})
				}
			})
		}
	})
}

// usageWho is the provider and model of a row: "DeepSeek · deepseek-flash".
func (a *app) usageWho(r hrt.UsageRow) string {
	who := r.Host
	if i := a.prov.find(r.Provider); i >= 0 {
		who = provName(a.prov.list[i])
	} else if svc, ok := providers.ServiceByID(r.Provider); ok && (who == "" || !svc.Custom) {
		who = serviceLabel(svc)
	}
	if who == "" {
		who = r.Provider
	}
	return who + " · " + a.modelName(r.Provider, r.Model)
}

// The limits Settings offers; one from the settings file that is not
// among them is offered too.
var (
	stepChoices   = []int{25, 50, 100, 200, 500}
	minuteChoices = []int{5, 10, 20, 30, 60}
	costChoices   = []float64{0.5, 1, 2, 5, 10}
)

func (a *app) askLimitRows(c *mg.Context, cfg operator.Config) {
	s := &a.settings
	limitRow(c, "ask-steps", locales.SettingsAskSteps(), locales.SettingsAskStepsDesc(), false,
		stepChoices, cfg.MaxSteps, func(v int) string { return locales.AskSteps(v) },
		func(v int) { s.PilotMaxSteps = v; a.changed() })
	limitRow(c, "ask-time", locales.SettingsAskTime(), locales.SettingsAskTimeDesc(), false,
		minuteChoices, int(cfg.MaxTime/time.Minute), func(v int) string { return locales.AskMinutes(v) },
		func(v int) { s.PilotMaxMinutes = v; a.changed() })
	desc := locales.SettingsAskCostDesc()
	if !cfg.Priced() {
		desc = locales.SettingsAskCostDescTokens()
	}
	limitRow(c, "ask-cost", locales.SettingsAskCost(), desc, true,
		costChoices, cfg.MaxCost, dollars,
		func(v float64) { s.PilotMaxCost = v; a.changed() })
}

// limitRow is a limit chosen from choices.
func limitRow[T comparable](c *mg.Context, key, title, desc string, last bool, choices []T, cur T, label func(T) string, set func(T)) {
	settingRow(c, title, desc, last, func() {
		if v, ok := limitSelect(c, key, title, choices, cur, label); ok {
			set(v)
		}
	})
}

// limitSelect is a select of choices, with cur among them, and the choice
// when the person changed it.
func limitSelect[T comparable](c *mg.Context, key, title string, choices []T, cur T, label func(T) string) (T, bool) {
	if !slices.Contains(choices, cur) {
		choices = append([]T{cur}, choices...)
	}
	labels := make([]string, len(choices))
	for i, v := range choices {
		labels[i] = label(v)
	}
	sel := label(cur)
	if mg.Select(c.Key(key), &sel, labels).Label(title).Changed() {
		if i := slices.Index(labels, sel); i >= 0 {
			return choices[i], true
		}
	}
	return cur, false
}
