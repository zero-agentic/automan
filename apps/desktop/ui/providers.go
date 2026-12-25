package ui

import (
	"context"
	"errors"
	"maps"
	"math"
	"reflect"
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
	"github.com/zero-agentic/automan/internal/secret"
)

// Settings › Providers: the model services Ask Automan's models come from,
// a list beside the one shown, with its key, its address and its models.
// The list, the checks and which keys are saved are app.prov, which Ask
// Automan's box reads too.

// PilotModels is a Pilot that can ask a provider which models it offers,
// as operator.Runner.ListModels does. ListModels blocks; the client calls it
// off the main thread.
type PilotModels interface {
	ListModels(ctx context.Context, cfg operator.Config) ([]string, error)
}

// provShared is what Settings › Providers keeps for the other screens too.
type provShared struct {
	a *app
	// list is the providers as Settings keeps them, which save writes to
	// app.providers off the main thread; gen counts the saves.
	list *mg.Signal[models.List]
	gen  int
	// shown is the provider Settings › Providers shows.
	shown *mg.Signal[string]
	// checks are the last check of each provider, mchecks of each model
	// (checkKey), and checkRun the model being checked of each provider.
	checks   *mg.Signal[map[string]provCheck]
	mchecks  *mg.Signal[map[string]ai.CheckResult]
	checkRun *mg.Signal[map[string]string]
	// fetching are the providers whose models are being listed.
	fetching *mg.Signal[map[string]bool]
	// keys says which services have an API key saved, by the name it is
	// saved under (operator.Config.KeyName), once looked up off the main
	// thread; looking are those being looked up.
	keys    *mg.Signal[map[string]bool]
	looking map[string]bool
	// pilotModel is the model Ask Automan picked (Settings.PilotModel).
	pilotModel *mg.Memo[string]
	// usage is what the models used in the last 30 days (PilotUsage), read
	// off the main thread at usageAt.
	usage     *mg.Signal[[]hrt.UsageRow]
	usageAt   time.Time
	usageBusy bool
	// scrollAsk brings Ask Automan's settings into view as they show.
	scrollAsk *mg.Signal[bool]
}

// provCheck is how a provider's last check went, and with which model.
type provCheck struct {
	res   ai.CheckResult
	model string
}

func (p *provShared) init(a *app) {
	p.a = a
	l := a.providers.List()
	p.list = mg.NewSignalFunc(l, nil)
	sel := ""
	if len(l) > 0 {
		sel = l[0].ID
		if e := l.Enabled(); len(e) > 0 {
			sel = e[0].ID
		}
	}
	p.shown = mg.NewSignal(sel)
	p.checks = mg.NewSignalFunc(map[string]provCheck{}, nil)
	p.mchecks = mg.NewSignalFunc(map[string]ai.CheckResult{}, nil)
	p.checkRun = mg.NewSignalFunc(map[string]string{}, nil)
	p.fetching = mg.NewSignalFunc(map[string]bool{}, nil)
	p.keys = mg.NewSignalFunc(map[string]bool{}, nil)
	p.looking = map[string]bool{}
	p.pilotModel = a.settings.Select(func(s *Settings) string { return s.PilotModel })
	p.usage = mg.NewSignalFunc[[]hrt.UsageRow](nil, slices.Equal)
	p.scrollAsk = mg.NewSignal(false)
}

// setIn and dropIn change a map a signal holds, as a new map.
func setIn[K comparable, V any](sig *mg.Signal[map[K]V], k K, v V) {
	m := maps.Clone(sig.Peek())
	m[k] = v
	sig.Set(m)
}

func dropIn[K comparable, V any](sig *mg.Signal[map[K]V], k K) {
	if _, ok := sig.Peek()[k]; ok {
		m := maps.Clone(sig.Peek())
		delete(m, k)
		sig.Set(m)
	}
}

// checkKey is a model's key in mchecks.
func checkKey(provider, model string) string { return provider + "\n" + model }

// edit changes the provider of that id, and saves the list; false when it
// is gone.
func (p *provShared) edit(id string, fn func(pr *models.Provider)) bool {
	l := p.list.Peek().Clone()
	i := slices.IndexFunc(l, func(pr models.Provider) bool { return pr.ID == id })
	if i < 0 {
		return false
	}
	fn(&l[i])
	p.save(l)
	return true
}

// save keeps the list, writing it off the main thread.
func (p *provShared) save(l models.List) {
	p.list.Set(l)
	p.gen++
	gen, out, store, a := p.gen, l.Clone(), p.a.providers, p.a
	a.async.Go(func() {
		if err := store.Save(gen, out); err != nil {
			a.post(func() { a.toast(locales.SettingsErrSave(err.Error())) })
		}
	})
}

// askKey reports whether an API key is saved under a name
// (operator.Config.KeyName), and whether that is known yet, followed:
// auth.json is read once, off the main thread.
func (a *app) askKey(name string) (has, known bool) {
	if has, ok := a.prov.keys.Get()[name]; ok {
		return has, true
	}
	a.lookUpKey(name)
	return false, false
}

// lookUpKey reads whether a key is saved, off the main thread, unless it
// is known or being read.
func (a *app) lookUpKey(name string) {
	p := &a.prov
	if _, ok := p.keys.Peek()[name]; ok || p.looking[name] {
		return
	}
	p.looking[name] = true
	store := a.opt.Auth
	a.async.Go(func() {
		has := store.Has(name)
		a.post(func() {
			delete(p.looking, name)
			setIn(p.keys, name, has)
		})
	})
}

// forgetKey has the key looked up again, as after the API refused the
// key or found none.
func (a *app) forgetKey(name string) {
	if !a.prov.looking[name] {
		dropIn(a.prov.keys, name)
	}
}

// keyState is whether a key is saved, and whether that is known yet.
type keyState struct{ has, known bool }

// modelConfig is the operator.Config of a model, without limits.
func modelConfig(m ai.Model) operator.Config {
	return operator.Config{Provider: m.Provider, API: m.API, Model: m.ID, BaseURL: m.BaseURL, Price: m.Cost}
}

// apiNames are the names of models.APIs, as the services name them.
var apiNames = map[ai.API]string{
	ai.APIOpenAICompletions: "OpenAI Chat Completions",
	ai.APIOpenAIResponses:   "OpenAI Responses",
	ai.APIAnthropicMessages: "Anthropic Messages",
}

func apiName(api ai.API) string { return apiNames[api] }

// ProviderName is a provider as Settings names it, in the language shown.
func ProviderName(p models.Provider) string {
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
func provIcon(pr models.Provider, size, radius, font float32) mg.Element {
	logo := providerLogos[pr.ID]
	if logo == nil {
		return appIcon(provShortName(pr), size, radius, font, "")
	}
	if size < 24 {
		return mg.Image(logo).Style(s.Size(size), s.TextColor(pal.ink), s.NoShrink(true))
	}
	return mg.Box().Style(logoTile, s.Size(size), s.Radius(radius)).Children(func() {
		mg.Image(logo).Style(s.Size(size * 0.6))
	})
}

var logoTile = s.Of(s.Background(pal.card), s.BorderWidth(1), s.BorderColor(pal.line), s.Align(s.Center), s.Justify(s.Center),
	s.NoShrink(true), s.TextColor(pal.ink))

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

// provRegions are the entries of p's service in l, one a region, in l's
// order; p alone for a service with one entry.
func provRegions(l models.List, p models.Provider) []models.Provider {
	s, ok := p.Service()
	if !ok || s.Region == "" {
		return []models.Provider{p}
	}
	var out []models.Provider
	for _, q := range l {
		if qs, ok := q.Service(); ok && qs.Region != "" && qs.Name == s.Name {
			out = append(out, q)
		}
	}
	return out
}

// provOthers are the other regions of a provider's service in l.
func provOthers(l models.List, id string) []models.Provider {
	p, ok := l.Find(id)
	if !ok {
		return nil
	}
	return slices.DeleteFunc(provRegions(l, p), func(q models.Provider) bool { return q.ID == id })
}

// provFace is the region of a service its row shows: the one on that Ask
// Automan uses, else one on, else one with its key, else the first;
// followed.
func (a *app) provFace(g []models.Provider) models.Provider {
	face, best := g[0], -1
	for _, p := range g {
		score := 0
		switch has, _ := a.provKey(p); {
		case p.On && a.inUse(p, ""):
			score = 3
		case p.On:
			score = 2
		case has:
			score = 1
		}
		if score > best {
			face, best = p, score
		}
	}
	return face
}

// provLocal reports whether a provider runs on the person's computer.
func provLocal(p models.Provider) bool {
	s, ok := p.Service()
	return ok && s.Local
}

// provKey reports whether the provider has the key it needs: always for one
// that needs none. known is false while the key was not looked up yet.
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
	ck, checked := a.prov.checks.Get()[p.ID]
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

// provStatus is a provider's state, in words and in kind, followed.
func (a *app) provStatus(p models.Provider) (string, provStateKind) {
	has, known := a.provKey(p)
	switch {
	case !p.On && (has || !known || p.KeyOptional()):
		return locales.ProvidersStateOff(), provOff
	case !p.On:
		return locales.ProvidersStateNotSet(), provOff
	case known && !has:
		return locales.ProvidersStateNoKey(), provWarn
	case a.prov.checkRun.Get()[p.ID] != "":
		return locales.ProvidersStateChecking(), provRunning
	}
	if ck, ok := a.prov.checks.Get()[p.ID]; ok && !ck.res.OK {
		return locales.ProvidersStateFailed(), provBad
	}
	if !slices.ContainsFunc(p.Models, func(m models.Model) bool { return m.On }) {
		return locales.ProvidersStateNoModel(), provWarn
	}
	return locales.ProvidersStateReady(), provOK
}

// pilotRef is the model Ask Automan picked, followed.
func (a *app) pilotRef() models.Ref { return models.ParseRef(a.prov.pilotModel.Get()) }

// inUse reports whether Ask Automan uses the provider, and the model when
// one is given, followed.
func (a *app) inUse(p models.Provider, model string) bool {
	r := a.pilotRef()
	return r.Provider == p.ID && r.Model != "" && (model == "" || r.Model == model)
}

// pickOK reports, followed, whether Ask Automan's model can be used: it
// resolves, and its provider is usable.
func (a *app) pickOK() bool {
	r := a.pilotRef()
	l := a.prov.list.Get()
	if _, ok := l.Resolve(r); !ok {
		return false
	}
	p, ok := l.Find(r.Provider)
	return ok && a.provUsable(p)
}

// pickable are the providers whose models may be picked, with only those
// models, followed.
func (a *app) pickable() []models.Provider {
	var out []models.Provider
	for _, p := range a.prov.list.Get().Enabled() {
		if a.provUsable(p) {
			out = append(out, p)
		}
	}
	return out
}

// defaultRates is what Automan knows a model costs.
func defaultRates(m ai.Model) (ai.ModelCostRates, bool) {
	m.Cost = nil
	return models.Rates(providers.Normalize(m), timeNow())
}

// modelInfo is a provider's model with what the catalog knows of it, or
// what the person said it can do, and the person's price.
func modelInfo(p models.Provider, m models.Model) ai.Model { return models.List{p}.Describe(p.LLM(m)) }

// modelRates is what a model costs: what the person said, or what Automan
// knows.
func modelRates(p models.Provider, m models.Model) (ai.ModelCostRates, bool) {
	return models.Rates(modelInfo(p, m), timeNow())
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

// modelCaps are, on the line under a model's name, whether it reads
// pictures and reasons, and its context window; capsText says them.
func modelCaps(info ai.Model, size float32) {
	if readsPictures(info) {
		mg.Icon(icPicture).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3), s.NoShrink(true))
	}
	if info.Reasoning {
		mg.Icon(icBulb).Style(s.FontSize(iconMicro), s.TextColor(pal.ink3), s.NoShrink(true))
	}
	if info.ContextWindow > 0 {
		mg.Text(tokenCount(int64(info.ContextWindow))).Style(s.FontSize(size), s.TextColor(pal.ink3), s.FontFeatures("tnum"),
			s.SingleLine(true), s.NoShrink(true))
	}
}

