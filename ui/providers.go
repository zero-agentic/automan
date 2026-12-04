package ui

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/secret"
)

// PilotModels is a Pilot that can ask a provider which models it offers,
// as operator.Runner.ListModels does. ListModels blocks; the client calls it
// off the main thread.
type PilotModels interface {
	ListModels(ctx context.Context, cfg operator.Config) ([]string, error)
}

// provState is Settings › Providers, and the model picker of Ask Automan.
type provState struct {
	store *models.Store
	list  models.List
	gen   int // bumped on each save

	sel string // the provider shown
	q   string // the list's search
	mq  string // the search of the models shown

	// The API key being typed, shown or not, and why it was not saved.
	keyEdit bool
	key     string
	keyShow bool
	keyBusy bool
	keyErr  string
	keyGen  int

	url    string // the address being typed, of the provider urlFor
	urlFor string
	urlErr string

	adding   bool   // the field that adds a model shows
	newModel string // what is typed in it
	fetching map[string]bool

	gear     string    // the model whose prices show
	prices   [4]string // and what is typed in them (rateList)
	priceErr string

	// confirm is the question shown: confirmKey, confirmOff, confirmRemove,
	// or confirmModel and a model's ID.
	confirm string

	// The checks: the last of each provider, of each model by
	// provider and model, and the model being checked of each provider.
	checks   map[string]provCheck
	mchecks  map[string]ai.CheckResult
	checkRun map[string]string

	testOpen bool   // the menu that checks one model
	tq       string // its search
	more     bool   // the ⋯ menu of a provider the person added

	add    addProvForm
	rename renameForm

	// The model picker of Ask Automan.
	pickOpen bool
	pq       string
}

// provCheck is how a provider's last check went, and with which model.
type provCheck struct {
	res   ai.CheckResult
	model string
	at    time.Time
}

// addProvForm is Add Provider.
type addProvForm struct {
	open           bool
	name, url, key string
	api            int // of models.APIs
	show           bool
	err            string
	gen            int
}

// renameForm renames a provider the person added.
type renameForm struct {
	open bool
	id   string
	name string
	gen  int
}

const (
	confirmKey    = "key"
	confirmOff    = "off"
	confirmRemove = "remove"
	confirmModel  = "model:"
)

// apiNames are the names of models.APIs, as the services name them.
var apiNames = map[ai.API]string{
	ai.APIOpenAICompletions: "OpenAI Chat Completions",
	ai.APIOpenAIResponses:   "OpenAI Responses",
	ai.APIAnthropicMessages: "Anthropic Messages",
}

func (st *provState) init(store *models.Store) {
	if store == nil {
		store, _ = models.Open("", nil)
	}
	st.store, st.list = store, store.List()
	st.fetching, st.checks, st.mchecks, st.checkRun = map[string]bool{}, map[string]provCheck{}, map[string]ai.CheckResult{}, map[string]string{}
	if len(st.list) > 0 {
		st.sel = st.list[0].ID
		if e := st.list.Enabled(); len(e) > 0 {
			st.sel = e[0].ID
		}
	}
}

// find is the index of a provider in the list, -1 when it is gone.
func (st *provState) find(id string) int {
	return slices.IndexFunc(st.list, func(p models.Provider) bool { return p.ID == id })
}

// saveProviders keeps the list, writing it off the main thread.
func (a *app) saveProviders() {
	st := &a.prov
	st.gen++
	gen, l := st.gen, st.list.Clone()
	go func() {
		if err := st.store.Save(gen, l); err != nil {
			a.post(func() { a.toasts = append(a.toasts, locales.SettingsErrSave(err.Error())) })
		}
	}()
}

// modelConfig is the operator.Config of a model, without limits.
func modelConfig(m ai.Model) operator.Config {
	return operator.Config{Provider: m.Provider, API: m.API, Model: m.ID, BaseURL: m.BaseURL, Price: m.Cost}
}

// provName is a provider as Settings names it.
func provName(p models.Provider) string {
	if p.Custom() {
		return p.Name
	}
	s, ok := p.Service()
	if !ok {
		return p.ID
	}
	return serviceLabel(s)
}

// provShortName is a provider's name without its region, which a tag
// says beside it.
func provShortName(p models.Provider) string {
	if s, ok := p.Service(); ok {
		return s.Name
	}
	return p.Name
}

// provIcon is a provider's logo on a tile, or bare beside a line of
// text, and the letter of its name when it has no logo.
func provIcon(c *mg.Context, pr models.Provider, size, radius, font float32) mg.Element {
	logo := providerLogos[pr.ID]
	if logo == nil {
		return appIcon(c, provShortName(pr), size, radius, font, "")
	}
	p := pal(c)
	if size < 24 {
		return mg.Image(c, logo).Size(size, size).TextColor(p.ink).Shrink(0)
	}
	b := mg.Box(c).Size(size, size).Radius(radius).Background(p.card).Border(1, p.line).Center().Shrink(0)
	b.TextColor(p.ink).Children(func() {
		mg.Image(c, logo).Size(size*0.6, size*0.6)
	})
	return b
}

// provRegion is the tag of a provider with one entry for mainland China and
// one for elsewhere.
func provRegion(p models.Provider) string {
	s, _ := p.Service()
	switch s.Region {
	case providers.RegionChina:
		return locales.SettingsAskRegionChina()
	case providers.RegionGlobal:
		return locales.SettingsAskRegionGlobal()
	}
	return ""
}

// provLocal reports whether a provider runs on the person's computer.
func provLocal(p models.Provider) bool {
	s, ok := p.Service()
	return ok && s.Local
}

// provKey reports whether the provider has the key it needs: always for one
// that needs none. known is false while the keychain has not answered.
func (a *app) provKey(p models.Provider) (has, known bool) {
	if p.KeyOptional() {
		return true, true
	}
	return a.askKey(p.KeyName())
}

// provUsable reports whether a provider's models may be picked: it is on,
// has its key and did not fail its last check.
func (a *app) provUsable(p models.Provider) bool {
	has, known := a.provKey(p)
	ck, checked := a.prov.checks[p.ID]
	return p.On && (has || !known) && !(checked && !ck.res.OK)
}

// The states of a provider, for its dot and its badge.
type provStateKind int

const (
	provOff provStateKind = iota
	provWarn
	provBad
	provOK
	provRunning
)

// provStatus is a provider's state, in words and in kind.
func (a *app) provStatus(p models.Provider) (string, provStateKind) {
	has, known := a.provKey(p)
	switch {
	case !p.On && (has || !known || p.KeyOptional()):
		return locales.ProvidersStateOff(), provOff
	case !p.On:
		return locales.ProvidersStateNotSet(), provOff
	case known && !has:
		return locales.ProvidersStateNoKey(), provWarn
	case a.prov.checkRun[p.ID] != "":
		return locales.ProvidersStateChecking(), provRunning
	}
	if ck, ok := a.prov.checks[p.ID]; ok && !ck.res.OK {
		return locales.ProvidersStateFailed(), provBad
	}
	if !slices.ContainsFunc(p.Models, func(m models.Model) bool { return m.On }) {
		return locales.ProvidersStateNoModel(), provWarn
	}
	return locales.ProvidersStateReady(), provOK
}

// pilotRef is the model Ask Automan picked.
func (a *app) pilotRef() models.Ref { return models.ParseRef(a.settings.PilotModel) }

// inUse reports whether Ask Automan uses the provider, and the model when
// one is given.
func (a *app) inUse(p models.Provider, model string) bool {
	r := a.pilotRef()
	return r.Provider == p.ID && r.Model != "" && (model == "" || r.Model == model)
}

// pickOK reports whether Ask Automan's model can be used: it resolves, and
// its provider is usable.
func (a *app) pickOK() bool {
	r := a.pilotRef()
	if _, ok := a.prov.list.Resolve(r); !ok {
		return false
	}
	i := a.prov.find(r.Provider)
	return i >= 0 && a.provUsable(a.prov.list[i])
}

// pickable are the providers whose models may be picked, with only those
// models.
func (a *app) pickable() []models.Provider {
	var out []models.Provider
	for _, p := range a.prov.list.Enabled() {
		if a.provUsable(p) {
			out = append(out, p)
		}
	}
	return out
}

