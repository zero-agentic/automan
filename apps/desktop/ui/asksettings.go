package ui

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
	hrt "github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// Ask Automan's part of Settings › Agents: whether its box shows, its
// model, agent and limits, and what the models used.

// openAskSettings shows Ask Automan's part of Settings › Agents.
func (a *app) openAskSettings() {
	a.agentTab.Set(tabConnected)
	a.prov.scrollAsk.Set(true)
	a.openSettings(secAgents)
}

// setAsk makes model (provider/model) Ask Automan's model and l its
// thinking level, "" leaving each as it is.
func (a *app) setAsk(model string, l ai.ThinkingLevel) {
	st := a.settings.Peek()
	if model != "" && model != st.PilotModel || l != "" && l != st.PilotThinking {
		a.changeSettings(func(st *Settings) {
			if model != "" {
				st.PilotModel = model
			}
			if l != "" {
				st.PilotThinking = l
			}
		})
	}
}

// errClosing answers a change of the web console's while Automan closes.
var errClosing = errors.New("Automan is closing")

// modelName is a model as the person reads it: the name its provider
// gives it, or its ID; followed.
func (a *app) modelName(service, model string) string {
	if p, ok := a.prov.list.Get().Find(service); ok {
		if m, ok := p.Model(model); ok {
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
func (a *app) askSettings() {
	if a.opt.Pilot == nil {
		return
	}
	col := mg.Column().Style(s.Gap(10)).Label(locales.AskTitle())
	mg.Watch(a.prov.scrollAsk.Get, func(v, _ bool) {
		if v {
			col.ScrollIntoView(mg.ScrollIntoViewOptions{Align: s.Start})
			a.prov.scrollAsk.Set(false)
		}
	})
	col.Children(func() {
		settingsHeading(locales.AskTitle(), locales.SettingsAskIntro())
		group().Children(func() {
			a.settingToggle(locales.SettingsAskOn(), locales.SettingsAskOnDesc(), false, func(s *Settings) *bool { return &s.AskAutoman }, nil)
			a.pilotModelRow()
			a.rpaModelRow(locales.SettingsRPAModel(), func(s *Settings) string { return s.RPAModel }, func(s *Settings, v string) { s.RPAModel = v })
			a.rpaModelRow(locales.SettingsVerifierModel(), func(s *Settings) string { return s.VerifierModel }, func(s *Settings, v string) { s.VerifierModel = v })
			a.askAgentRow()
			a.askLimitRows()
		})
		a.askUsage()
	})
	a.memorySettings()
}

// rpaModelRow picks an optional provider/model override for guided
// flows or visual verification; empty reuses the main model (Decision W3).
func (a *app) rpaModelRow(label string, get func(*Settings) string, set func(*Settings, string)) {
	chosen := a.settings.Select(get)
	type opts struct {
		refs string // NUL-separated refs; "" first means default (main model)
	}
	choices := mg.NewMemo(func() opts { return opts{refs: strings.Join(a.overrideChoices(chosen.Get()), "\x00")} })
	nameOf := func(ref string) string { return a.overrideName(ref, locales.SettingsModelMainDefault()) }
	mg.DynamicOn(choices.Get, func(o opts) {
		items := strings.Split(o.refs, "\x00")
		if len(items) <= 1 && chosen.Peek() == "" {
			return
		}
		settingRow(label, "", false, func() {
			choiceSelect(label, items, nameOf, chosen.Get, func(v string) {
				a.changeSettings(func(s *Settings) { set(s, v) })
			})
		})
	})
}

// overrideChoices are the models a model override may pick, as refs after
// "", the default; cur is among them though it is no longer pickable.
func (a *app) overrideChoices(cur string) []string {
	refs := []string{""}
	for _, g := range a.pickable() {
		for _, m := range g.Models {
			refs = append(refs, models.Ref{Provider: g.ID, Model: m.ID}.String())
		}
	}
	if cur != "" && !slices.Contains(refs, cur) {
		refs = append(refs, cur)
	}
	return refs
}

// overrideName is a model override's ref as its choice says it: dflt for "".
func (a *app) overrideName(ref, dflt string) string {
	if ref == "" {
		return dflt
	}
	r := models.ParseRef(ref)
	if p, ok := a.prov.list.Peek().Find(r.Provider); ok {
		if m, ok := p.Model(r.Model); ok {
			return ProviderName(p) + " · " + m.Label()
		}
	}
	return ref
}

// askAgentRow chooses the definition Ask Automan's tasks run. It shows once
// the person has one of their own; one a task names that is gone shows too,
// so that it can be changed. The definitions are read while it shows.
func (a *app) askAgentRow() {
	store := a.opt.Pilot.Definitions()
	if store == nil {
		return
	}
	defs := mg.NewSignalFunc[[]operator.Definition](nil, nil)
	readWhileShown(func() {
		list, _ := store.List()
		defs.Set(list)
	})
	type agents struct {
		names   string // the names, with a NUL between
		builtin string
		show    bool
	}
	chosen := a.settings.Select(func(s *Settings) string { return s.PilotAgent })
	pick := mg.NewMemo(func() agents {
		names, builtin, own := agentNames(defs.Get())
		cur := chosen.Get()
		if !own && cur == "" {
			return agents{}
		}
		if cur != "" && !slices.Contains(names, cur) {
			names = append(names, cur)
		}
		return agents{names: strings.Join(names, "\x00"), builtin: builtin, show: true}
	})
	mg.DynamicOn(pick.Get, func(ag agents) {
		if !ag.show {
			return
		}
		cur := func() string { return nonEmpty(chosen.Get(), ag.builtin) }
		settingRow(locales.SettingsAskAgent(), "", false, func() {
			choiceSelect(locales.SettingsAskAgent(), strings.Split(ag.names, "\x00"), func(n string) string { return n }, cur, func(name string) {
				if name == ag.builtin {
					name = ""
				}
				a.changeSettings(func(s *Settings) { s.PilotAgent = name })
			})
		})
	})
}

// agentNames are the operators to choose from, the built-in one's name, and
// whether the person has one of their own.
func agentNames(defs []operator.Definition) (names []string, builtin string, own bool) {
	for _, d := range defs {
		if !d.HasPhone() {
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

// usageRefresh is how often the client reads usage again while it shows.
const usageRefresh = 10 * time.Second

// readUsage reads the rows of the last 30 days (PilotUsage) off the main
// thread, unless a read is under way.
func (a *app) readUsage() {
	pu, ok := a.opt.Pilot.(PilotUsage)
	p := &a.prov
	if !ok || p.usageBusy {
		return
	}
	p.usageBusy = true
	since := time.Now().AddDate(0, 0, -29).Format(time.DateOnly)
	a.async.Go(func() {
		rows := pu.Usage(since)
		a.post(func() {
			p.usage.Set(rows)
			p.usageAt, p.usageBusy = time.Now(), false
		})
	})
}

// followUsage reads the usage as the component making it shows, when it
// is old, and every usageRefresh while it shows.
func (a *app) followUsage() {
	c := mg.Current()
	n := mg.NewSignal(0)
	mg.Watch(n.Get, func(i, _ int) {
		if time.Since(a.prov.usageAt) > usageRefresh || i > 0 {
			a.readUsage()
		}
		mg.OnCleanup(c.After(usageRefresh, func() { n.Set(i + 1) }))
	})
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

// usageToday is what the model used today, followed, for the box; false
// when nothing.
func (a *app) usageToday() (string, bool) {
	if _, ok := a.opt.Pilot.(PilotUsage); !ok {
		return "", false
	}
	t := usageSince(a.prov.usage.Get(), time.Now().Format(time.DateOnly))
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

// usageDay is a day of Usage, as a row of its group.
type usageDay struct {
	day  string
	last bool
}

// askUsage is what the model used: today, the last 7 and 30 days, and the
// last days by service and model.
func (a *app) askUsage() {
	if _, ok := a.opt.Pilot.(PilotUsage); !ok {
		return
	}
	a.followUsage()
	rows := a.prov.usage
	subHeading(locales.SettingsAskUsage(), locales.SettingsAskUsageDesc())
	group().Label(locales.SettingsAskUsage()).Children(func() {
		periods := []struct {
			title string
			days  int
		}{{locales.DayToday(), 0}, {locales.SettingsAskUsageWeek(), 6}, {locales.SettingsAskUsageMonth(), 29}}
		for i, pr := range periods {
			settingRow(pr.title, "", i == len(periods)-1, func() {
				mg.Text(func() string {
					t := usageSince(rows.Get(), time.Now().AddDate(0, 0, -pr.days).Format(time.DateOnly))
					if t.Tokens == 0 {
						return locales.SettingsAskUsageNone()
					}
					return amountText(t.Tokens, t.Cost, t.Unpriced)
				}).Style(secondary, s.FontFeatures("tnum"))
			})
		}
	})
	days := mg.NewMemoFunc(func() []usageDay {
		var out []usageDay
		for _, r := range rows.Get() {
			if len(out) == 0 || out[len(out)-1].day != r.Day {
				out = append(out, usageDay{day: r.Day})
			}
		}
		if len(out) > usageDays {
			out = out[:usageDays]
		}
		if n := len(out); n > 0 {
			out[n-1].last = true
		}
		return out
	}, slices.Equal)
	mg.Show(func() bool { return len(days.Get()) > 0 }, func() {
		group().Children(func() {
			mg.For(days, func(d usageDay) usageDay { return d }, func(d usageDay) {
				t, err := time.ParseInLocation(time.DateOnly, d.day, time.Local)
				if err != nil {
					return
				}
				of := mg.NewMemoFunc(func() []hrt.UsageRow {
					return slices.DeleteFunc(slices.Clone(rows.Get()), func(r hrt.UsageRow) bool { return r.Day != d.day })
				}, slices.Equal)
				groupRow(mg.Column().Style(s.Gap(6)), d.last).Children(func() {
					mg.Text(dayLabel(t, time.Now())).Style(s.FontWeight(fwMedium))
					mg.For(of, func(r hrt.UsageRow) string { return r.Provider + "\x00" + r.Host + "\x00" + r.Model }, func(r hrt.UsageRow) {
						mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
							mg.Text(func() string { return a.usageWho(r) }).Style(secondary, s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
							mg.Text(locales.SettingsAskUsageRequests(r.Requests)+" · "+amountText(r.Tokens(), r.Cost, r.Unpriced)).
								Style(secondary, s.FontFeatures("tnum"), s.NoShrink(true))
						})
					})
				})
			})
		})
	})
}

// usageWho is the provider and model of a row, followed: "DeepSeek ·
// deepseek-flash".
func (a *app) usageWho(r hrt.UsageRow) string {
	who := r.Host
	if p, ok := a.prov.list.Get().Find(r.Provider); ok {
		who = ProviderName(p)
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

// askLimitRows are the limits of each task: steps, minutes and dollars.
func (a *app) askLimitRows() {
	cfg := func() operator.Config { return a.settings.Get().PilotConfig(a.prov.list.Get()) }
	now := a.settings.Peek().PilotConfig(a.prov.list.Peek())
	limitRow(locales.SettingsAskSteps(), locales.SettingsAskStepsDesc, false,
		stepChoices, now.MaxSteps, func() int { return cfg().MaxSteps }, func(v int) string { return locales.AskSteps(v) },
		func(v int) { a.changeSettings(func(s *Settings) { s.PilotMaxSteps = v }) })
	limitRow(locales.SettingsAskTime(), locales.SettingsAskTimeDesc, false,
		minuteChoices, int(now.MaxTime/time.Minute), func() int { return int(cfg().MaxTime / time.Minute) },
		func(v int) string { return locales.AskMinutes(v) },
		func(v int) { a.changeSettings(func(s *Settings) { s.PilotMaxMinutes = v }) })
	costDesc := func() string {
		if !cfg().Priced() {
			return locales.SettingsAskCostDescTokens()
		}
		return locales.SettingsAskCostDesc()
	}
	limitRow(locales.SettingsAskCost(), costDesc, true,
		costChoices, now.MaxCost, func() float64 { return cfg().MaxCost }, dollars,
		func(v float64) { a.changeSettings(func(s *Settings) { s.PilotMaxCost = v }) })
}

// limitRow is a limit chosen from choices, with the one now among them.
func limitRow[T comparable](title string, desc func() string, last bool, choices []T, now T, cur func() T, label func(T) string, set func(T)) {
	if !slices.Contains(choices, now) {
		choices = append([]T{now}, choices...)
	}
	groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), last).Children(func() {
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(title).Style(s.FontWeight(fwMedium))
			mg.Text(desc).Style(secondary, s.LineHeight(1.4))
		})
		choiceSelect(title, choices, label, cur, set)
	})
}