// openProvider shows a provider in Settings › Providers.
func (a *app) openProvider(id string) {
	a.prov.shown.Set(id)
	a.openSettings(secProviders)
}

// runProviderCheck checks a model of a provider off the main thread
// (PilotChecker): model, or the one Ask Automan uses, the first on, or
// the first.
func (a *app) runProviderCheck(id, model string) {
	ck, ok := a.opt.Pilot.(PilotChecker)
	p := &a.prov
	pr, found := p.list.Peek().Find(id)
	if !ok || !found {
		return
	}
	if model == "" {
		r := models.ParseRef(p.pilotModel.Peek())
		for _, m := range pr.Models {
			if model == "" && m.On || r.Provider == id && r.Model == m.ID && m.On {
				model = m.ID
			}
		}
		if model == "" && len(pr.Models) > 0 {
			model = pr.Models[0].ID
		}
	}
	m, ok := pr.Model(model)
	if !ok {
		return
	}
	cfg := modelConfig(pr.LLM(m))
	setIn(p.checkRun, id, model)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), checkWait)
		defer cancel()
		r := ck.Check(ctx, cfg)
		a.post(func() {
			if p.checkRun.Peek()[id] != model {
				return // another check started since
			}
			dropIn(p.checkRun, id)
			setIn(p.checks, id, provCheck{res: r, model: model})
			setIn(p.mchecks, checkKey(id, model), r)
			if r.Problem == ai.CheckNoKey || r.Problem == ai.CheckBadKey {
				a.forgetKey(cfg.KeyName())
			}
			a.readUsage() // the check used a few tokens
		})
	})
}

// fetchModels adds the models a provider offers that it lacks, off; on
// for a provider just added (all), which is then checked.
func (a *app) fetchModels(id string, all bool) {
	pm, ok := a.opt.Pilot.(PilotModels)
	p := &a.prov
	pr, found := p.list.Peek().Find(id)
	if !ok || !found || p.fetching.Peek()[id] {
		return
	}
	cfg := modelConfig(pr.LLM(models.Model{ID: "-"}))
	setIn(p.fetching, id, true)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), checkWait)
		defer cancel()
		ids, err := pm.ListModels(ctx, cfg)
		a.post(func() {
			dropIn(p.fetching, id)
			if err != nil {
				a.toast(locales.ProvidersFetchFailed(err.Error()))
				return
			}
			n := 0
			p.edit(id, func(pr *models.Provider) {
				for _, mid := range ids {
					if _, ok := pr.Model(mid); !ok {
						pr.Models = append(pr.Models, models.Model{ID: mid, On: all})
						n++
					}
				}
			})
			a.toast(locales.ProvidersFetched(n))
			if all && n > 0 {
				a.runProviderCheck(id, "")
			}
		})
	})
}

// saveProviderKey saves a provider's API key in auth.json off the main
// thread, turns the provider on unless another region of its service is,
// and checks it; done gets how it went, on
// the main thread. The key is never read back.
func (a *app) saveProviderKey(id, key string, done func(error)) {
	p := &a.prov
	pr, ok := p.list.Peek().Find(id)
	key = strings.TrimSpace(key)
	if !ok || key == "" {
		return
	}
	name := pr.KeyName()
	store := a.opt.Auth
	a.async.Go(func() {
		err := store.Save(name, key)
		a.post(func() {
			done(err)
			if err != nil {
				return
			}
			setIn(p.keys, name, true)
			pr, ok := p.list.Peek().Find(id)
			if !ok {
				return
			}
			if pr.On || slices.ContainsFunc(provOthers(p.list.Peek(), id), func(o models.Provider) bool { return o.On }) {
				a.toast(locales.SettingsAskKeySavedToast())
			} else {
				p.edit(id, func(pr *models.Provider) {
					pr.On = true
					firstOn(pr)
				})
				a.toast(locales.ProvidersKeySavedOn(ProviderName(pr)))
			}
			a.runProviderCheck(id, "")
		})
	})
}

// removeProviderKey removes a provider's API key, which turns it off; done
// gets how it went, on the main thread.
func (a *app) removeProviderKey(id string, done func(error)) {
	p := &a.prov
	pr, ok := p.list.Peek().Find(id)
	if !ok {
		return
	}
	name := pr.KeyName()
	store := a.opt.Auth
	a.async.Go(func() {
		err := store.Delete(name)
		if errors.Is(err, secret.ErrNotFound) {
			err = nil
		}
		a.post(func() {
			done(err)
			if err != nil {
				return
			}
			setIn(p.keys, name, false)
			dropIn(p.checks, id)
			if pr, ok := p.list.Peek().Find(id); ok && pr.On && !pr.KeyOptional() {
				p.edit(id, func(pr *models.Provider) { pr.On = false })
			}
			a.toast(locales.SettingsAskKeyRemovedToast())
		})
	})
}

// firstOn turns on a provider's first model when none is on.
func firstOn(p *models.Provider) {
	if len(p.Models) > 0 && !slices.ContainsFunc(p.Models, func(m models.Model) bool { return m.On }) {
		p.Models[0].On = true
	}
}

// setProviderOn turns a provider on, checking it, or off.
func (a *app) setProviderOn(id string, on bool) {
	pr, ok := a.prov.list.Peek().Find(id)
	if !ok {
		return
	}
	a.prov.edit(id, func(pr *models.Provider) {
		pr.On = on
		if on {
			firstOn(pr)
		}
	})
	if on {
		for _, o := range provOthers(a.prov.list.Peek(), id) {
			if o.On {
				a.prov.edit(o.ID, func(pr *models.Provider) { pr.On = false })
				a.toast(locales.ProvidersTurnedOff(ProviderName(o)))
			}
		}
		a.runProviderCheck(id, "")
		return
	}
	a.toast(locales.ProvidersTurnedOff(ProviderName(pr)))
}

// setModelOn turns a model of a provider on or off.
func (a *app) setModelOn(id, model string, on bool) {
	a.prov.edit(id, func(pr *models.Provider) {
		if j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model }); j >= 0 {
			pr.Models[j].On = on
		}
	})
}

// setProviderURL saves a provider's address and checks it again, and
// returns the address as kept: empty, or the service's own address, is the
// service's own, which the field shows only as its placeholder. false is
// an address that is not one.
func (a *app) setProviderURL(id, v string) (string, bool) {
	pr, ok := a.prov.list.Peek().Find(id)
	if !ok {
		return v, true
	}
	v = strings.TrimRight(strings.TrimSpace(v), "/")
	if !pr.Custom() && v == pr.DefaultURL() {
		v = ""
	}
	if (v != "" || pr.Custom()) && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://") {
		return v, false
	}
	if v == pr.BaseURL {
		return v, true
	}
	a.prov.edit(id, func(pr *models.Provider) { pr.BaseURL = v })
	a.toast(locales.ProvidersURLSaved())
	if has, _ := a.provKey(pr); has && pr.On {
		a.runProviderCheck(id, "")
	}
	return v, true
}