// ratesOf is what m costs a million tokens of each kind now, at the rates
// of a short request; ok is false when its prices are unknown.
func ratesOf(m ai.Model) (r ai.ModelCostRates, ok bool) {
	at := time.Now()
	if _, ok = ai.CalculateCost(m, at, ai.Usage{}); !ok {
		return r, false
	}
	per := func(u ai.Usage) float64 {
		v, _ := ai.CalculateCost(m, at, u)
		return math.Round(v*1e12) / 1e6
	}
	return ai.ModelCostRates{Input: per(ai.Usage{Input: 1}), Output: per(ai.Usage{Output: 1}),
		CacheRead: per(ai.Usage{CacheRead: 1}), CacheWrite: per(ai.Usage{CacheWrite: 1})}, true
}

// defaultRates is what Automan knows a model costs.
func defaultRates(m ai.Model) (ai.ModelCostRates, bool) {
	m.Cost = nil
	return ratesOf(providers.Normalize(m))
}

// modelInfo is a provider's model with what the catalog knows of it, and
// the person's price.
func modelInfo(p models.Provider, m models.Model) ai.Model { return providers.Normalize(p.LLM(m)) }

// modelRates is what a model costs: what the person said, or what Automan
// knows.
func modelRates(p models.Provider, m models.Model) (ai.ModelCostRates, bool) {
	return ratesOf(modelInfo(p, m))
}

// priceText is a model's prices, or that they are unknown; empty for a
// model on the person's computer.
func priceText(p models.Provider, m models.Model) string {
	if r, ok := modelRates(p, m); ok {
		return locales.ProvidersPriceLine(usd(r.Input), usd(r.Output))
	}
	if provLocal(p) {
		return ""
	}
	return locales.ProvidersPriceUnknown()
}

func usd(v float64) string { return locales.AskDollars(strconv.FormatFloat(v, 'f', -1, 64)) }

// openProvider shows a provider in Settings › Providers.
func (a *app) openProvider(id string) {
	a.page, a.set.sec = pageSettings, secProviders
	a.selectProvider(id)
}

// selectProvider shows a provider, leaving what was typed for another.
func (a *app) selectProvider(id string) {
	st := &a.prov
	if st.sel == id {
		return
	}
	st.sel = id
	st.mq, st.keyEdit, st.key, st.keyShow, st.keyErr = "", false, "", false, ""
	st.urlFor, st.urlErr, st.adding, st.newModel, st.gear, st.priceErr = "", "", false, "", "", ""
	st.confirm, st.testOpen, st.more = "", false, false
}

// runProviderCheck checks a model of a provider off the main thread
// (PilotChecker): model, or the one Ask Automan uses, the first on, or
// the first.
func (a *app) runProviderCheck(id, model string) {
	ck, ok := a.opt.Pilot.(PilotChecker)
	st := &a.prov
	i := st.find(id)
	if !ok || i < 0 {
		return
	}
	p := st.list[i]
	if model == "" {
		r := a.pilotRef()
		for _, m := range p.Models {
			if model == "" && m.On || r.Provider == id && r.Model == m.ID && m.On {
				model = m.ID
			}
		}
		if model == "" && len(p.Models) > 0 {
			model = p.Models[0].ID
		}
	}
	m, ok := p.Model(model)
	if !ok {
		return
	}
	cfg := modelConfig(p.LLM(m))
	st.checkRun[id] = model
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), checkWait)
		defer cancel()
		r := ck.Check(ctx, cfg)
		a.post(func() {
			if st.checkRun[id] != model {
				return // another check started since
			}
			delete(st.checkRun, id)
			st.checks[id] = provCheck{res: r, model: model, at: time.Now()}
			st.mchecks[id+"\n"+model] = r
			if r.Problem == ai.CheckNoKey || r.Problem == ai.CheckBadKey {
				a.forgetKey(cfg.KeyName())
			}
			a.ask.usageAt = time.Time{} // the check used a few tokens
		})
	}()
}

// fetchModels adds the models a provider offers that it lacks, off; on
// for a provider just added (all), which is then checked.
func (a *app) fetchModels(id string, all bool) {
	pm, ok := a.opt.Pilot.(PilotModels)
	st := &a.prov
	i := st.find(id)
	if !ok || i < 0 || st.fetching[id] {
		return
	}
	cfg := modelConfig(st.list[i].LLM(models.Model{ID: "-"}))
	st.fetching[id] = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), checkWait)
		defer cancel()
		ids, err := pm.ListModels(ctx, cfg)
		a.post(func() {
			delete(st.fetching, id)
			i := st.find(id)
			if i < 0 {
				return
			}
			if err != nil {
				a.toasts = append(a.toasts, locales.ProvidersFetchFailed(err.Error()))
				return
			}
			p := &st.list[i]
			n := 0
			for _, mid := range ids {
				if _, ok := p.Model(mid); !ok {
					p.Models = append(p.Models, models.Model{ID: mid, On: all})
					n++
				}
			}
			a.toasts = append(a.toasts, locales.ProvidersFetched(n))
			if n > 0 {
				a.saveProviders()
			}
			if all && n > 0 {
				a.runProviderCheck(id, "")
			}
		})
	}()
}

// saveProviderKey saves a provider's API key in the keychain off the main
// thread, turns the provider on, and checks it. The key leaves the
// client's state at once and is never read back.
func (a *app) saveProviderKey(id, key string) {
	st := &a.prov
	i := st.find(id)
	key = strings.TrimSpace(key)
	if i < 0 || key == "" {
		return
	}
	name := st.list[i].KeyName()
	st.key, st.keyErr, st.keyBusy, st.keyShow = "", "", true, false
	st.keyGen++
	store := a.secrets()
	go func() {
		err := store.Save(secret.ModelKeyAccount(name), key)
		a.post(func() {
			st.keyBusy = false
			if err != nil {
				st.keyErr = locales.SettingsAskKeyErrSave(err.Error())
				return
			}
			a.askKey(name) // makes the map
			a.ask.keys[name], st.keyEdit = true, false
			i := st.find(id)
			if i < 0 {
				return
			}
			p := &st.list[i]
			if p.On {
				a.toasts = append(a.toasts, locales.SettingsAskKeySavedToast())
			} else {
				p.On = true
				firstOn(p)
				a.toasts = append(a.toasts, locales.ProvidersKeySavedOn(provName(*p)))
				a.saveProviders()
			}
			a.runProviderCheck(id, "")
		})
	}()
}

// removeProviderKey removes a provider's API key, which turns it off.
func (a *app) removeProviderKey(id string) {
	st := &a.prov
	i := st.find(id)
	if i < 0 {
		return
	}
	name := st.list[i].KeyName()
	store := a.secrets()
	go func() {
		err := store.Delete(secret.ModelKeyAccount(name))
		a.post(func() {
			if err != nil && !errors.Is(err, secret.ErrNotFound) {
				st.keyErr = locales.SettingsAskKeyErrRemove(err.Error())
				return
			}
			a.askKey(name)
			a.ask.keys[name], st.keyErr = false, ""
			delete(st.checks, id)
			if i := st.find(id); i >= 0 && st.list[i].On && !st.list[i].KeyOptional() {
				st.list[i].On = false
				a.saveProviders()
			}
			a.toasts = append(a.toasts, locales.SettingsAskKeyRemovedToast())
		})
	}()
}

// firstOn turns on a provider's first model when none is on.
func firstOn(p *models.Provider) {
	if len(p.Models) > 0 && !slices.ContainsFunc(p.Models, func(m models.Model) bool { return m.On }) {
		p.Models[0].On = true
	}
}

// setProviderOn turns a provider on or off: on, only with the key it needs,
// and then checked; off, after asking when Ask Automan uses it.
func (a *app) setProviderOn(id string, on, confirmed bool) {
	st := &a.prov
	i := st.find(id)
	if i < 0 {
		return
	}
	p := &st.list[i]
	if on {
		if has, known := a.provKey(*p); known && !has {
			st.keyEdit = true
			a.toasts = append(a.toasts, locales.ProvidersKeyFirst())
			return
		}
		p.On = true
		firstOn(p)
		a.saveProviders()
		a.runProviderCheck(id, "")
		return
	}
	if a.inUse(*p, "") && !confirmed {
		st.confirm = confirmOff
		return
	}
	p.On, st.confirm = false, ""
	a.saveProviders()
	a.toasts = append(a.toasts, locales.ProvidersTurnedOff(provName(*p)))
}

// setModelOn turns a model of the provider shown on or off, after asking
// when Ask Automan uses it.
func (a *app) setModelOn(id, model string, on, confirmed bool) {
	st := &a.prov
	i := st.find(id)
	if i < 0 {
		return
	}
	p := &st.list[i]
	j := slices.IndexFunc(p.Models, func(m models.Model) bool { return m.ID == model })
	if j < 0 {
		return
	}
	if !on && a.inUse(*p, model) && !confirmed {
		st.confirm = confirmModel + model
		return
	}
	p.Models[j].On, st.confirm = on, ""
	a.saveProviders()
}

// settingsProviders is Settings › Providers: the list on the left, the
// provider chosen on the right.
func (a *app) settingsProviders(c *mg.Context) {
	st := &a.prov
	mg.Row(c.Key("providers")).Grow(1).MinWidth(0).MinHeight(0).Padding(sp6, sp5).Gap(sp4).AlignItems(mg.Stretch).Children(func() {
		a.providerList(c)
		i := st.find(st.sel)
		mg.Scroll(c.Key("prov-detail-" + st.sel)).Grow(1).MinWidth(0).Children(func() {
			mg.Column(c).Gap(sp3).MaxWidth(880).Padding(0, sp1, sp4, 0).Children(func() {
				if i >= 0 {
					a.providerDetail(c, st.list[i])
				}
			})
		})
	})
	a.addProviderSheet(c)
	a.renameProviderSheet(c)
}

// providerList is the providers, on and off, with a search and Add Provider.
func (a *app) providerList(c *mg.Context) {
	p := pal(c)
	st := &a.prov
	q := strings.ToLower(strings.TrimSpace(st.q))
	match := func(pr models.Provider) bool {
		return q == "" || strings.Contains(strings.ToLower(provName(pr)), q) ||
			slices.ContainsFunc(pr.Models, func(m models.Model) bool { return strings.Contains(strings.ToLower(m.ID), q) })
	}
	var on, off []models.Provider
	for _, pr := range st.list {
		if !match(pr) {
			continue
		}
		if pr.On {
			on = append(on, pr)
		} else {
			off = append(off, pr)
		}
	}
	enabled := 0
	for _, pr := range st.list {
		if pr.On {
			enabled++
		}
	}
	mg.Column(c).Width(268).Shrink(0).Background(p.group).Border(1, p.line).Radius(rCard).Clip().Label(locales.SettingsSectionProviders()).Children(func() {
		mg.Row(c).Padding(sp3+2, sp4, sp2, sp4).AlignItems(mg.Baseline).Children(func() {
			mg.Text(c, locales.SettingsSectionProviders()).FontSize(fsHeadline).FontWeight(fwSemibold).Role(mg.RoleHeading).Grow(1)
			mg.Text(c, locales.ProvidersEnabledCount(enabled, len(st.list))).FontSize(fsCaption).TextColor(p.ink3).FontFeatures("tnum")
		})
		mg.TextInput(c.Key("prov-q"), &st.q).Placeholder(locales.ProvidersSearch()).Label(locales.ProvidersSearch()).Search().Margin(0, sp3, sp1, sp3)
		mg.Scroll(c.Key("prov-list")).Grow(1).MinHeight(0).Padding(0, sp3, sp2, sp3).Children(func() {
			if len(on)+len(off) == 0 {
				mg.Text(c, locales.ProvidersNoMatch()).FontSize(fsSmall).TextColor(p.ink3).TextAlign(mg.Center).Padding(sp5, sp3)
			}
			for _, sec := range []struct {
				title string
				list  []models.Provider
			}{{locales.ProvidersSectionOn(), on}, {locales.ProvidersSectionOff(), off}} {
				if len(sec.list) == 0 {
					continue
				}
				mg.Text(c, sec.title).FontSize(fsCaption).FontWeight(fwMedium).TextColor(p.ink3).Padding(sp3, sp2, sp1, sp2)
				for _, pr := range sec.list {
					a.providerItem(c, pr)
				}
			}
		})
		mg.Row(c).Justify(mg.Center).Padding(10).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
			if linkButton(c, "+ "+locales.ProvidersAdd()).Clicked() {
				a.openAddProvider()
			}
		})
	})
}

// providerItem is a provider's row of the list.
func (a *app) providerItem(c *mg.Context, pr models.Provider) {
	p := pal(c)
	st := &a.prov
	on := st.sel == pr.ID
	b := mg.ButtonBase(c.Key("prov-"+pr.ID)).Padding(7, sp2).Radius(rControl).Gap(10).AlignItems(mg.Center).Justify(mg.Start).
		Margin(1, 0, 0, 0).Selected(on).Label(provName(pr))
	// Every row has the border, clear unless selected, so that selecting
	// one moves nothing: a border takes room inside the row.
	b.Border(1, p.line2.Alpha(0))
	switch {
	case on:
		b.Background(p.panel).Border(1, p.line2)
	case b.Hovered():
		b.Background(p.bg3.Alpha(0.6))
	}
	if b.Clicked() {
		a.selectProvider(pr.ID)
	}
	label, kind := a.provStatus(pr)
	b.TextColor(p.ink).Children(func() {
		provIcon(c, pr, 30, rControl, 13)
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Row(c).Gap(5).AlignItems(mg.Center).Children(func() {
				mg.Text(c, provShortName(pr)).FontWeight(fwMedium).SingleLine().Shrink(1).MinWidth(0)
				provTags(c, pr)
			})
			line := ""
			switch {
			case a.inUse(pr, "") && pr.On:
				r := a.pilotRef()
				m, _ := pr.Model(r.Model)
				line = locales.ProvidersInUseLine(m.Label())
			case label == locales.ProvidersStateNotSet():
				line = label
			case len(pr.Models) == 0:
				line = locales.ProvidersNoModels()
			default:
				n := 0
				for _, m := range pr.Models {
					if m.On {
						n++
					}
				}
				line = locales.ProvidersModelCount(n, len(pr.Models))
			}
			t := mg.Text(c, line).FontSize(fsCaption).TextColor(p.ink2).SingleLine()
			if a.inUse(pr, "") && pr.On {
				t.TextColor(p.accentInk)
			}
		})
		provDot(c, kind).Tooltip(label)
	})
}

// provTags are a provider's tags: its region, local or custom.
func provTags(c *mg.Context, pr models.Provider) {
	p := pal(c)
	tag := func(s string) {
		mg.Text(c, s).FontSize(10.5).TextColor(p.ink2).Padding(0, 4).Radius(4).Border(1, p.line2).Shrink(0)
	}
	if r := provRegion(pr); r != "" {
		tag(r)
	}
	if provLocal(pr) {
		tag(locales.ProvidersTagLocal())
	}
	if pr.Custom() {
		tag(locales.ProvidersTagCustom())
	}
}

// provDot is a provider's state as a dot.
func provDot(c *mg.Context, kind provStateKind) mg.Element {
	p := pal(c)
	switch kind {
	case provOK:
		return dot(c, p.green, false)
	case provWarn:
		return dot(c, p.amberDot, false)
	case provBad:
		return dot(c, p.red, false)
	case provRunning:
		return dot(c, p.accent, true)
	}
	return dot(c, p.line2, false)
}

// provBadge is a provider's state as a badge.
func provBadge(c *mg.Context, label string, kind provStateKind) {
	p := pal(c)
	bg, fg := p.bg3, p.ink2
	switch kind {
	case provOK:
		bg, fg = p.green.Alpha(0.14), p.green
	case provWarn:
		bg, fg = p.amberTint, p.amber
	case provBad:
		bg, fg = p.redTint, p.red
	}
	mg.Text(c, label).FontSize(fsCaption).FontWeight(fwMedium).TextColor(fg).Background(bg).Padding(1, sp2).Radius(999).Shrink(0)
}