// setProviderAPI changes the API a provider the person added speaks, and
// checks it again.
func (a *app) setProviderAPI(id string, api ai.API) {
	pr, ok := a.prov.list.Peek().Find(id)
	if !ok || pr.API == api {
		return
	}
	a.prov.edit(id, func(pr *models.Provider) { pr.API = api })
	a.toast(locales.ProvidersAPIChanged(apiName(api)))
	if pr.On {
		a.runProviderCheck(id, "")
	}
}

// addModel adds a model typed in, on; false when the provider has it.
func (a *app) addModel(id, model string) bool {
	pr, ok := a.prov.list.Peek().Find(id)
	model = strings.TrimSpace(model)
	if !ok || model == "" {
		return false
	}
	if _, ok := pr.Model(model); ok {
		a.toast(locales.ProvidersModelExists(model))
		return false
	}
	a.prov.edit(id, func(pr *models.Provider) {
		pr.Models = append([]models.Model{{ID: model, On: true, Hand: true}}, pr.Models...)
	})
	a.toast(locales.ProvidersModelAdded(model))
	return true
}

// removeModel removes a model added by hand.
func (a *app) removeModel(id, model string) {
	a.prov.edit(id, func(pr *models.Provider) {
		pr.Models = slices.DeleteFunc(pr.Models, func(m models.Model) bool { return m.ID == model })
	})
	a.toast(locales.ProvidersModelRemoved(model))
}

// rateList are the rates in the order of the gear's fields: input, output,
// cache read and cache write.
func rateList(r ai.ModelCostRates) [4]float64 {
	return [4]float64{r.Input, r.Output, r.CacheRead, r.CacheWrite}
}

// setModelPrice saves the prices typed for a model: none when every field
// is empty; an empty one is Automan's rate, or nothing when it has none.
// false is a price that is not one.
func (a *app) setModelPrice(id, model string, prices [4]string) bool {
	pr, ok := a.prov.list.Peek().Find(id)
	m, found := pr.Model(model)
	if !ok || !found {
		return true
	}
	def, _ := defaultRates(pr.LLM(m))
	vals, typed := rateList(def), false
	for k, v := range prices {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || math.IsInf(f, 0) || math.IsNaN(f) {
			return false
		}
		vals[k], typed = f, true
	}
	var price *ai.ModelCost
	if typed {
		price = &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: vals[0], Output: vals[1], CacheRead: vals[2], CacheWrite: vals[3]}}
	}
	if !reflect.DeepEqual(m.Price, price) {
		a.prov.edit(id, func(pr *models.Provider) {
			if j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model }); j >= 0 {
				pr.Models[j].Price = price
			}
		})
	}
	return true
}

// addProvider adds a provider of the person's, on, with its key when one
// was typed, then fetches its models; it returns its id.
func (a *app) addProvider(name, url string, api ai.API, key string) string {
	p := &a.prov
	l := p.list.Peek().Clone()
	pr := models.Provider{ID: models.NewID(l), Name: strings.TrimSpace(name), API: api,
		BaseURL: strings.TrimRight(strings.TrimSpace(url), "/"), On: true}
	p.save(append(l, pr))
	p.shown.Set(pr.ID)
	a.toast(locales.ProvidersAdded(pr.Name))
	k := strings.TrimSpace(key)
	if k == "" {
		a.fetchModels(pr.ID, true)
		return pr.ID
	}
	kn, store := pr.KeyName(), a.opt.Auth
	a.async.Go(func() {
		err := store.Save(kn, k)
		a.post(func() {
			if err != nil {
				a.toast(locales.SettingsAskKeyErrSave(err.Error()))
				return
			}
			setIn(p.keys, kn, true)
			a.fetchModels(pr.ID, true)
		})
	})
	return pr.ID
}

// renameProvider renames a provider the person added.
func (a *app) renameProvider(id, name string) {
	if name = strings.TrimSpace(name); name != "" {
		a.prov.edit(id, func(pr *models.Provider) { pr.Name = name })
	}
}

// removeProvider removes a provider the person added, and its key, and
// shows the first.
func (a *app) removeProvider(id string) {
	p := &a.prov
	l := p.list.Peek().Clone()
	i := slices.IndexFunc(l, func(pr models.Provider) bool { return pr.ID == id })
	if i < 0 {
		return
	}
	pr := l[i]
	l = slices.Delete(l, i, i+1)
	p.save(l)
	dropIn(p.checks, id)
	name, store := pr.KeyName(), a.opt.Auth
	a.async.Go(func() {
		if err := store.Delete(name); err != nil && !errors.Is(err, secret.ErrNotFound) {
			a.post(func() { a.toast(locales.SettingsAskKeyErrRemove(err.Error())) })
		}
	})
	a.toast(locales.ProvidersRemoved(ProviderName(pr)))
	if len(l) > 0 {
		p.shown.Set(l[0].ID)
	}
}

// pickModel makes a provider's model Ask Automan's.
func (a *app) pickModel(g models.Provider, m models.Model) {
	ref := models.Ref{Provider: g.ID, Model: m.ID}.String()
	if ref != a.settings.Peek().PilotModel {
		a.changeSettings(func(s *Settings) { s.PilotModel = ref })
		a.toast(locales.ProvidersSwitched(m.Label()))
	}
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
				strings.Contains(strings.ToLower(ProviderName(g)), q) {
				h.Models = append(h.Models, m)
			}
		}
		if len(h.Models) > 0 {
			out = append(out, h)
		}
	}
	return out
}

// modelHolds reports whether a model's name or ID holds q, lower case.
func modelHolds(m models.Model, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(m.Label()), q) || strings.Contains(strings.ToLower(m.ID), q)
}

// --- the page ---

// The questions a provider's page asks before it does something to what
// Ask Automan uses: turn the provider off, turn it on in place of its
// service's other region, remove its key, remove it, or turn off one of
// its models (confirmModel and the model's ID).
const (
	confirmKey    = "key"
	confirmOff    = "off"
	confirmRegion = "region"
	confirmRemove = "remove"
	confirmModel  = "model:"
)

// settingsProviders is Settings › Providers: the list on the left, the
// provider shown on the right.
func (a *app) settingsProviders() {
	adding := mg.NewSignal(false)
	rename := newNameForm()
	mg.Row().Style(providersPage).Children(func() {
		a.providerList(adding)
		mg.DynamicOn(a.prov.shown.Get, func(id string) {
			mg.ScrollView().Style(s.Grow(1), s.MinWidth(0), swapIn).Children(func() {
				mg.Column().Style(s.Gap(sp3), s.Padding(0, sp1, sp4, 0)).Children(func() {
					mg.Show(func() bool { _, ok := a.prov.list.Get().Find(id); return ok }, func() {
						a.providerDetail(id, rename)
					})
				})
			})
		})
	})
	a.addProviderSheet(adding)
	a.nameSheet(rename)
}

var providersPage = s.Of(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(sp6, sp5), s.Gap(sp4), s.Align(s.Stretch))

// provRow is a service's row of the list: the region it shows (face) and
// the IDs of all its regions.
type provRow struct {
	face models.Provider
	ids  []string
	on   bool
}

// provRows are the rows the list shows, on and off, that q matches.
type provRows struct{ on, off []provRow }

// providerList is the providers, on and off, with a search and Add
// Provider.
func (a *app) providerList(adding *mg.Signal[bool]) {
	q := mg.NewSignal("")
	type group struct {
		row  provRow
		regs []models.Provider
	}
	groups := mg.NewMemoFunc(func() []group {
		l := a.prov.list.Get()
		seen := map[string]bool{}
		var out []group
		for _, pr := range l {
			if seen[pr.ID] {
				continue
			}
			g := group{regs: provRegions(l, pr)}
			g.row.face = a.provFace(g.regs)
			for _, p := range g.regs {
				seen[p.ID] = true
				g.row.ids = append(g.row.ids, p.ID)
				g.row.on = g.row.on || p.On
			}
			out = append(out, g)
		}
		return out
	}, func(x, y []group) bool { return reflect.DeepEqual(x, y) })
	matches := func(pr models.Provider, query string) bool {
		return strings.Contains(strings.ToLower(ProviderName(pr)), query) ||
			slices.ContainsFunc(pr.Models, func(m models.Model) bool { return strings.Contains(strings.ToLower(m.ID), query) })
	}
	rows := mg.NewMemoFunc(func() provRows {
		query := strings.ToLower(strings.TrimSpace(q.Get()))
		var r provRows
		for _, g := range groups.Get() {
			if query != "" && !slices.ContainsFunc(g.regs, func(p models.Provider) bool { return matches(p, query) }) {
				continue
			}
			if g.row.on {
				r.on = append(r.on, g.row)
			} else {
				r.off = append(r.off, g.row)
			}
		}
		return r
	}, func(x, y provRows) bool { return reflect.DeepEqual(x, y) })
	count := func() string {
		gs := groups.Get()
		on := 0
		for _, g := range gs {
			if g.row.on {
				on++
			}
		}
		return locales.ProvidersEnabledCount(on, len(gs))
	}
	mg.Column().Style(provListBox).Label(locales.SettingsSectionProviders()).Children(func() {
		mg.Row().Style(s.Padding(sp3+2, sp4, sp2, sp4), s.Align(s.Baseline)).Children(func() {
			mg.Text(locales.SettingsSectionProviders()).Style(headline, s.Grow(1)).Role(mg.RoleHeading)
			mg.Text(count).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.FontFeatures("tnum"))
		})
		mg.TextInput(q).Placeholder(locales.ProvidersSearch()).Search().Label(locales.ProvidersSearch()).Style(s.Margin(0, sp3, sp1, sp3))
		mg.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(0, sp3, sp2, sp3)).Children(func() {
			mg.Show(func() bool { r := rows.Get(); return len(r.on)+len(r.off) == 0 }, func() {
				mg.Text(locales.ProvidersNoMatch()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.TextAlign(s.Center), s.Padding(sp5, sp3))
			})
			provSel := mg.NewSelector(a.prov.shown)
			for _, sec := range []struct {
				title string
				list  func() []provRow
			}{
				{locales.ProvidersSectionOn(), func() []provRow { return rows.Get().on }},
				{locales.ProvidersSectionOff(), func() []provRow { return rows.Get().off }},
			} {
				mg.Show(func() bool { return len(sec.list()) > 0 }, func() {
					mg.Text(sec.title).Style(s.FontSize(fsCaption), s.FontWeight(fwMedium), s.TextColor(pal.ink3), s.Padding(sp3, sp2, sp1, sp2))
				})
				mg.For(sec.list, func(r provRow) string { return r.ids[0] }, func(r provRow) { a.providerItem(r, provSel) })
			}
		})
		mg.Row().Style(s.Justify(s.Center), s.Padding(10), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line)).Children(func() {
			linkButton("+ " + locales.ProvidersAdd()).OnClick(func() { adding.Set(true) })
		})
	})
}