// providerDetail is a provider: its header, its check, key, address and
// models.
func (a *app) providerDetail(c *mg.Context, pr models.Provider) {
	p := pal(c)
	st := &a.prov
	label, kind := a.provStatus(pr)
	mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
		provIcon(c, pr, 40, 10, 17)
		mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
				mg.Text(c, provName(pr)).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading).SingleLine().Shrink(1).MinWidth(0)
				provBadge(c, label, kind)
			})
			mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
				mg.Text(c, pr.ID).FontSize(fsCaption).Font("monospace").TextColor(p.ink3).Selectable()
				mg.Text(c, "· "+apiNames[pr.APIOf()]).FontSize(fsCaption).TextColor(p.ink3)
			})
		})
		a.providerCheckButton(c, pr)
		if pr.Custom() {
			a.providerMore(c, pr)
		}
		on := pr.On
		has, known := a.provKey(pr)
		sw := toggle(c.Key("prov-on-"+pr.ID), &on, provName(pr))
		if known && !has && !pr.On {
			sw.Tooltip(locales.ProvidersKeyFirst())
		}
		if sw.Changed() {
			a.setProviderOn(pr.ID, on, false)
		}
	})
	if st.confirm == confirmOff {
		a.provConfirm(c, locales.ProvidersOffInUse(provName(pr)), locales.ProvidersTurnOff(), func() { a.setProviderOn(pr.ID, false, true) })
	}
	a.providerCheckStrip(c, pr)
	if !provLocal(pr) {
		a.providerKeyCard(c, pr)
	}
	a.providerURLCard(c, pr)
	a.providerModelsCard(c, pr)
	if st.confirm == confirmRemove {
		a.provConfirm(c, locales.ProvidersRemoveConfirm(provName(pr)), locales.SettingsAskKeyRemove(), func() { a.removeProvider(pr.ID) })
	}
}

// provConfirm is a question in amber with Cancel and a red button.
func (a *app) provConfirm(c *mg.Context, text, label string, do func()) {
	p := pal(c)
	mg.Row(c.Key("prov-confirm")).Gap(sp2).AlignItems(mg.Center).Padding(sp2, sp3).Radius(rControl).Background(p.amberTint).Role(mg.RoleAlert).Children(func() {
		mg.Text(c, text).FontSize(fsSmall).TextColor(p.amber).Grow(1).MinWidth(0)
		if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
			a.prov.confirm = ""
		}
		if button(c, label, btnOpt{small: true, kind: btnRed}).Clicked() {
			do()
		}
	})
}

// providerCheckButton is Check, which checks the model in use or the first
// on, and the menu beside it that checks any model.
func (a *app) providerCheckButton(c *mg.Context, pr models.Provider) {
	if _, ok := a.opt.Pilot.(PilotChecker); !ok {
		return
	}
	p := pal(c)
	st := &a.prov
	has, _ := a.provKey(pr)
	off := !has || len(pr.Models) == 0
	mg.Row(c).Gap(0).Shrink(0).Children(func() {
		if button(c, locales.SettingsAskCheckNow(), btnOpt{small: true}).Disabled(off || st.checkRun[pr.ID] != "").Clicked() {
			a.runProviderCheck(pr.ID, "")
		}
		chev := mg.ButtonBase(c.Key("prov-test-"+pr.ID)).Size(24, smallButtonHeight).Center().Radius(7).Margin(0, 0, 0, 4).
			Border(1, p.line2).Background(p.panel).Label(locales.ProvidersCheckModel()).Tooltip(locales.ProvidersCheckModel()).Disabled(off)
		if chev.Hovered() {
			chev.Background(p.bg3)
		}
		if chev.Clicked() {
			st.testOpen, st.tq = !st.testOpen, ""
		}
		chev.Children(func() { mg.Icon(c, icChevD).FontSize(iconSmall).TextColor(p.ink2) })
		mg.PopoverBase(c, chev, &st.testOpen, func(panel mg.Element) {
			menuPanel(c, panel).Width(300).Margin(sp1, 0, 0, 0)
			mg.TextInput(c.Key("prov-tq"), &st.tq).Placeholder(locales.ProvidersCheckModel()).Label(locales.ProvidersCheckModel()).Search().AutoFocus().Margin(0, 0, sp1, 0)
			q := strings.ToLower(strings.TrimSpace(st.tq))
			mg.Scroll(c).MaxHeight(280).Children(func() {
				n := 0
				for _, m := range pr.Models {
					if q != "" && !strings.Contains(strings.ToLower(m.Label()), q) && !strings.Contains(strings.ToLower(m.ID), q) {
						continue
					}
					n++
					if menuItem(c, icCheck, m.Label(), mg.Color{}).Clicked() {
						st.testOpen = false
						a.runProviderCheck(pr.ID, m.ID)
					}
				}
				if n == 0 {
					mg.Text(c, locales.ProvidersNoMatchModels()).FontSize(fsSmall).TextColor(p.ink3).Padding(sp3)
				}
			})
		})
	})
}

// providerMore is the ⋯ menu of a provider the person added: Rename and
// Remove.
func (a *app) providerMore(c *mg.Context, pr models.Provider) {
	p := pal(c)
	st := &a.prov
	b := mg.ButtonBase(c.Key("prov-more-"+pr.ID)).Size(smallButtonHeight, smallButtonHeight).Center().Radius(7).
		Border(1, p.line2).Background(p.panel).Label(locales.ProvidersMore()).Tooltip(locales.ProvidersMore())
	if b.Hovered() {
		b.Background(p.bg3)
	}
	if b.Clicked() {
		st.more = !st.more
	}
	b.Children(func() { mg.Icon(c, icMore).FontSize(iconBody).TextColor(p.ink2) })
	mg.PopoverBase(c, b, &st.more, func(panel mg.Element) {
		menuPanel(c, panel).Width(200).Margin(sp1, 0, 0, 0)
		if menuItem(c, icSettings, locales.ProvidersRename(), mg.Color{}).Clicked() {
			st.more = false
			st.rename = renameForm{open: true, id: pr.ID, name: pr.Name, gen: st.rename.gen + 1}
		}
		if menuItem(c, icDelete, locales.ProvidersRemove(), p.red).Clicked() {
			st.more, st.confirm = false, confirmRemove
		}
	})
}

// providerCheckStrip says how the provider's last check went.
func (a *app) providerCheckStrip(c *mg.Context, pr models.Provider) {
	p := pal(c)
	st := &a.prov
	row := func(bg, fg mg.Color, fn func()) {
		mg.Row(c.Key("prov-check")).Gap(sp2).AlignItems(mg.Center).Padding(sp2, sp3).Radius(rControl).Background(bg).TextColor(fg).Role(mg.RoleStatus).Children(fn)
	}
	if model := st.checkRun[pr.ID]; model != "" {
		m, _ := pr.Model(model)
		row(p.bg3, p.ink2, func() {
			spinner(c)
			mg.Text(c, locales.ProvidersChecking(m.Label())).FontSize(fsSmall).Grow(1).MinWidth(0)
		})
		return
	}
	ck, ok := st.checks[pr.ID]
	if !ok {
		return
	}
	m, _ := pr.Model(ck.model)
	if ck.res.OK {
		row(p.green.Alpha(0.12), p.green, func() {
			mg.Icon(c, icCheck).FontSize(iconSmall)
			mg.Text(c, locales.ProvidersCheckOK(m.Label(), strconv.FormatFloat(float64(ck.res.Millis)/1000, 'f', 1, 64))).FontSize(fsSmall).Grow(1).MinWidth(0)
		})
		return
	}
	mg.Column(c.Key("prov-check")).Gap(2).Padding(sp2, sp3).Radius(rControl).Background(p.redTint).Role(mg.RoleStatus).Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
			mg.Icon(c, icAlert).FontSize(iconSmall).TextColor(p.red)
			mg.Text(c, checkText(ck.res)).FontSize(fsSmall).TextColor(p.red).Grow(1).MinWidth(0)
		})
		if d := checkDetail(ck.res); d != "" {
			mg.Text(c, locales.SettingsAskCheckDetail(d)).FontSize(fsCaption).LineHeight(1.4).TextColor(p.ink2).Selectable().Margin(0, 0, 0, iconSmall+sp2)
		}
	})
}

// provCard is a card of the provider shown, with its title and what goes
// at the title's end.
func provCard(c *mg.Context, key, title, aside string, end func(), fn func()) {
	p := pal(c)
	mg.Column(c.Key(key)).Gap(sp2).Padding(14, sp4).Radius(rCard).Background(p.group).Border(1, p.line).Label(title).Children(func() {
		mg.Row(c).Gap(10).AlignItems(mg.Center).MinHeight(22).Children(func() {
			mg.Text(c, title).FontWeight(fwMedium)
			if aside != "" {
				mg.Text(c, aside).FontSize(fsSmall).TextColor(p.ink3).SingleLine().Shrink(1).MinWidth(0)
			}
			mg.Spacer(c)
			if end != nil {
				mg.Row(c).Gap(sp3).AlignItems(mg.Center).Shrink(0).Children(end)
			}
		})
		fn()
	})
}