var (
	provListBox = s.Of(s.Width(268), s.NoShrink(true), s.Background(pal.group), s.BorderWidth(1), s.BorderColor(pal.line), s.Radius(rCard),
		s.Overflow(s.Clip))
	// Every row has the border, clear unless selected, so that selecting
	// one moves nothing: a border takes room inside the row.
	provItem = s.Of(s.Padding(7, sp2), s.Radius(rControl), s.Gap(10), s.Align(s.Center), s.Justify(s.Start), s.MarginTop(1),
		s.BorderWidth(1), s.BorderColor(s.Transparent), s.TextColor(pal.ink), fade, s.Hover(s.Background(pal.bg3.Alpha(0.6))))
	provItemOn = s.Of(s.Background(pal.panel), s.BorderColor(pal.line2), s.Hover(s.Background(pal.panel)))
)

// providerItem is a service's row of the list, which shows one of its
// regions; it is made anew as the row changes.
func (a *app) providerItem(r provRow, provSel *mg.Selector[string]) {
	pr := r.face
	merged := len(r.ids) > 1
	on := func() bool { return slices.ContainsFunc(r.ids, provSel.Is) }
	used := func() bool { return pr.On && a.inUse(pr, "") }
	line := func() string {
		label, _ := a.provStatus(pr)
		switch {
		case used():
			m, _ := pr.Model(a.pilotRef().Model)
			return locales.ProvidersInUseLine(m.Label())
		case label == locales.ProvidersStateNotSet():
			return label
		case len(pr.Models) == 0:
			return locales.ProvidersNoModels()
		}
		n := 0
		for _, m := range pr.Models {
			if m.On {
				n++
			}
		}
		return locales.ProvidersModelCount(n, len(pr.Models))
	}
	name := ProviderName(pr)
	if merged {
		name = provShortName(pr)
	}
	mg.ButtonBase().Style(provItem, s.When(on, provItemOn)).AccessSelected(on).Label(name).
		OnClick(func() {
			if !mg.Untrack(on) {
				a.prov.shown.Set(pr.ID)
			}
		}).Children(func() {
		provIcon(pr, 30, rControl, 13)
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				mg.Text(provShortName(pr)).Style(s.FontWeight(fwMedium), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				provTags(pr, !merged || pr.On)
			})
			mg.Text(line).Style(s.FontSize(fsCaption), s.TextColor(pal.ink2), s.SingleLine(true), s.When(used, s.TextColor(pal.accentInk)))
		})
		mg.DynamicOn(func() provStateKind { _, k := a.provStatus(pr); return k }, func(k provStateKind) {
			provDot(k).Tooltip(func() string { label, _ := a.provStatus(pr); return label })
		})
	})
}

// provTags are a provider's tags: its region where region says, local or
// custom.
func provTags(pr models.Provider, region bool) {
	tag := func(text string) { mg.Text(text).Style(provTag) }
	if r := provRegion(pr); r != "" && region {
		tag(r)
	}
	if provLocal(pr) {
		tag(locales.ProvidersTagLocal())
	}
	if pr.Custom() {
		tag(locales.ProvidersTagCustom())
	}
}

var provTag = s.Of(s.FontSize(10.5), s.TextColor(pal.ink2), s.Padding(0, 4), s.Radius(4), s.BorderWidth(1), s.BorderColor(pal.line2),
	s.NoShrink(true))

// provDot is a provider's state as a dot.
func provDot(kind provStateKind) mg.Element {
	switch kind {
	case provOK:
		return dot(pal.green, still)
	case provWarn:
		return dot(pal.amberDot, still)
	case provBad:
		return dot(pal.red, still)
	case provRunning:
		return dot(pal.accent, func() bool { return true })
	}
	return dot(pal.line2, still)
}

// provBadge is a provider's state as a badge.
func (a *app) provBadge(pr func() models.Provider) {
	mg.DynamicOn(func() provStateKind { _, k := a.provStatus(pr()); return k }, func(kind provStateKind) {
		bg, fg := pal.bg3, pal.ink2
		switch kind {
		case provOK:
			bg, fg = pal.green.Alpha(0.14), pal.green
		case provWarn:
			bg, fg = pal.amberTint, pal.amber
		case provBad:
			bg, fg = pal.redTint, pal.red
		}
		mg.Text(func() string { label, _ := a.provStatus(pr()); return label }).
			Style(provBadgeStyle, s.TextColor(fg), s.Background(bg))
	})
}

var provBadgeStyle = s.Of(s.FontSize(fsCaption), s.FontWeight(fwMedium), s.Padding(1, sp2), s.Radius(999), s.NoShrink(true))

// providerPage is what the page of a provider keeps while it shows: the
// question asked, and the model whose prices show with what is typed in
// them.
type providerPage struct {
	a       *app
	id      string
	pr      *mg.Memo[models.Provider]
	confirm *mg.Signal[string]
	// gear is the model whose prices and capabilities show, prices what
	// is typed in them, and priceErr why they were not kept.
	gear     *mg.Signal[string]
	prices   [4]*mg.Signal[string]
	priceErr *mg.Signal[string]
	caps     *capsForm
}

// providerDetail is a provider: its header, its check, key, address and
// models.
func (a *app) providerDetail(id string, rename *nameForm) {
	pg := &providerPage{a: a, id: id, confirm: mg.NewSignal(""), gear: mg.NewSignal(""), priceErr: mg.NewSignal(""), caps: newCapsForm()}
	for i := range pg.prices {
		pg.prices[i] = mg.NewSignal("")
	}
	pg.pr = mg.NewMemoFunc(func() models.Provider {
		pr, _ := a.prov.list.Get().Find(id)
		return pr
	}, func(x, y models.Provider) bool { return reflect.DeepEqual(x, y) })
	pr := pg.pr.Get
	first := pg.pr.Peek()
	mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
		mg.DynamicOn(func() string { return provShortName(pr()) }, func(string) { provIcon(pg.pr.Peek(), 40, 10, 17) })
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(func() string { return provShortName(pr()) }).
					Style(titleText, s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Role(mg.RoleHeading)
				a.provBadge(pr)
			})
			mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				mg.Text(id).Style(s.FontSize(fsCaption), s.Font("monospace"), s.TextColor(pal.ink3)).Selectable()
				mg.Text(func() string { return "· " + apiName(pr().APIOf()) }).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
			})
		})
		pg.checkButton()
		if first.Custom() {
			button("", btnOpt{icon: icMore, small: true, label: locales.ProvidersMore()}).Tooltip(locales.ProvidersMore()).
				Style(s.Width(smallButtonHeight), s.Padding(0)).
				PopoverMenuButton(func(m *mg.Menu) {
					m.Item(locales.ProvidersRename()).OnClick(func() {
						p := pg.pr.Peek()
						rename.start(locales.ProvidersRenameTitle(p.Name), locales.ProvidersName(), p.Name, func(name string, done func(error)) {
							if strings.TrimSpace(name) != "" {
								a.renameProvider(id, name)
								done(nil)
							}
						})
					})
					m.Item(locales.ProvidersRemove()).Danger().OnClick(func() { pg.confirm.Set(confirmRemove) })
				}, mg.PopoverMenuButtonOptions{Placement: mg.Placement{Align: s.End}})
		}
		pg.onSwitch()
	})
	pg.ask(confirmOff, func() string { return locales.ProvidersOffInUse(ProviderName(pr())) }, locales.ProvidersTurnOff(),
		func() { a.setProviderOn(id, false) })
	pg.ask(confirmRegion, func() string {
		var used string
		for _, o := range provOthers(a.prov.list.Get(), id) {
			if a.inUse(o, "") {
				used = ProviderName(o)
			}
		}
		return locales.ProvidersRegionInUse(used, ProviderName(pr()))
	}, locales.ProvidersTurnOn(), func() { a.setProviderOn(id, true) })
	pg.checkStrip()
	if regs := provRegions(a.prov.list.Peek(), first); len(regs) > 1 {
		pg.regionCard(regs)
	}
	if !provLocal(first) {
		pg.keyCard()
	}
	pg.urlCard()
	pg.modelsCard()
	pg.ask(confirmRemove, func() string { return locales.ProvidersRemoveConfirm(ProviderName(pr())) }, locales.SettingsAskKeyRemove(),
		func() { a.removeProvider(id) })
}