// providerKeyCard is the provider's API key: saved, with Change and
// Remove, or a field to type it in.
func (a *app) providerKeyCard(c *mg.Context, pr models.Provider) {
	p := pal(c)
	st := &a.prov
	if !secret.Supported(a.secrets()) {
		provCard(c, "prov-key", locales.SettingsAskKey(), "", nil, func() {
			mg.Text(c, locales.SettingsAskKeyUnsupported()).FontSize(fsSmall).TextColor(p.ink2)
		})
		return
	}
	aside := keyKeep()
	if pr.KeyOptional() {
		aside = locales.ProvidersKeyOptionalDesc()
	}
	has, known := a.provKey(pr)
	if pr.KeyOptional() {
		has, known = a.askKey(pr.KeyName())
	}
	provCard(c, "prov-key", locales.SettingsAskKey(), aside, nil, func() {
		if !known {
			return
		}
		if has && !st.keyEdit {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
				mg.Row(c).Gap(6).AlignItems(mg.Center).Grow(1).Children(func() {
					mg.Icon(c, icLock).FontSize(iconSmall).TextColor(p.ink2)
					mg.Text(c, locales.SettingsAskKeySaved()).FontSize(fsSmall).TextColor(p.ink2)
				})
				if button(c, locales.SettingsChange(), btnOpt{small: true}).Clicked() {
					st.keyEdit, st.key, st.keyErr = true, "", ""
				}
				if button(c, locales.SettingsAskKeyRemove(), btnOpt{small: true, kind: btnRed}).Clicked() {
					st.confirm = confirmKey
				}
			})
			if st.confirm == confirmKey {
				a.provConfirm(c, locales.ProvidersKeyRemoveConfirm(provName(pr)), locales.SettingsAskKeyRemove(), func() {
					st.confirm = ""
					a.removeProviderKey(pr.ID)
				})
			}
		} else {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
				in := a.keyField(c, "prov-key-"+pr.ID, &st.key, &st.keyShow, st.keyGen, has && st.keyEdit)
				empty := strings.TrimSpace(st.key) == ""
				if has && button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
					st.keyEdit, st.key, st.keyErr = false, "", ""
				}
				ok := button(c, locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary}).Disabled(empty || st.keyBusy)
				if (ok.Clicked() || in.Submitted()) && !empty && !st.keyBusy {
					a.saveProviderKey(pr.ID, st.key)
				}
				if st.keyBusy {
					spinner(c)
				}
			})
		}
		redText(c, st.keyErr)
	})
}

// keyField is a password field with an eye that shows what is typed.
func (a *app) keyField(c *mg.Context, key string, value *string, show *bool, gen int, focus bool) mg.Element {
	p := pal(c)
	var in mg.Element
	mg.Row(c).Grow(1).MinWidth(0).AlignItems(mg.Center).Children(func() {
		in = mg.TextInput(c.Key(key+"-"+strconv.Itoa(gen)), value).Label(locales.SettingsAskKey()).
			Placeholder(locales.SettingsAskKeyPlaceholder()).Font("monospace").Grow(1).MinWidth(0).PaddingEnd(32)
		if !*show {
			in.Password()
		}
		if focus {
			in.AutoFocus()
		}
		label := locales.ProvidersShowKey()
		ic := icEyeOff
		if *show {
			label, ic = locales.ProvidersHideKey(), icEye
		}
		eye := mg.ButtonBase(c.Key(key+"-eye")).Size(26, 26).Center().Radius(rSmall).Margin(0, 4, 0, -30).Label(label).Tooltip(label)
		if eye.Clicked() {
			*show = !*show
		}
		eye.Children(func() { mg.Icon(c, ic).FontSize(iconSmall).TextColor(p.ink3) })
	})
	return in
}

// providerURLCard is the provider's address, saved when the field loses
// the focus or on Return, and for one the person added, its API.
func (a *app) providerURLCard(c *mg.Context, pr models.Provider) {
	p := pal(c)
	st := &a.prov
	if st.urlFor != pr.ID {
		st.urlFor, st.url, st.urlErr = pr.ID, pr.BaseURL, ""
	}
	changed := !pr.Custom() && pr.BaseURL != "" && pr.BaseURL != pr.DefaultURL()
	title := locales.SettingsAskURL()
	if pr.Custom() {
		title = locales.ProvidersConnection()
	}
	provCard(c, "prov-url", title, "", func() {
		if changed && linkButton(c, locales.ProvidersURLRestore()).Clicked() {
			a.setProviderURL(pr.ID, pr.DefaultURL())
		}
	}, func() {
		urlField := func() {
			in := mg.TextInput(c.Key("prov-url-"+pr.ID), &st.url).Label(locales.SettingsAskURL()).Font("monospace").
				Placeholder(pr.DefaultURL()).Grow(1).MinWidth(0)
			if st.urlErr != "" {
				in.Invalid(true)
			}
			if in.Submitted() || in.FocusLeft() {
				a.setProviderURL(pr.ID, st.url)
			}
		}
		if !pr.Custom() {
			mg.Row(c).Children(urlField)
		} else {
			row := func(label string, fn func()) {
				mg.Row(c).Gap(sp3).AlignItems(mg.Center).Children(func() {
					mg.Text(c, label).FontSize(fsSmall).TextColor(p.ink2).Width(92).Shrink(0)
					fn()
				})
			}
			row(locales.SettingsAskURL(), urlField)
			row(locales.ProvidersAPIType(), func() {
				labels := make([]string, len(models.APIs))
				for i, api := range models.APIs {
					labels[i] = apiNames[api]
				}
				cur := apiNames[pr.APIOf()]
				if mg.Select(c.Key("prov-api-"+pr.ID), &cur, labels).Label(locales.ProvidersAPIType()).Grow(1).Changed() {
					for i, l := range labels {
						if l == cur {
							a.setProviderAPI(pr.ID, models.APIs[i])
						}
					}
				}
			})
		}
		switch {
		case st.urlErr != "":
			redText(c, st.urlErr)
		case changed:
			mg.Text(c, locales.ProvidersURLDefault(pr.DefaultURL())).FontSize(fsCaption).TextColor(p.ink3).Selectable()
		}
	})
}

// setProviderURL saves a provider's address and checks it again. Empty,
// or the service's own address, is the service's own, which the field
// shows only as its placeholder.
func (a *app) setProviderURL(id, v string) {
	st := &a.prov
	i := st.find(id)
	if i < 0 {
		return
	}
	pr := &st.list[i]
	v = strings.TrimRight(strings.TrimSpace(v), "/")
	if !pr.Custom() && v == pr.DefaultURL() {
		v = ""
	}
	if (v != "" || pr.Custom()) && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://") {
		st.urlErr = locales.SettingsAskURLErr()
		return
	}
	st.urlErr, st.url = "", v
	if v == pr.BaseURL {
		return
	}
	pr.BaseURL = v
	a.saveProviders()
	a.toasts = append(a.toasts, locales.ProvidersURLSaved())
	if has, _ := a.provKey(*pr); has && pr.On {
		a.runProviderCheck(id, "")
	}
}

// setProviderAPI changes the API a provider the person added speaks, and
// checks it again.
func (a *app) setProviderAPI(id string, api ai.API) {
	st := &a.prov
	i := st.find(id)
	if i < 0 || st.list[i].API == api {
		return
	}
	st.list[i].API = api
	a.saveProviders()
	a.toasts = append(a.toasts, locales.ProvidersAPIChanged(apiNames[api]))
	if st.list[i].On {
		a.runProviderCheck(id, "")
	}
}