// onSwitch turns the provider on, only with the key it needs, or off,
// asking first when Ask Automan uses it.
func (pg *providerPage) onSwitch() {
	a := pg.a
	on := mg.NewSignal(pg.pr.Peek().On)
	mg.Watch(func() bool { return pg.pr.Get().On }, func(v, _ bool) { on.Set(v) })
	noKey := func() bool {
		pr := pg.pr.Get()
		has, known := a.provKey(pr)
		return known && !has && !pr.On
	}
	toggle(on, ProviderName(pg.pr.Peek())).
		Tooltip(func() string {
			if noKey() {
				return locales.ProvidersKeyFirst()
			}
			return ""
		}).
		OnChange(func() {
			pr := pg.pr.Peek()
			switch want := on.Peek(); {
			case want:
				if has, known := a.provKey(pr); known && !has {
					on.Set(false)
					pg.confirm.Set("")
					pg.wantKey()
					return
				}
				if slices.ContainsFunc(provOthers(a.prov.list.Peek(), pg.id), func(o models.Provider) bool { return o.On && a.inUse(o, "") }) {
					on.Set(false)
					pg.confirm.Set(confirmRegion)
					return
				}
				a.setProviderOn(pg.id, true)
			case a.inUse(pr, ""):
				on.Set(true)
				pg.confirm.Set(confirmOff)
			default:
				a.setProviderOn(pg.id, false)
			}
		})
}

// regionCard is the service's regions, the one shown chosen; choosing
// another shows it.
func (pg *providerPage) regionCard(regs []models.Provider) {
	i := slices.IndexFunc(regs, func(p models.Provider) bool { return p.ID == pg.id })
	sel := mg.NewSignal(i)
	labels := make([]string, len(regs))
	for j, p := range regs {
		labels[j] = provRegion(p)
	}
	provCard(locales.ProvidersRegion(), "", func() {
		segmented(sel, labels...).Label(locales.ProvidersRegion())
	}, func() {})
	mg.Watch(sel.Get, func(j, _ int) {
		if j != i {
			pg.a.prov.shown.Set(regs[j].ID)
		}
	})
}

// wantKey says the provider needs its key first, and opens its field.
func (pg *providerPage) wantKey() {
	pg.a.toast(locales.ProvidersKeyFirst())
	pg.confirm.Set("key-first")
}

// ask is the question of a confirm, while it is asked: in amber, with
// Cancel and a red button that does do.
func (pg *providerPage) ask(confirm string, text func() string, label string, do func()) {
	mg.Show(func() bool { return pg.confirm.Get() == confirm }, func() {
		provConfirm(text, label, func() { pg.confirm.Set("") }, func() {
			pg.confirm.Set("")
			do()
		})
	})
}

// provConfirm is a question in amber with Cancel and a red button.
func provConfirm[V mg.StringValue](text V, label string, cancel, do func()) {
	mg.Row().Style(confirmRow).Role(mg.RoleAlert).Children(func() {
		mg.Text(text).Style(s.FontSize(fsSmall), s.TextColor(pal.amber), s.Grow(1), s.MinWidth(0))
		button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(cancel)
		button(label, btnOpt{small: true, kind: btnRed}).OnClick(do)
	})
}

var confirmRow = s.Of(s.Gap(sp2), s.Align(s.Center), s.Padding(sp2, sp3), s.Radius(rControl), s.Background(pal.amberTint))

// checkButton is Check, which checks the model in use or the first on,
// and the menu beside it that checks any model.
func (pg *providerPage) checkButton() {
	a := pg.a
	if _, ok := a.opt.Pilot.(PilotChecker); !ok {
		return
	}
	off := func() bool {
		pr := pg.pr.Get()
		has, _ := a.provKey(pr)
		return !has || len(pr.Models) == 0
	}
	open := mg.NewSignal(false)
	mg.Row().Style(s.NoShrink(true)).Children(func() {
		button(locales.SettingsAskCheckNow(), btnOpt{small: true}).
			Disabled(func() bool { return off() || a.prov.checkRun.Get()[pg.id] != "" }).
			OnClick(func() { a.runProviderCheck(pg.id, "") })
		chev := mg.ButtonBase().Style(chevButton).Label(locales.ProvidersCheckModel()).Tooltip(locales.ProvidersCheckModel()).
			Disabled(off).Expanded(open).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			mg.Icon(icChevD).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
		})
		mg.PopoverBase(chev, open, func(panel mg.Element) {
			panel.Style(popPanel, s.Width(300))
			tq := mg.NewSignal("")
			mg.TextInput(tq).Placeholder(locales.ProvidersCheckModel()).Search().AutoFocus().
				Label(locales.ProvidersCheckModel()).Style(s.MarginBottom(sp1))
			list := mg.NewMemoFunc(func() []models.Model {
				q := strings.ToLower(strings.TrimSpace(tq.Get()))
				return slices.DeleteFunc(slices.Clone(pg.pr.Get().Models), func(m models.Model) bool { return !modelHolds(m, q) })
			}, slices.Equal)
			mg.ScrollView().Style(s.MaxHeight(280)).Children(func() {
				mg.For(list, func(m models.Model) string { return m.ID }, func(m models.Model) {
					menuItem(icCheck, m.Label(), s.Color{}).OnClick(func() {
						open.Set(false)
						a.runProviderCheck(pg.id, m.ID)
					})
				})
				mg.Show(func() bool { return len(list.Get()) == 0 }, func() {
					mg.Text(locales.ProvidersNoMatchModels()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.Padding(sp3))
				})
			})
		})
	})
}

var chevButton = s.Of(s.Width(24), s.Height(smallButtonHeight), s.Align(s.Center), s.Justify(s.Center), s.Radius(7), s.MarginLeft(4),
	s.BorderWidth(1), s.BorderColor(pal.line2), s.Background(pal.panel), fade, s.Hover(s.Background(pal.bg3)))

// stripState is what the strip of a provider's check says.
type stripState struct {
	running bool
	model   string // the model checked, or being checked
	checked bool
	ok      bool
	text    string // the check's words, or how long it took
	detail  string
}

// checkStrip says how the provider's last check went.
func (pg *providerPage) checkStrip() {
	a := pg.a
	state := func() stripState {
		pr := pg.pr.Get()
		if model := a.prov.checkRun.Get()[pg.id]; model != "" {
			m, _ := pr.Model(model)
			return stripState{running: true, model: m.Label()}
		}
		ck, ok := a.prov.checks.Get()[pg.id]
		if !ok {
			return stripState{}
		}
		m, _ := pr.Model(ck.model)
		if ck.res.OK {
			return stripState{model: m.Label(), checked: true, ok: true, text: strconv.FormatFloat(float64(ck.res.Millis)/1000, 'f', 1, 64)}
		}
		return stripState{model: m.Label(), checked: true, text: checkText(ck.res), detail: checkDetail(ck.res)}
	}
	mg.DynamicOn(state, func(st stripState) {
		switch {
		case st.running:
			mg.Row().Style(stripRow, s.Background(pal.bg3), s.TextColor(pal.ink2)).Role(mg.RoleStatus).Children(func() {
				spinner()
				mg.Text(locales.ProvidersChecking(st.model)).Style(s.FontSize(fsSmall), s.Grow(1), s.MinWidth(0))
			})
		case !st.checked:
		case st.ok:
			mg.Row().Style(stripRow, s.Background(pal.green.Alpha(0.12)), s.TextColor(pal.green)).Role(mg.RoleStatus).Children(func() {
				mg.Icon(icCheck).Style(s.FontSize(iconSmall))
				mg.Text(locales.ProvidersCheckOK(st.model, st.text)).Style(s.FontSize(fsSmall), s.Grow(1), s.MinWidth(0))
			})
		default:
			mg.Column().Style(stripRow, s.Gap(2), s.Background(pal.redTint)).Role(mg.RoleStatus).Children(func() {
				mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
					mg.Icon(icAlert).Style(s.FontSize(iconSmall), s.TextColor(pal.red))
					mg.Text(st.text).Style(s.FontSize(fsSmall), s.TextColor(pal.red), s.Grow(1), s.MinWidth(0))
				})
				if st.detail != "" {
					mg.Text(locales.SettingsAskCheckDetail(st.detail)).
						Style(s.FontSize(fsCaption), s.LineHeight(1.4), s.TextColor(pal.ink2), s.MarginLeft(iconSmall+sp2)).Selectable()
				}
			})
		}
	})
}

var stripRow = s.Of(s.Gap(sp2), s.Align(s.Center), s.Padding(sp2, sp3), s.Radius(rControl))

// provCard is a card of the provider shown, with its title, what goes
// beside it, and what end makes at the title's end.
func provCard[V mg.StringValue](title string, aside V, end func(), fn func()) {
	get := textOf(aside)
	mg.Column().Style(provCardStyle).Label(title).Children(func() {
		mg.Row().Style(s.Gap(10), s.Align(s.Center), s.MinHeight(22)).Children(func() {
			mg.Text(title).Style(s.FontWeight(fwMedium))
			mg.Show(func() bool { return get() != "" }, func() {
				mg.Text(aside).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			})
			mg.Spacer()
			if end != nil {
				mg.Row().Style(s.Gap(sp3), s.Align(s.Center), s.NoShrink(true)).Children(end)
			}
		})
		fn()
	})
}

var provCardStyle = s.Of(s.Gap(sp2), s.Padding(14, sp4), s.Radius(rCard), s.Background(pal.group), s.BorderWidth(1), s.BorderColor(pal.line))

// keyCard is the provider's API key: saved, with Change and Remove, or a
// field to type it in.
func (pg *providerPage) keyCard() {
	a := pg.a
	first := pg.pr.Peek()
	aside := locales.SettingsAskKeyKept()
	if first.KeyOptional() {
		aside = locales.ProvidersKeyOptionalDesc()
	}
	key := func() keyState {
		pr := pg.pr.Get()
		if pr.KeyOptional() {
			has, known := a.askKey(pr.KeyName())
			return keyState{has, known}
		}
		has, known := a.provKey(pr)
		return keyState{has, known}
	}
	editing := mg.NewSignal(false)
	keyErr := mg.NewSignal("")
	// Turning the provider on without its key opens the field.
	mg.Watch(func() bool { return pg.confirm.Get() == "key-first" }, func(v, _ bool) {
		if v {
			editing.Set(true)
			pg.confirm.Set("")
		}
	})
	provCard(locales.SettingsAskKey(), aside, nil, func() {
		mg.DynamicOn(func() keyState {
			k := key()
			if !k.known {
				return keyState{}
			}
			return keyState{has: k.has && !editing.Get(), known: true}
		}, func(k keyState) {
			switch {
			case !k.known:
			case k.has:
				mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
					mg.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1)).Children(func() {
						mg.Icon(icLock).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
						mg.Text(locales.SettingsAskKeySaved()).Style(secondary)
					})
					button(locales.SettingsChange(), btnOpt{small: true}).OnClick(func() {
						keyErr.Set("")
						editing.Set(true)
					})
					button(locales.SettingsAskKeyRemove(), btnOpt{small: true, kind: btnRed}).OnClick(func() { pg.confirm.Set(confirmKey) })
				})
				pg.ask(confirmKey, func() string { return locales.ProvidersKeyRemoveConfirm(ProviderName(pg.pr.Get())) }, locales.SettingsAskKeyRemove(),
					func() {
						a.removeProviderKey(pg.id, func(err error) {
							if err != nil {
								keyErr.Set(locales.SettingsAskKeyErrRemove(err.Error()))
								return
							}
							keyErr.Set("")
						})
					})
			default:
				pg.keyEntry(editing, keyErr)
			}
		})
		redText(keyErr)
	})
}

// keyEntry is the field the key is typed in, with Save, and Cancel while
// a key is saved already.
func (pg *providerPage) keyEntry(editing *mg.Signal[bool], keyErr *mg.Signal[string]) {
	a := pg.a
	typed, show, busy := mg.NewSignal(""), mg.NewSignal(false), mg.NewSignal(false)
	has := mg.Untrack(func() bool { has, _ := a.provKey(pg.pr.Peek()); return has })
	empty := func() bool { return strings.TrimSpace(typed.Get()) == "" }
	save := func() {
		if busy.Peek() || strings.TrimSpace(typed.Peek()) == "" {
			return
		}
		busy.Set(true)
		keyErr.Set("")
		key := typed.Peek()
		typed.Set("")
		show.Set(false)
		a.saveProviderKey(pg.id, key, func(err error) {
			busy.Set(false)
			if err != nil {
				keyErr.Set(locales.SettingsAskKeyErrSave(err.Error()))
				return
			}
			editing.Set(false)
		})
	}
	mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
		keyField(typed, show, editing.Peek()).OnSubmit(save)
		if has {
			button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(func() {
				keyErr.Set("")
				editing.Set(false)
			})
		}
		button(locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary}).
			Disabled(func() bool { return empty() || busy.Get() }).OnClick(save)
		mg.Show(busy, func() { spinner() })
	})
}

// keyField is a password field with an eye that shows what is typed.
func keyField(value *mg.Signal[string], show *mg.Signal[bool], focus bool) *mg.TextInputElement {
	var in *mg.TextInputElement
	mg.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center)).Children(func() {
		in = mg.TextInput(value).Placeholder(locales.SettingsAskKeyPlaceholder()).Password(func() bool { return !show.Get() })
		if focus {
			in.AutoFocus()
		}
		in.Label(locales.SettingsAskKey()).Style(s.Font("monospace"), s.Grow(1), s.MinWidth(0), s.PaddingRight(32))
		label := func() string { return pickText(show.Get(), locales.ProvidersHideKey(), locales.ProvidersShowKey()) }
		mg.ButtonBase().Style(eyeButton).Label(label).Tooltip(label).OnClick(func() { show.Set(!show.Peek()) }).Children(func() {
			mg.Icon(func() *mg.SVG { return pick(show.Get(), icEye, icEyeOff) }).Style(s.FontSize(iconSmall), s.TextColor(pal.ink3))
		})
	})
	return in
}

var eyeButton = s.Of(s.Size(26), s.Align(s.Center), s.Justify(s.Center), s.Radius(rSmall), s.Margin(0, 4, 0, -30), fade,
	s.Hover(s.Background(pal.bg3)))

// pickText is a if on, else b.
func pickText(on bool, a, b string) string {
	if on {
		return a
	}
	return b
}

// urlCard is the provider's address, saved when the field loses the
// focus or on Return, and for one the person added, its API.
func (pg *providerPage) urlCard() {
	a := pg.a
	first := pg.pr.Peek()
	url, urlErr := mg.NewSignal(first.BaseURL), mg.NewSignal("")
	set := func(v string) {
		kept, ok := a.setProviderURL(pg.id, v)
		if !ok {
			urlErr.Set(locales.SettingsAskURLErr())
			return
		}
		urlErr.Set("")
		url.Set(kept)
	}
	changed := func() bool {
		pr := pg.pr.Get()
		return !pr.Custom() && pr.BaseURL != "" && pr.BaseURL != pr.DefaultURL()
	}
	title := locales.SettingsAskURL()
	if first.Custom() {
		title = locales.ProvidersConnection()
	}
	urlField := func() {
		in := mg.TextInput(url).Placeholder(first.DefaultURL()).OnSubmit(func() { set(url.Peek()) })
		in.OnFocus(func(on bool) {
			if !on {
				set(url.Peek())
			}
		})
		in.Label(locales.SettingsAskURL()).Invalid(func() bool { return urlErr.Get() != "" }).
			Style(s.Font("monospace"), s.Grow(1), s.MinWidth(0))
	}
	provCard(title, "", func() {
		mg.Show(changed, func() {
			linkButton(locales.ProvidersURLRestore()).OnClick(func() { set(pg.pr.Peek().DefaultURL()) })
		})
	}, func() {
		if !first.Custom() {
			mg.Row().Children(urlField)
		} else {
			row := func(label string, fn func()) {
				mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
					mg.Text(label).Style(secondary, s.Width(92), s.NoShrink(true))
					fn()
				})
			}
			row(locales.SettingsAskURL(), urlField)
			row(locales.ProvidersAPIType(), func() {
				choiceSelect(locales.ProvidersAPIType(), models.APIs, apiName, func() ai.API { return pg.pr.Get().APIOf() },
					func(api ai.API) { a.setProviderAPI(pg.id, api) }).Style(s.Grow(1))
			})
		}
		mg.Show(func() bool { return urlErr.Get() != "" }, func() { redText(urlErr) }, func() {
			mg.Show(changed, func() {
				mg.Text(locales.ProvidersURLDefault(first.DefaultURL())).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3)).Selectable()
			})
		})
	})
}

// modelsCard is the provider's models: each with its prices, its last
// check and its switch; Fetch List and Add Model.
func (pg *providerPage) modelsCard() {
	a := pg.a
	_, canList := a.opt.Pilot.(PilotModels)
	adding, newModel, mq := mg.NewSignal(false), mg.NewSignal(""), mg.NewSignal("")
	count := func() string {
		on := 0
		ms := pg.pr.Get().Models
		for _, m := range ms {
			if m.On {
				on++
			}
		}
		return strconv.Itoa(on) + " / " + strconv.Itoa(len(ms))
	}
	ids := mg.NewMemoFunc(func() []string {
		out := make([]string, 0, len(pg.pr.Get().Models))
		for _, m := range pg.pr.Get().Models {
			out = append(out, m.ID)
		}
		slices.Sort(out)
		return out
	}, slices.Equal)
	// rank puts the models on first, taken again only as models come or
	// go, so a switch leaves its row where it is.
	rank := mg.NewMemoFunc(func() map[string]int {
		ids.Get()
		ms := slices.Clone(pg.pr.Peek().Models)
		slices.SortStableFunc(ms, func(x, y models.Model) int {
			switch {
			case x.On == y.On:
				return 0
			case x.On:
				return -1
			}
			return 1
		})
		out := make(map[string]int, len(ms))
		for i, m := range ms {
			out[m.ID] = i
		}
		return out
	}, nil)
	shown := mg.NewMemoFunc(func() []models.Model {
		q := strings.ToLower(strings.TrimSpace(mq.Get()))
		r := rank.Get()
		out := slices.DeleteFunc(slices.Clone(pg.pr.Get().Models), func(m models.Model) bool { return !modelHolds(m, q) })
		slices.SortStableFunc(out, func(x, y models.Model) int { return r[x.ID] - r[y.ID] })
		return out
	}, func(x, y []models.Model) bool { return reflect.DeepEqual(x, y) })
	add := func() {
		if a.addModel(pg.id, newModel.Peek()) {
			adding.Set(false)
			newModel.Set("")
		}
	}
	provCard(locales.ProvidersModels(), count, func() {
		if canList {
			mg.Show(func() bool { return a.prov.fetching.Get()[pg.id] }, func() {
				mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					spinner()
					mg.Text(locales.ProvidersFetching()).Style(secondary)
				})
			}, func() {
				linkButton(locales.ProvidersFetch()).
					Disabled(func() bool { has, _ := a.provKey(pg.pr.Get()); return !has }).
					OnClick(func() { a.fetchModels(pg.id, false) })
			})
		}
		linkButton("+ " + locales.ProvidersAddModel()).OnClick(func() {
			newModel.Set("")
			adding.Set(true)
		})
	}, func() {
		many := func() bool { return len(pg.pr.Get().Models) > 6 }
		mg.Show(many, func() {
			label := func() string { return locales.ProvidersModelFilter(len(pg.pr.Get().Models)) }
			mg.TextInput(mq).Placeholder(label).Search().Label(label)
		})
		mg.Show(adding, func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.TextInput(newModel).Placeholder(locales.ProvidersModelID()).OnSubmit(add).AutoFocus().
					Label(locales.ProvidersModelID()).Style(s.Font("monospace"), s.Grow(1), s.MinWidth(0))
				button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(func() { adding.Set(false) })
				button(locales.SettingsAskKeyAdd(), btnOpt{small: true, kind: btnPrimary}).
					Disabled(func() bool { return strings.TrimSpace(newModel.Get()) == "" }).OnClick(add)
			})
		})
		mg.Show(func() bool { return len(pg.pr.Get().Models) == 0 && !adding.Get() }, func() {
			mg.Text(locales.ProvidersNoModelsYet()).Style(emptyLine)
		})
		mg.For(shown, func(m models.Model) string { return m.ID }, pg.modelRow)
		mg.Show(func() bool { return strings.TrimSpace(mq.Get()) != "" && len(shown.Get()) == 0 }, func() {
			mg.Text(locales.ProvidersNoMatchModels()).Style(emptyLine)
		})
	})
}