// providerModelsCard is the provider's models: each with its prices, its
// last check and its switch; Fetch List and Add Model.
func (a *app) providerModelsCard(c *mg.Context, pr models.Provider) {
	p := pal(c)
	st := &a.prov
	on := 0
	for _, m := range pr.Models {
		if m.On {
			on++
		}
	}
	_, canList := a.opt.Pilot.(PilotModels)
	has, _ := a.provKey(pr)
	provCard(c, "prov-models", locales.ProvidersModels(), strconv.Itoa(on)+" / "+strconv.Itoa(len(pr.Models)), func() {
		if canList {
			if st.fetching[pr.ID] {
				mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
					spinner(c)
					mg.Text(c, locales.ProvidersFetching()).FontSize(fsSmall).TextColor(p.ink2)
				})
			} else if linkButton(c, locales.ProvidersFetch()).Disabled(!has).Clicked() {
				a.fetchModels(pr.ID, false)
			}
		}
		if linkButton(c, "+ "+locales.ProvidersAddModel()).Clicked() {
			st.adding, st.newModel = true, ""
		}
	}, func() {
		if len(pr.Models) > 6 {
			mg.TextInput(c.Key("prov-mq-"+pr.ID), &st.mq).Placeholder(locales.ProvidersModelFilter(len(pr.Models))).
				Label(locales.ProvidersModelFilter(len(pr.Models))).Search()
		}
		if st.adding {
			mg.Row(c).Gap(sp2).AlignItems(mg.Center).Children(func() {
				in := mg.TextInput(c.Key("prov-new-model"), &st.newModel).Placeholder(locales.ProvidersModelID()).Label(locales.ProvidersModelID()).
					Font("monospace").AutoFocus().Grow(1).MinWidth(0)
				if button(c, locales.SettingsCancel(), btnOpt{small: true}).Clicked() {
					st.adding = false
				}
				empty := strings.TrimSpace(st.newModel) == ""
				if (button(c, locales.SettingsAskKeyAdd(), btnOpt{small: true, kind: btnPrimary}).Disabled(empty).Clicked() || in.Submitted()) && !empty {
					a.addModel(pr.ID, st.newModel)
				}
			})
		}
		if len(pr.Models) == 0 && !st.adding {
			mg.Text(c, locales.ProvidersNoModelsYet()).FontSize(fsSmall).TextColor(p.ink3).TextAlign(mg.Center).Padding(sp4)
		}
		q := strings.ToLower(strings.TrimSpace(st.mq))
		n := 0
		for _, m := range pr.Models {
			if q != "" && !strings.Contains(strings.ToLower(m.Label()), q) && !strings.Contains(strings.ToLower(m.ID), q) {
				continue
			}
			n++
			a.providerModelRow(c, pr, m)
		}
		if q != "" && n == 0 {
			mg.Text(c, locales.ProvidersNoMatchModels()).FontSize(fsSmall).TextColor(p.ink3).TextAlign(mg.Center).Padding(sp4)
		}
	})
}

// addModel adds a model typed in, on.
func (a *app) addModel(id, model string) {
	st := &a.prov
	i := st.find(id)
	model = strings.TrimSpace(model)
	if i < 0 || model == "" {
		return
	}
	pr := &st.list[i]
	if _, ok := pr.Model(model); ok {
		a.toasts = append(a.toasts, locales.ProvidersModelExists(model))
		return
	}
	pr.Models = append([]models.Model{{ID: model, On: true, Hand: true}}, pr.Models...)
	st.adding, st.newModel = false, ""
	a.saveProviders()
	a.toasts = append(a.toasts, locales.ProvidersModelAdded(model))
}

// removeModel removes a model added by hand, after asking when Ask
// Automan uses it.
func (a *app) removeModel(id, model string) {
	st := &a.prov
	i := st.find(id)
	if i < 0 {
		return
	}
	pr := &st.list[i]
	if a.inUse(*pr, model) {
		st.confirm = confirmModel + model
		return
	}
	pr.Models = slices.DeleteFunc(pr.Models, func(m models.Model) bool { return m.ID == model })
	if st.gear == model {
		st.gear = ""
	}
	a.saveProviders()
	a.toasts = append(a.toasts, locales.ProvidersModelRemoved(model))
}

// providerModelRow is a model of the provider shown.
func (a *app) providerModelRow(c *mg.Context, pr models.Provider, m models.Model) {
	p := pal(c)
	st := &a.prov
	bg := p.panel
	if !m.On {
		bg = mg.Color{}
	}
	mg.Column(c.Key("prov-model-"+m.ID)).Radius(9).Background(bg).Border(1, p.line).Label(m.Label()).Description(capsText(modelInfo(pr, m))).Children(func() {
		mg.Row(c).Gap(sp2).AlignItems(mg.Center).Padding(9, 10, 9, sp3).Children(func() {
			mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				mg.Row(c).Gap(6).AlignItems(mg.Center).Children(func() {
					t := mg.Text(c, m.Label()).FontWeight(fwMedium).SingleLine().Shrink(1).MinWidth(0).Selectable()
					if m.Name == "" {
						t.Font("monospace").FontSize(fsSmall)
					}
					if !m.On {
						t.TextColor(p.ink2)
					}
					if a.inUse(pr, m.ID) {
						mg.Text(c, locales.ProvidersInUse()).FontSize(fsCaption).FontWeight(fwMedium).TextColor(p.accentInk).
							Background(p.accentTint).Padding(1, sp2).Radius(999).Shrink(0)
					}
					if m.Hand {
						chip(c, locales.ProvidersModelHand(), nil, false)
					}
					a.modelCheckMark(c, pr, m)
				})
				mg.Row(c).Gap(6).AlignItems(mg.Center).MinWidth(0).Children(func() {
					modelCaps(c, modelInfo(pr, m), fsCaption)
					if s := priceText(pr, m); s != "" {
						t := mg.Text(c, s).FontSize(fsCaption).TextColor(p.ink2).FontFeatures("tnum").SingleLine().MinWidth(0)
						if m.Price != nil {
							t.TextColor(p.accentInk)
						}
					}
				})
			})
			if m.Hand {
				rm := mg.ButtonBase(c.Key("rm-"+m.ID)).Size(26, 26).Center().Radius(7).Label(locales.ProvidersModelRemove(m.ID)).Tooltip(locales.ProvidersModelRemove(m.ID))
				if rm.Hovered() {
					rm.Background(p.bg3)
				}
				if rm.Clicked() {
					a.removeModel(pr.ID, m.ID)
				}
				rm.Children(func() { mg.Icon(c, icX).FontSize(iconSmall).TextColor(p.ink3) })
			}
			g := mg.ButtonBase(c.Key("gear-"+m.ID)).Size(26, 26).Center().Radius(7).Label(locales.ProvidersModelSettings()).Tooltip(locales.ProvidersModelSettings()).
				Expanded(st.gear == m.ID)
			if g.Hovered() || st.gear == m.ID {
				g.Background(p.bg3)
			}
			if g.Clicked() {
				a.toggleGear(pr, m)
			}
			g.Children(func() { mg.Icon(c, icSettings).FontSize(iconSmall).TextColor(p.ink3) })
			on := m.On
			if toggle(c.Key("model-on-"+m.ID), &on, m.Label()).Changed() {
				a.setModelOn(pr.ID, m.ID, on, false)
			}
		})
		if st.gear == m.ID {
			a.modelGear(c, pr, m)
		}
		if st.confirm == confirmModel+m.ID {
			mg.Column(c).Padding(0, sp2, sp2, sp2).Children(func() {
				a.provConfirm(c, locales.ProvidersModelOffInUse(), locales.ProvidersTurnOff(), func() { a.setModelOn(pr.ID, m.ID, false, true) })
			})
		}
	})
}

// modelCheckMark is how a model's last check went, beside its name.
func (a *app) modelCheckMark(c *mg.Context, pr models.Provider, m models.Model) {
	p := pal(c)
	st := &a.prov
	if st.checkRun[pr.ID] == m.ID {
		spinner(c)
		return
	}
	r, ok := st.mchecks[pr.ID+"\n"+m.ID]
	if !ok {
		return
	}
	if r.OK {
		mg.Row(c).Gap(3).AlignItems(mg.Center).Shrink(0).TextColor(p.green).Children(func() {
			mg.Icon(c, icCheck).FontSize(iconMicro)
			mg.Text(c, locales.ProvidersSeconds(strconv.FormatFloat(float64(r.Millis)/1000, 'f', 1, 64))).FontSize(fsCaption)
		})
		return
	}
	mg.Box(c).Shrink(0).Tooltip(checkText(r)).Children(func() {
		mg.Icon(c, icAlert).FontSize(iconSmall).TextColor(p.red).Label(checkText(r))
	})
}