var emptyLine = s.Of(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.TextAlign(s.Center), s.Padding(sp4))

// modelRow is a model of the provider shown; it is made anew as the
// model changes.
func (pg *providerPage) modelRow(m models.Model) {
	a := pg.a
	pr := pg.pr.Peek()
	info := modelInfo(pr, m)
	inUse := func() bool { return a.inUse(pg.pr.Get(), m.ID) }
	row := mg.Column().Style(modelRowStyle).Label(m.Label()).Description(capsText(info))
	if m.On {
		row.Style(s.Background(pal.panel))
	}
	row.Children(func() {
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Padding(9, 10, 9, sp3)).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					name := mg.Text(m.Label()).Style(s.FontWeight(fwMedium), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Selectable()
					if m.Name == "" {
						name.Style(s.Font("monospace"), s.FontSize(fsSmall))
					}
					if !m.On {
						name.Style(s.TextColor(pal.ink2))
					}
					mg.Show(inUse, func() { mg.Text(locales.ProvidersInUse()).Style(inUsePill) })
					if m.Hand {
						chip(locales.ProvidersModelHand(), nil, false)
					}
					pg.checkMark(m.ID)
				})
				mg.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					modelCaps(info, fsCaption)
					if p := priceText(pr, m); p != "" {
						t := mg.Text(p).Style(s.FontSize(fsCaption), s.TextColor(pal.ink2), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0))
						if m.Price != nil {
							t.Style(s.TextColor(pal.accentInk))
						}
					}
				})
			})
			if m.Hand {
				iconButton(icX, locales.ProvidersModelRemove(m.ID), locales.ProvidersModelRemove(m.ID), false).OnClick(func() {
					if inUse() {
						pg.confirm.Set(confirmModel + m.ID)
						return
					}
					if pg.gear.Peek() == m.ID {
						pg.gear.Set("")
					}
					a.removeModel(pg.id, m.ID)
				})
			}
			open := func() bool { return pg.gear.Get() == m.ID }
			iconButton(icSettings, locales.ProvidersModelSettings(), locales.ProvidersModelSettings(), false).
				Expanded(open).Style(s.When(open, s.Background(pal.bg3))).OnClick(func() { pg.toggleGear(m.ID) })
			on := mg.NewSignal(m.On)
			toggle(on, m.Label()).OnChange(func() {
				if !on.Peek() && inUse() {
					on.Set(true)
					pg.confirm.Set(confirmModel + m.ID)
					return
				}
				a.setModelOn(pg.id, m.ID, on.Peek())
			})
		})
		mg.Show(func() bool { return pg.gear.Get() == m.ID }, func() { pg.modelGear(m) })
		mg.Show(func() bool { return pg.confirm.Get() == confirmModel+m.ID }, func() {
			mg.Column().Style(s.Padding(0, sp2, sp2, sp2)).Children(func() {
				provConfirm(locales.ProvidersModelOffInUse, locales.ProvidersTurnOff(), func() { pg.confirm.Set("") }, func() {
					pg.confirm.Set("")
					a.setModelOn(pg.id, m.ID, false)
				})
			})
		})
	})
}

var (
	modelRowStyle = s.Of(s.Radius(9), s.BorderWidth(1), s.BorderColor(pal.line))
	inUsePill     = s.Of(s.FontSize(fsCaption), s.FontWeight(fwMedium), s.TextColor(pal.accentInk), s.Background(pal.accentTint),
		s.Padding(1, sp2), s.Radius(999), s.NoShrink(true))
)

// checkMark is how a model's last check went, beside its name.
func (pg *providerPage) checkMark(model string) {
	a := pg.a
	type mark struct {
		running, checked, ok bool
		text                 string
	}
	state := func() mark {
		if a.prov.checkRun.Get()[pg.id] == model {
			return mark{running: true}
		}
		r, ok := a.prov.mchecks.Get()[checkKey(pg.id, model)]
		switch {
		case !ok:
			return mark{}
		case r.OK:
			return mark{checked: true, ok: true, text: locales.ProvidersSeconds(strconv.FormatFloat(float64(r.Millis)/1000, 'f', 1, 64))}
		}
		return mark{checked: true, text: checkText(r)}
	}
	mg.DynamicOn(state, func(st mark) {
		switch {
		case st.running:
			spinner()
		case !st.checked:
		case st.ok:
			mg.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true), s.TextColor(pal.green)).Children(func() {
				mg.Icon(icCheck).Style(s.FontSize(iconMicro))
				mg.Text(st.text).Style(s.FontSize(fsCaption))
			})
		default:
			mg.Icon(icAlert).Style(s.FontSize(iconSmall), s.TextColor(pal.red), s.NoShrink(true)).Label(st.text).Tooltip(st.text)
		}
	})
}