// toggleGear shows or hides a model's prices, starting their fields from
// what the person gave.
func (a *app) toggleGear(pr models.Provider, m models.Model) {
	st := &a.prov
	if st.gear == m.ID {
		st.gear = ""
		return
	}
	st.gear, st.prices, st.priceErr = m.ID, [4]string{}, ""
	if m.Price != nil {
		for i, v := range rateList(m.Price.ModelCostRates) {
			st.prices[i] = strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
}

// rateList are the rates in the order of the gear's fields: input, output,
// cache read and cache write.
func rateList(r ai.ModelCostRates) [4]float64 {
	return [4]float64{r.Input, r.Output, r.CacheRead, r.CacheWrite}
}

// modelGear is a model's prices, in and out, then the cache's, Automan's
// own as the fields' placeholders, saved as they lose the focus.
func (a *app) modelGear(c *mg.Context, pr models.Provider, m models.Model) {
	p := pal(c)
	st := &a.prov
	def, known := defaultRates(pr.LLM(m))
	defs := rateList(def)
	labels := [4]string{locales.ProvidersPriceIn(), locales.ProvidersPriceOut(), locales.ProvidersPriceCacheRead(), locales.ProvidersPriceCacheWrite()}
	field := func(i int) {
		ph := locales.ProvidersPriceUnknown()
		if known {
			ph = strconv.FormatFloat(defs[i], 'f', -1, 64)
		}
		mg.Column(c).Gap(4).Grow(1).Basis(0).MinWidth(0).Children(func() {
			mg.Text(c, labels[i]).FontSize(fsCaption).TextColor(p.ink2)
			mg.Row(c).AlignItems(mg.Center).Children(func() {
				e := mg.TextInput(c.Key("price-"+strconv.Itoa(i)+"-"+m.ID), &st.prices[i]).Label(labels[i]).Placeholder(ph).PlaceholderColor(p.hint).Grow(1).MinWidth(0).PaddingEnd(150)
				if e.Submitted() || e.FocusLeft() {
					a.setModelPrice(pr.ID, m.ID)
				}
				mg.Text(c, locales.ProvidersPriceUnit()).FontSize(fsCaption).TextColor(p.ink3).SingleLine().Margin(0, 0, 0, -144).Width(136).TextAlign(mg.End)
			})
		})
	}
	mg.Column(c).Gap(10).Padding(sp3).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
		for _, pair := range [][2]int{{0, 1}, {2, 3}} {
			mg.Row(c).Gap(14).Children(func() {
				field(pair[0])
				field(pair[1])
			})
		}
		mg.Row(c).AlignItems(mg.Center).Children(func() {
			if st.priceErr != "" {
				redText(c, st.priceErr)
			}
			mg.Spacer(c)
			if m.Price != nil && linkButton(c, locales.ProvidersPriceReset()).Clicked() {
				st.prices = [4]string{}
				a.setModelPrice(pr.ID, m.ID)
			}
		})
	})
}

// setModelPrice saves the prices typed for a model: none when every field
// is empty; an empty one is Automan's rate, or nothing when it has none.
func (a *app) setModelPrice(id, model string) {
	st := &a.prov
	i := st.find(id)
	if i < 0 {
		return
	}
	pr := &st.list[i]
	j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model })
	if j < 0 {
		return
	}
	def, _ := defaultRates(pr.LLM(pr.Models[j]))
	vals, typed := rateList(def), false
	for k, s := range st.prices {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
			st.priceErr = locales.ProvidersPriceBad()
			return
		}
		vals[k], typed = v, true
	}
	st.priceErr = ""
	var price *ai.ModelCost
	if typed {
		price = &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: vals[0], Output: vals[1], CacheRead: vals[2], CacheWrite: vals[3]}}
	}
	if reflect.DeepEqual(pr.Models[j].Price, price) {
		return
	}
	pr.Models[j].Price = price
	a.saveProviders()
}

// openAddProvider opens Add Provider afresh.
func (a *app) openAddProvider() {
	g := a.prov.add.gen + 1
	a.prov.add = addProvForm{open: true, gen: g}
}

// addProviderSheet is Add Provider: a name, an address, an API and a key
// if it needs one. Adding fetches its models, on, and checks it.
func (a *app) addProviderSheet(c *mg.Context) {
	st := &a.prov
	f := &st.add
	if !f.open {
		return
	}
	p := pal(c)
	key := func(k string) *mg.Context { return c.Key("add-prov-" + k + "-" + strconv.Itoa(f.gen)) }
	label := func(text string, required bool) {
		mg.Row(c).Gap(2).Children(func() {
			mg.Text(c, text).FontSize(fsSmall).FontWeight(fwMedium)
			if required {
				mg.Text(c, "*").FontSize(fsSmall).TextColor(p.red)
			}
		})
	}
	url := strings.TrimSpace(f.url)
	badURL := url != "" && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://")
	ready := strings.TrimSpace(f.name) != "" && url != "" && !badURL
	sheet(c.Key("add-prov"), &f.open, func() {
		mg.Row(c).AlignItems(mg.Center).Children(func() {
			mg.Text(c, locales.ProvidersAdd()).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading).Grow(1)
			x := mg.ButtonBase(c.Key("add-prov-x")).Size(26, 26).Center().Radius(7).Label(locales.SettingsClose())
			if x.Hovered() {
				x.Background(p.bg3)
			}
			if x.Clicked() {
				f.open = false
			}
			x.Children(func() { mg.Icon(c, icX).FontSize(iconSmall).TextColor(p.ink3) })
		})
		submitted := false
		mg.Column(c).Width(420).Gap(14).Children(func() {
			mg.Column(c).Gap(6).Children(func() {
				label(locales.ProvidersName(), true)
				submitted = mg.TextInput(key("name"), &f.name).Label(locales.ProvidersName()).Placeholder(locales.ProvidersNamePlaceholder()).AutoFocus().Submitted() || submitted
			})
			mg.Column(c).Gap(6).Children(func() {
				label(locales.SettingsAskURL(), true)
				ph := "https://gateway.example.com/v1"
				if models.APIs[f.api] == ai.APIAnthropicMessages {
					ph = "https://gateway.example.com"
				}
				in := mg.TextInput(key("url"), &f.url).Label(locales.SettingsAskURL()).Placeholder(ph).Font("monospace").Invalid(badURL)
				submitted = in.Submitted() || submitted
				if badURL {
					redText(c, locales.SettingsAskURLErr())
				}
			})
			mg.Column(c).Gap(6).Children(func() {
				label(locales.ProvidersAPIType(), false)
				labels := make([]string, len(models.APIs))
				for i, api := range models.APIs {
					labels[i] = apiNames[api]
				}
				cur := labels[f.api]
				if mg.Select(key("api"), &cur, labels).Label(locales.ProvidersAPIType()).Changed() {
					f.api = slices.Index(labels, cur)
				}
			})
			mg.Column(c).Gap(6).Children(func() {
				label(locales.ProvidersKeyOptionalLabel(), false)
				submitted = a.keyField(c, "add-prov-key-"+strconv.Itoa(f.gen), &f.key, &f.show, 0, false).Submitted() || submitted
			})
		})
		mg.Row(c).Justify(mg.End).Margin(sp1, 0, 0, 0).Children(func() {
			if (button(c, locales.ProvidersAdd(), btnOpt{kind: btnPrimary}).Disabled(!ready).Clicked() || submitted) && ready {
				a.addProvider()
			}
		})
	})
}

// addProvider adds the provider of Add Provider, on, with its key if one was
// typed, then fetches its models.
func (a *app) addProvider() {
	st := &a.prov
	f := st.add
	pr := models.Provider{ID: models.NewID(st.list), Name: strings.TrimSpace(f.name), API: models.APIs[f.api],
		BaseURL: strings.TrimRight(strings.TrimSpace(f.url), "/"), On: true}
	st.list = append(st.list, pr)
	st.add = addProvForm{gen: f.gen}
	a.saveProviders()
	a.selectProvider(pr.ID)
	a.toasts = append(a.toasts, locales.ProvidersAdded(pr.Name))
	if k := strings.TrimSpace(f.key); k != "" {
		name := pr.KeyName()
		store := a.secrets()
		go func() {
			err := store.Save(secret.ModelKeyAccount(name), k)
			a.post(func() {
				if err != nil {
					st.keyErr = locales.SettingsAskKeyErrSave(err.Error())
					return
				}
				a.askKey(name)
				a.ask.keys[name] = true
				a.fetchModels(pr.ID, true)
			})
		}()
		return
	}
	a.fetchModels(pr.ID, true)
}