// toggleGear shows or hides a model's prices, starting their fields from
// what the person gave.
func (pg *providerPage) toggleGear(model string) {
	if pg.gear.Peek() == model {
		pg.gear.Set("")
		return
	}
	pr := pg.pr.Peek()
	m, _ := pr.Model(model)
	var vals [4]string
	if m.Price != nil {
		for i, v := range rateList(m.Price.ModelCostRates) {
			vals[i] = strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	for i, v := range vals {
		pg.prices[i].Set(v)
	}
	pg.priceErr.Set("")
	pg.caps.load(pr, m)
	pg.gear.Set(model)
}

// savePrices keeps what is typed in a model's prices.
func (pg *providerPage) savePrices(model string) {
	var vals [4]string
	for i, p := range pg.prices {
		vals[i] = p.Peek()
	}
	if !pg.a.setModelPrice(pg.id, model, vals) {
		pg.priceErr.Set(locales.ProvidersPriceBad())
		return
	}
	pg.priceErr.Set("")
}

// modelGear is a model's prices, in and out, then the cache's, Automan's
// own as the fields' placeholders, saved as they lose the focus; above
// them, what a model typed in can do.
func (pg *providerPage) modelGear(m models.Model) {
	a := pg.a
	pr := pg.pr.Peek()
	def, known := defaultRates(pr.LLM(m))
	defs := rateList(def)
	labels := [4]string{locales.ProvidersPriceIn(), locales.ProvidersPriceOut(), locales.ProvidersPriceCacheRead(), locales.ProvidersPriceCacheWrite()}
	field := func(i int) {
		ph := locales.ProvidersPriceUnknown()
		if known {
			ph = strconv.FormatFloat(defs[i], 'f', -1, 64)
		}
		gearField(labels[i], pg.prices[i], ph, locales.ProvidersPriceUnit(), func() { pg.savePrices(m.ID) })
	}
	mg.Column().Style(s.Gap(10), s.Padding(sp3), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line)).Children(func() {
		if m.Hand {
			pg.capsGear(m)
		}
		for _, pair := range [][2]int{{0, 1}, {2, 3}} {
			mg.Row().Style(s.Gap(14)).Children(func() {
				field(pair[0])
				field(pair[1])
			})
		}
		mg.Row().Style(s.Align(s.Center)).Children(func() {
			redText(func() string {
				if e := pg.caps.err.Get(); e != "" {
					return e
				}
				return pg.priceErr.Get()
			})
			mg.Spacer()
			if m.Price != nil || m.Capabilities != nil {
				linkButton(locales.ProvidersPriceReset()).OnClick(func() {
					for _, p := range pg.prices {
						p.Set("")
					}
					pg.savePrices(m.ID)
					a.resetModelCaps(pg.id, m.ID)
					if pr, ok := a.prov.list.Peek().Find(pg.id); ok {
						if m, ok := pr.Model(m.ID); ok {
							pg.caps.load(pr, m)
						}
					}
				})
			}
		})
	})
}

// --- Ask Automan's model ---

// pilotModelRow is Ask Automan's model: a picker of the models of the
// providers that are on, and what is wrong with the one picked.
func (a *app) pilotModelRow() {
	type pick struct {
		cur   models.Provider
		model models.Model
		found bool
	}
	current := mg.NewMemoFunc(func() pick {
		r := a.pilotRef()
		cur, ok := a.prov.list.Get().Find(r.Provider)
		if !ok {
			return pick{}
		}
		m, found := cur.Model(r.Model)
		return pick{cur, m, found}
	}, func(x, y pick) bool { return reflect.DeepEqual(x, y) })
	groups := mg.NewMemoFunc(a.pickable, func(x, y []models.Provider) bool { return reflect.DeepEqual(x, y) })
	type said struct {
		desc string
		warn bool
	}
	desc := mg.NewMemo(func() said {
		p := current.Get()
		switch {
		case a.pickOK():
			d := ProviderName(p.cur)
			if t := priceText(p.cur, p.model); t != "" {
				d += " · " + t
			}
			return said{desc: d}
		case p.found:
			return said{locales.ProvidersPickOff(), true}
		case len(groups.Get()) > 0:
			return said{locales.ProvidersPickNeeded(), true}
		}
		return said{desc: locales.ProvidersNoUsableDesc()}
	})
	none := func() bool { return len(groups.Get()) == 0 && !current.Get().found }
	open := mg.NewSignal(false)
	groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), false).Children(func() {
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Text(locales.SettingsAskModel()).Style(s.FontWeight(fwMedium))
			mg.Text(func() string { return desc.Get().desc }).
				Style(secondary, s.LineHeight(1.4), s.When(func() bool { return desc.Get().warn }, s.TextColor(pal.amber)))
		})
		mg.Show(none, func() {
			button(locales.ProvidersAdd(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() { a.openSettings(secProviders) })
		})
		b := mg.ButtonBase().Style(pickerButton, s.When(func() bool { return desc.Get().warn }, s.BorderColor(pal.amberEdge))).
			Label(locales.ProvidersPickModel()).Disabled(none).Expanded(open).OnClick(func() { open.Set(!open.Peek()) })
		b.Children(func() {
			mg.DynamicOn(func() string { p := current.Get(); return p.cur.ID + "/" + p.model.ID + pickText(p.found, "+", "") }, func(string) {
				p := current.Peek()
				switch {
				case p.found:
					provIcon(p.cur, 18, 5, 10)
					mg.Text(p.model.Label()).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
						s.When(func() bool { return !a.pickOK() }, s.Strikethrough(true), s.TextColor(pal.ink3)))
				default:
					mg.Text(func() string {
						return pickText(len(groups.Get()) == 0, locales.ProvidersNoUsable(), locales.ProvidersPickModel())
					}).Style(s.TextColor(pal.ink2), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				}
			})
			mg.Spacer()
			mg.Icon(icChevD).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
		})
		mg.PopoverBase(b, open, func(panel mg.Element) {
			panel.Style(popPanel, s.Width(320))
			pq := mg.NewSignal("")
			mg.TextInput(pq).Placeholder(locales.ProvidersSearchModels()).Search().AutoFocus().
				Label(locales.ProvidersSearchModels()).Style(s.MarginBottom(sp1))
			matching := mg.NewMemoFunc(func() []models.Provider { return modelsMatching(groups.Get(), pq.Get()) },
				func(x, y []models.Provider) bool { return reflect.DeepEqual(x, y) })
			mg.ScrollView().Style(s.MaxHeight(300)).Children(func() {
				mg.For(matching, func(g models.Provider) string { return g.ID }, func(g models.Provider) {
					mg.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(sp2, sp2, 3, sp2)).Children(func() {
						provIcon(g, 16, 4, 9)
						mg.Text(ProviderName(g)).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
					})
					for _, m := range g.Models {
						a.pickItem(g, m, func() { open.Set(false) })
					}
				})
				mg.Show(func() bool { return len(matching.Get()) == 0 }, func() {
					mg.Text(locales.ProvidersNoMatchModels()).Style(s.FontSize(fsSmall), s.TextColor(pal.ink3), s.Padding(sp3))
				})
			})
			mg.Box().Style(s.Height(1), s.Background(pal.line), s.Margin(6, 4))
			menuItem(icSettings, locales.ProvidersManage(), s.Color{}).OnClick(func() {
				open.Set(false)
				a.openSettings(secProviders)
			})
		})
	})
}

var pickerButton = s.Of(s.Width(250), s.Height(smallButtonHeight+2), s.Padding(0, 10), s.Radius(7), s.Gap(sp2), s.Align(s.Center),
	s.BorderWidth(1), s.BorderColor(pal.line2), s.Background(pal.panel), fade, s.Hover(s.Background(pal.bg3)))

// pickItem is a model of the picker; chosen picks it, then runs picked.
func (a *app) pickItem(g models.Provider, m models.Model, picked func()) {
	chosen := func() bool { r := a.pilotRef(); return g.ID == r.Provider && m.ID == r.Model }
	mg.ButtonBase().Style(pickRow, s.When(chosen, s.Background(pal.sel))).Group().Label(m.Label()).AccessSelected(chosen).
		OnClick(func() {
			picked()
			a.pickModel(g, m)
		}).Children(func() {
		mg.Box().Style(s.Width(14), s.NoShrink(true)).Children(func() {
			mg.Show(chosen, func() { mg.Icon(icCheck).Style(s.FontSize(iconMicro)) })
		})
		t := mg.Text(m.Label()).Style(s.FontSize(fsBody), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		if m.Name == "" {
			t.Style(s.Font("monospace"), s.FontSize(fsSmall))
		}
		mg.Spacer()
		if r, ok := modelRates(g, m); ok {
			mg.Text(usd(r.Input) + " / " + usd(r.Output)).Style(pickPrice)
		}
	})
}

var (
	pickRow = s.Of(s.MinHeight(30), s.Padding(5, sp2), s.Radius(rSmall), s.Gap(sp2), s.Align(s.Center), s.Justify(s.Start), s.TextColor(pal.ink),
		s.Hover(s.Background(pal.accentBtn), s.TextColor(pal.white)), s.Focused(s.Background(pal.accentBtn), s.TextColor(pal.white)))
	pickPrice = s.Of(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.FontFeatures("tnum"), s.NoShrink(true),
		s.GroupHover(s.TextColor(pal.white.Alpha(0.8))))
)

// --- Add Provider ---

// addProviderSheet is Add Provider: a name, an address, an API and a key
// if it needs one. Adding fetches its models, on, and checks it.
func (a *app) addProviderSheet(open *mg.Signal[bool]) {
	sheet(open, func() {
		name, url, key := mg.NewSignal(""), mg.NewSignal(""), mg.NewSignal("")
		api, show := mg.NewSignal(models.APIs[0]), mg.NewSignal(false)
		badURL := func() bool {
			u := strings.TrimSpace(url.Get())
			return u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://")
		}
		ready := func() bool {
			return strings.TrimSpace(name.Get()) != "" && strings.TrimSpace(url.Get()) != "" && !badURL()
		}
		add := func() {
			if mg.Untrack(ready) {
				open.Set(false)
				a.addProvider(name.Peek(), url.Peek(), api.Peek(), key.Peek())
			}
		}
		label := func(text string, required bool) {
			mg.Row().Style(s.Gap(2)).Children(func() {
				mg.Text(text).Style(s.FontSize(fsSmall), s.FontWeight(fwMedium))
				if required {
					mg.Text("*").Style(s.FontSize(fsSmall), s.TextColor(pal.red))
				}
			})
		}
		mg.Row().Style(s.Align(s.Center)).Children(func() {
			mg.Text(locales.ProvidersAdd()).Style(titleText, s.Grow(1)).Role(mg.RoleHeading)
			iconButton(icX, locales.SettingsClose(), locales.SettingsClose(), false).OnClick(func() { open.Set(false) })
		})
		mg.Column().Style(s.Width(420), s.Gap(14)).Children(func() {
			mg.Column().Style(s.Gap(6)).Children(func() {
				label(locales.ProvidersName(), true)
				mg.TextInput(name).Placeholder(locales.ProvidersNamePlaceholder()).OnSubmit(add).AutoFocus().Label(locales.ProvidersName())
			})
			mg.Column().Style(s.Gap(6)).Children(func() {
				label(locales.SettingsAskURL(), true)
				ph := func() string {
					if api.Get() == ai.APIAnthropicMessages {
						return "https://gateway.example.com"
					}
					return "https://gateway.example.com/v1"
				}
				mg.TextInput(url).Placeholder(ph).OnSubmit(add).Label(locales.SettingsAskURL()).Invalid(badURL).Style(s.Font("monospace"))
				redText(func() string { return pickText(badURL(), locales.SettingsAskURLErr(), "") })
			})
			mg.Column().Style(s.Gap(6)).Children(func() {
				label(locales.ProvidersAPIType(), false)
				choiceSelect(locales.ProvidersAPIType(), models.APIs, apiName, api.Get, api.Set)
			})
			mg.Column().Style(s.Gap(6)).Children(func() {
				label(locales.ProvidersKeyOptionalLabel(), false)
				keyField(key, show, false).OnSubmit(add)
			})
		})
		mg.Row().Style(s.Justify(s.End), s.MarginTop(sp1)).Children(func() {
			button(locales.ProvidersAdd(), btnOpt{kind: btnPrimary}).Disabled(func() bool { return !ready() }).OnClick(add)
		})
	})
}