// renameProviderSheet renames a provider the person added.
func (a *app) renameProviderSheet(c *mg.Context) {
	st := &a.prov
	f := &st.rename
	if !f.open {
		return
	}
	i := st.find(f.id)
	if i < 0 {
		f.open = false
		return
	}
	sheet(c.Key("rename-prov"), &f.open, func() {
		mg.Text(c, locales.ProvidersRenameTitle(st.list[i].Name)).FontSize(fsTitle3).FontWeight(fwSemibold).Role(mg.RoleHeading)
		in := mg.TextInput(c.Key("rename-prov-"+strconv.Itoa(f.gen)), &f.name).Label(locales.ProvidersName()).AutoFocus().Width(360)
		empty := strings.TrimSpace(f.name) == ""
		if (sheetActions(c, &f.open, locales.SettingsSave(), empty) || in.Submitted()) && !empty {
			st.list[i].Name, f.open = strings.TrimSpace(f.name), false
			a.saveProviders()
		}
	})
}

// removeProvider removes a provider the person added, and its key.
func (a *app) removeProvider(id string) {
	st := &a.prov
	i := st.find(id)
	if i < 0 {
		return
	}
	pr := st.list[i]
	st.list = slices.Delete(st.list, i, i+1)
	st.confirm = ""
	delete(st.checks, id)
	a.saveProviders()
	name := pr.KeyName()
	store := a.secrets()
	go func() {
		if err := store.Delete(secret.ModelKeyAccount(name)); err != nil && !errors.Is(err, secret.ErrNotFound) {
			a.post(func() { a.toasts = append(a.toasts, locales.SettingsAskKeyErrRemove(err.Error())) })
		}
	}()
	a.toasts = append(a.toasts, locales.ProvidersRemoved(provName(pr)))
	if len(st.list) > 0 {
		a.selectProvider(st.list[0].ID)
	}
}

// pilotModelRow is Ask Automan's model: a picker of the models of the
// providers that are on, and what is wrong with the one picked.
func (a *app) pilotModelRow(c *mg.Context) {
	p := pal(c)
	st := &a.prov
	groups := a.pickable()
	r := a.pilotRef()
	var cur models.Provider
	var curM models.Model
	found := false
	if i := st.find(r.Provider); i >= 0 {
		cur = st.list[i]
		curM, found = cur.Model(r.Model)
	}
	ok := a.pickOK()
	var desc string
	var warn bool
	switch {
	case ok:
		desc = provName(cur)
		if s := priceText(cur, curM); s != "" {
			desc += " · " + s
		}
	case found:
		desc, warn = locales.ProvidersPickOff(), true
	case len(groups) > 0:
		desc, warn = locales.ProvidersPickNeeded(), true
	default:
		desc = locales.ProvidersNoUsableDesc()
	}
	groupRow(c, mg.Row(c.Key("ask-model")).Gap(sp4).AlignItems(mg.Center), false).Children(func() {
		mg.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			mg.Text(c, locales.SettingsAskModel()).FontWeight(fwMedium)
			t := mg.Text(c, desc).FontSize(fsSmall).LineHeight(1.4).TextColor(p.ink2)
			if warn {
				t.TextColor(p.amber)
			}
		})
		if len(groups) == 0 && !found {
			if button(c, locales.ProvidersAdd(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				a.page, a.set.sec = pageSettings, secProviders
			}
		}
		b := mg.ButtonBase(c.Key("ask-model-pick")).Width(250).Height(smallButtonHeight+2).Padding(0, 10).Radius(7).Gap(sp2).
			AlignItems(mg.Center).Border(1, p.line2).Background(p.panel).Label(locales.ProvidersPickModel()).Disabled(len(groups) == 0 && !found).Expanded(st.pickOpen)
		if warn {
			b.Border(1, p.amberEdge)
		}
		if b.Clicked() {
			st.pickOpen, st.pq = !st.pickOpen, ""
		}
		b.Children(func() {
			switch {
			case found:
				provIcon(c, cur, 18, 5, 10)
				t := mg.Text(c, curM.Label()).SingleLine().Shrink(1).MinWidth(0)
				if !ok {
					t.Strikethrough().TextColor(p.ink3)
				}
			case len(groups) == 0:
				mg.Text(c, locales.ProvidersNoUsable()).TextColor(p.ink2).SingleLine().Shrink(1).MinWidth(0)
			default:
				mg.Text(c, locales.ProvidersPickModel()).TextColor(p.ink2).SingleLine().Shrink(1).MinWidth(0)
			}
			mg.Spacer(c)
			mg.Icon(c, icChevD).FontSize(iconSmall).TextColor(p.ink2)
		})
		mg.PopoverBase(c, b, &st.pickOpen, func(panel mg.Element) {
			menuPanel(c, panel).Width(320).Margin(sp1, 0, 0, 0)
			mg.TextInput(c.Key("ask-model-q"), &st.pq).Placeholder(locales.ProvidersSearchModels()).Label(locales.ProvidersSearchModels()).Search().AutoFocus().Margin(0, 0, sp1, 0)
			mg.Scroll(c).MaxHeight(300).Children(func() {
				n := 0
				for _, g := range modelsMatching(groups, st.pq) {
					mg.Row(c).Gap(6).AlignItems(mg.Center).Padding(sp2, sp2, 3, sp2).Children(func() {
						provIcon(c, g, 16, 4, 9)
						mg.Text(c, provName(g)).FontSize(fsCaption).TextColor(p.ink3)
					})
					for _, m := range g.Models {
						n++
						a.pickItem(c, g, m, g.ID == r.Provider && m.ID == r.Model)
					}
				}
				if n == 0 {
					mg.Text(c, locales.ProvidersNoMatchModels()).FontSize(fsSmall).TextColor(p.ink3).Padding(sp3)
				}
			})
			mg.Box(c).Height(1).Background(p.line).Margin(6, 4)
			if menuItem(c, icSettings, locales.ProvidersManage(), mg.Color{}).Clicked() {
				st.pickOpen = false
				a.page, a.set.sec = pageSettings, secProviders
			}
		})
	})
}

// modelsMatching are the providers with those of their models whose
// name, ID or provider's name holds q; all of them for an empty q.
func modelsMatching(groups []models.Provider, q string) []models.Provider {
	q = strings.ToLower(strings.TrimSpace(q))
	var out []models.Provider
	for _, g := range groups {
		h := g
		h.Models = nil
		for _, m := range g.Models {
			if q == "" || strings.Contains(strings.ToLower(m.Label()), q) || strings.Contains(strings.ToLower(m.ID), q) ||
				strings.Contains(strings.ToLower(provName(g)), q) {
				h.Models = append(h.Models, m)
			}
		}
		if len(h.Models) > 0 {
			out = append(out, h)
		}
	}
	return out
}

// pickModel makes a provider's model Ask Automan's.
func (a *app) pickModel(g models.Provider, m models.Model) {
	ref := models.Ref{Provider: g.ID, Model: m.ID}.String()
	if ref != a.settings.PilotModel {
		a.settings.PilotModel = ref
		a.changed()
		a.toasts = append(a.toasts, locales.ProvidersSwitched(m.Label()))
	}
}

// pickItem is a model of the picker.
func (a *app) pickItem(c *mg.Context, g models.Provider, m models.Model, chosen bool) {
	p := pal(c)
	st := &a.prov
	b := mg.ButtonBase(c.Key("pick-"+g.ID+"/"+m.ID)).MinHeight(30).Padding(5, sp2).Radius(rSmall).Gap(sp2).AlignItems(mg.Center).
		Justify(mg.Start).Label(m.Label()).Selected(chosen)
	fg, fg2 := p.ink, p.ink3
	switch {
	case b.Hovered() || b.Focused():
		b.Background(p.accentBtn)
		fg, fg2 = p.white, p.white.Alpha(0.8)
	case chosen:
		b.Background(p.sel)
	}
	if b.Clicked() {
		st.pickOpen = false
		a.pickModel(g, m)
	}
	b.TextColor(fg).Children(func() {
		mg.Box(c).Width(14).Shrink(0).Children(func() {
			if chosen {
				mg.Icon(c, icCheck).FontSize(iconMicro)
			}
		})
		t := mg.Text(c, m.Label()).FontSize(fsBody).SingleLine().Shrink(1).MinWidth(0)
		if m.Name == "" {
			t.Font("monospace").FontSize(fsSmall)
		}
		mg.Spacer(c)
		if r, ok := modelRates(g, m); ok {
			mg.Text(c, usd(r.Input)+" / "+usd(r.Output)).FontSize(fsCaption).TextColor(fg2).FontFeatures("tnum").Shrink(0)
		}
	})
}
