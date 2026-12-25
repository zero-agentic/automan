package ui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// checkingPilot is fakePilot that checks models and counts usage, as
// operator.Runner does.
type checkingPilot struct {
	*fakePilot
	mu      sync.Mutex
	checked []operator.Config
	rows    []runtime.UsageRow
}

func (f *checkingPilot) Check(_ context.Context, cfg operator.Config) ai.CheckResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checked = append(f.checked, cfg)
	if cfg.Model == "bad-model" {
		return ai.CheckResult{Problem: ai.CheckNotFound, Status: 404, Detail: "no such model"}
	}
	return ai.CheckResult{OK: true, Millis: 1200}
}

func (f *checkingPilot) Usage(since string) []runtime.UsageRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []runtime.UsageRow
	for _, r := range f.rows {
		if r.Day >= since {
			out = append(out, r)
		}
	}
	return out
}

func (f *checkingPilot) checks() []operator.Config {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]operator.Config(nil), f.checked...)
}

// listingPilot is a checkingPilot whose providers offer models.
type listingPilot struct {
	*checkingPilot
	models []string
}

func (f *listingPilot) ListModels(_ context.Context, cfg operator.Config) ([]string, error) {
	return f.models, nil
}

// newProvidersApp is Ask Automan's app on Settings › Providers, with a
// pilot that checks and lists models.
func newProvidersApp(t *testing.T) (*testApp, *listingPilot, *mg.Tester) {
	t.Helper()
	ta := newTestApp(t, fakeapi.OnePhone)
	lp := &listingPilot{checkingPilot: &checkingPilot{fakePilot: newFakePilot(t)}, models: []string{"gw-large", "gw-small"}}
	ta.opt.Pilot = lp
	ta.sync()
	ta.openSettings(secProviders)
	return ta, lp, newTester(t, ta.view, 1280, 900)
}

// askSettingsTester draws Ask Automan's settings alone, in a window tall
// enough to show them whole.
func askSettingsTester(t *testing.T, ta *testApp) *mg.Tester {
	t.Helper()
	return newTester(t, func() {
		useTheme()
		ta.mainCtx = mg.Current()
		mg.ScrollView().Children(ta.askSettings)
	}, 900, 1500)
}

// useModel turns a provider and its model on, the model added when it is
// not listed, and picks it for Ask Automan.
func useModel(ta *testApp, provider, model string) {
	ta.prov.edit(provider, func(pr *models.Provider) {
		pr.On = true
		j := slices.IndexFunc(pr.Models, func(m models.Model) bool { return m.ID == model })
		if j < 0 {
			pr.Models = append(pr.Models, models.Model{ID: model})
			j = len(pr.Models) - 1
		}
		pr.Models[j].On = true
	})
	ta.settings.Update(func(s *Settings) { s.PilotModel = models.Ref{Provider: provider, Model: model}.String() })
}

// saveTestKey saves a key for a provider.
func saveTestKey(t *testing.T, ta *testApp, provider string) {
	t.Helper()
	if err := ta.opt.Auth.Save(provider, "sk-test-"+provider); err != nil {
		t.Fatal(err)
	}
}

// keySaved saves a key for a provider while the app shows, and waits
// until the app has looked it up.
func keySaved(t *testing.T, ta *testApp, tt *mg.Tester, provider string) {
	t.Helper()
	saveTestKey(t, ta, provider)
	ta.waitFor(t, "the key", func() bool {
		tt.Frame()
		if has, known := ta.prov.keys.Peek()[provider]; known && !has {
			ta.forgetKey(provider) // read before the key was saved
		}
		ta.lookUpKey(provider)
		return ta.prov.keys.Peek()[provider]
	})
}

// frameUntil draws frames, running what goroutines post, until the view
// shows s.
func frameUntil(t *testing.T, ta *testApp, tt *mg.Tester, s string) {
	t.Helper()
	ta.waitFor(t, s, func() bool { tt.Frame(); return tt.HasText(s) })
}

// provider is a provider as the app keeps it now.
func provider(ta *testApp, id string) models.Provider {
	p, _ := ta.prov.list.Peek().Find(id)
	return p
}

// labelOf is a model's label, as its row and switch are named.
func labelOf(ta *testApp, id, model string) string {
	m, _ := provider(ta, id).Model(model)
	return m.Label()
}

// clickRole clicks the element of a role and a name.
func clickRole(t *testing.T, tt *mg.Tester, role mg.AccessRole, name string) {
	t.Helper()
	el, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %v %q in %q", role, name, tt.Texts())
	}
	tt.ClickAt(el.Bounds.Center())
}

// clickIn clicks the button named button inside the element named in, as
// a model's Settings in its row.
func clickIn(t *testing.T, tt *mg.Tester, in, button string) {
	t.Helper()
	box, ok := tt.AccessNamed(in)
	if !ok {
		t.Fatalf("no %q in %q", in, tt.Texts())
	}
	for _, el := range tt.AccessAll() {
		if el.Role == mg.RoleButton && el.Name == button && box.Bounds.Contains(el.Bounds.Center()) {
			tt.ClickAt(el.Bounds.Center())
			return
		}
	}
	t.Fatalf("no %q in %q", button, in)
}

// chooseOption opens the select labelled label and picks an option.
func chooseOption(t *testing.T, tt *mg.Tester, label, option string) {
	t.Helper()
	clickRole(t, tt, mg.RolePopUpButton, label)
	press(t, tt, option)
}

// typeAndLeave types text in the field labelled label, then leaves it.
func typeAndLeave(t *testing.T, tt *mg.Tester, label, text string) {
	t.Helper()
	typeIn(t, tt, label, text)
	tt.Key(0, mg.KeyTab)
}

// TestProvidersAddAndPick adds a provider at an address of the person's:
// Add Provider fetches its models, turns them on and checks it, the file
// keeps it, and Ask Automan can pick its model.
func TestProvidersAddAndPick(t *testing.T) {
	ta, lp, tt := newProvidersApp(t)
	press(t, tt, "+ "+locales.ProvidersAdd())
	settle(tt)
	tt.Type("Gateway")
	tt.Key(0, mg.KeyTab)
	tt.Type("https://gw.example/v1/")
	tt.Key(0, mg.KeyEnter)
	ta.waitFor(t, "the check", func() bool { tt.Frame(); return len(lp.checks()) > 0 })
	i := slices.IndexFunc(ta.prov.list.Peek(), func(p models.Provider) bool { return p.Name == "Gateway" })
	if i < 0 {
		t.Fatalf("no provider: %+v", ta.prov.list.Peek())
	}
	gw := ta.prov.list.Peek()[i]
	if !gw.Custom() || !gw.On || gw.BaseURL != "https://gw.example/v1" || gw.APIOf() != ai.APIOpenAICompletions ||
		len(gw.Models) != 2 || !gw.Models[0].On || !gw.Models[1].On || ta.prov.shown.Peek() != gw.ID {
		t.Fatalf("added %+v", gw)
	}
	if c := lp.checks()[0]; c.Provider != gw.ID || c.Model != "gw-large" || c.BaseURL != "https://gw.example/v1" {
		t.Fatalf("checked %+v", c)
	}
	ta.waitFor(t, "the file", func() bool {
		_, ok := ta.providers.List().Find(gw.ID)
		return ok
	})
	frameUntil(t, ta, tt, locales.ProvidersCheckOK("gw-large", "1.2"))

	// Ask Automan picks it from the models that are on.
	at := askSettingsTester(t, ta)
	press(t, at, locales.ProvidersPickModel())
	settle(at)
	if !at.HasText("gw-small") || at.HasText("Claude Opus 5.6") {
		t.Fatalf("the picker offers %q", at.Texts())
	}
	press(t, at, "gw-small")
	if cfg := ta.pilotConfig(); ta.settings.Peek().PilotModel != gw.ID+"/gw-small" || cfg.Provider != gw.ID || cfg.Model != "gw-small" {
		t.Fatalf("picked %q: %+v", ta.settings.Peek().PilotModel, cfg)
	}
}

// TestProvidersTurnOffInUse: turning on a provider without its key asks for
// the key; saving one turns it on and checks it; turning off the model Ask
// Automan uses asks first, and then Settings › Agents says to pick another.
func TestProvidersTurnOffInUse(t *testing.T) {
	ta, lp, tt := newProvidersApp(t)
	ta.prov.shown.Set("deepseek")
	flash := labelOf(ta, "deepseek", "deepseek-flash")
	frameUntil(t, ta, tt, flash)
	clickRole(t, tt, mg.RoleSwitch, ProviderName(provider(ta, "deepseek")))
	settle(tt)
	if provider(ta, "deepseek").On || !tt.HasText(locales.ProvidersKeyFirst()) {
		t.Fatalf("on without a key: %+v, %q", provider(ta, "deepseek"), tt.Texts())
	}
	typeIn(t, tt, locales.SettingsAskKey(), " sk-deep ")
	press(t, tt, locales.SettingsSave())
	ta.waitFor(t, "the check", func() bool { tt.Frame(); return len(lp.checks()) == 1 })
	if p := provider(ta, "deepseek"); !p.On || !p.Models[0].On {
		t.Fatalf("saving the key did not turn it on: %+v", p)
	}
	if !ta.opt.Auth.Has("deepseek") {
		t.Fatal("the key is not saved")
	}
	ta.changeSettings(func(s *Settings) { s.PilotModel = "deepseek/deepseek-flash" })
	ta.waitFor(t, "the model", func() bool { tt.Frame(); return mg.Untrack(ta.pickOK) })

	clickRole(t, tt, mg.RoleSwitch, flash)
	settle(tt)
	if !tt.HasText(locales.ProvidersModelOffInUse()) || !mg.Untrack(ta.pickOK) {
		t.Fatalf("no question: %q", tt.Texts())
	}
	press(t, tt, locales.ProvidersTurnOff())
	if mg.Untrack(ta.pickOK) || !ta.pilotConfig().NoModel() {
		t.Fatalf("the model is still in use: %+v", ta.pilotConfig())
	}
	at := askSettingsTester(t, ta)
	if !at.HasText(locales.ProvidersPickOff()) {
		t.Fatalf("Ask Automan's settings say %q", at.Texts())
	}
}

// TestModelPrice: the price the person gives a model is what Ask Automan
// counts its cost at, and Restore Defaults forgets it.
func TestModelPrice(t *testing.T) {
	ta, _, tt := newProvidersApp(t)
	saveTestKey(t, ta, "openrouter")
	useModel(ta, "openrouter", "anthropic/claude-sonnet-5.5")
	if ta.pilotConfig().Priced() {
		t.Fatal("OpenRouter's prices are known")
	}
	ta.prov.shown.Set("openrouter")
	label := labelOf(ta, "openrouter", "anthropic/claude-sonnet-5.5")
	frameUntil(t, ta, tt, label)
	clickIn(t, tt, label, locales.ProvidersModelSettings())
	settle(tt)
	typeAndLeave(t, tt, locales.ProvidersPriceIn(), "x")
	typeAndLeave(t, tt, locales.ProvidersPriceOut(), "15")
	if !tt.HasText(locales.ProvidersPriceBad()) || ta.pilotConfig().Priced() {
		t.Fatal("a price that is not a number was kept")
	}
	typeAndLeave(t, tt, locales.ProvidersPriceIn(), "3")
	cfg := ta.pilotConfig()
	if c, ok := ai.CalculateCost(cfg.LLM(), time.Now(), ai.Usage{Input: 1_000_000, Output: 1_000_000}); !ok || c != 18 {
		t.Fatalf("cost %v %v", c, ok)
	}
	frameUntil(t, ta, tt, locales.ProvidersPriceLine("US$3", "US$15"))
	press(t, tt, locales.ProvidersPriceReset())
	if ta.pilotConfig().Priced() {
		t.Fatal("Restore Defaults kept the price")
	}
}

// What the person says a model typed in can do describes it everywhere,
// from the levels they keep; what they leave unsaid stays Automan's, and
// Restore Defaults gives it Automan's knowledge.
func TestModelCapabilities(t *testing.T) {
	ta, _, tt := newProvidersApp(t)
	saveTestKey(t, ta, "openrouter")
	ta.prov.shown.Set("openrouter")
	ta.addModel("openrouter", "acme/plain")
	useModel(ta, "openrouter", "acme/plain")
	frameUntil(t, ta, tt, "acme/plain")
	describe := func() ai.Model { return ta.prov.list.Peek().Describe(ta.pilotConfig().LLM()) }
	if m := describe(); m.Reasoning || m.ContextWindow != 0 {
		t.Fatalf("an unknown model is described as %+v", m)
	}
	clickIn(t, tt, "acme/plain", locales.ProvidersModelSettings())
	settle(tt)
	if !tt.Checked(locales.ProvidersModelPictures()) {
		t.Error("pictures go to a model of unknown inputs, yet the box is clear")
	}
	press(t, tt, locales.ProvidersCapReasoning())
	if m := describe(); !m.Reasoning || !ai.ReadsImages(m, nil) || len(m.Input) != 0 {
		t.Fatalf("saying it reasons said something of its pictures: %+v", m)
	}
	press(t, tt, locales.ProvidersModelPictures())
	if m := describe(); ai.ReadsImages(m, nil) {
		t.Fatalf("still reads pictures: %+v", m)
	}
	press(t, tt, locales.ProvidersModelPictures())
	settle(tt)
	clickRole(t, tt, mg.RoleCheckBox, levelName(ai.ThinkingOff))
	typeAndLeave(t, tt, locales.ProvidersCapWindow(), "64000")
	m := describe()
	if !m.Reasoning || !ai.ReadsImages(m, nil) || !readsPictures(m) || m.ContextWindow != 64000 || m.MaxTokens != 0 {
		t.Fatalf("described as %+v", m)
	}
	if got, want := operator.ThinkingChoices(m), []ai.ThinkingLevel{ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh}; !slices.Equal(got, want) {
		t.Errorf("levels %v, want %v", got, want)
	}
	for _, l := range []ai.ThinkingLevel{ai.ThinkingOff, ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh} {
		clickRole(t, tt, mg.RoleCheckBox, levelName(l))
	}
	if m := describe(); !slices.Equal(operator.ThinkingChoices(m), []ai.ThinkingLevel{ai.ThinkingOff}) ||
		ai.ClampThinkingLevel(m, ai.ThinkingMedium) != ai.ThinkingOff {
		t.Errorf("only off: levels %v", ai.SupportedThinkingLevels(m))
	}
	typeAndLeave(t, tt, locales.ProvidersCapMaxTokens(), "many")
	if !tt.HasText(locales.ProvidersPriceBad()) {
		t.Error("a count that is not a number was kept")
	}
	typeAndLeave(t, tt, locales.ProvidersCapMaxTokens(), "")
	press(t, tt, locales.ProvidersPriceReset())
	if m := describe(); m.Reasoning || len(m.Input) != 0 || m.ContextWindow != 0 {
		t.Fatalf("Restore Defaults kept %+v", m)
	}
}

// A price the person gives a model Automan knows keeps Automan's cache
// rates for the fields left empty, so the cache is not free; one typed
// replaces them.
func TestModelCachePrice(t *testing.T) {
	ta, _, _ := newProvidersApp(t)
	useModel(ta, providers.Anthropic, "claude-sonnet-5-5")
	cost := func(u ai.Usage) float64 {
		t.Helper()
		c, ok := ai.CalculateCost(ta.pilotConfig().LLM(), time.Now(), u)
		if !ok {
			t.Fatal("unpriced")
		}
		return c
	}
	ta.setModelPrice(providers.Anthropic, "claude-sonnet-5-5", [4]string{"1", "5"})
	if in, read, write := cost(ai.Usage{Input: 1_000_000}), cost(ai.Usage{CacheRead: 1_000_000}), cost(ai.Usage{CacheWrite: 1_000_000}); in != 1 || read != 0.10 || write != 2.50 {
		t.Errorf("input %v, cache read %v, cache write %v", in, read, write)
	}
	ta.setModelPrice(providers.Anthropic, "claude-sonnet-5-5", [4]string{"1", "5", "0.05"})
	if read := cost(ai.Usage{CacheRead: 1_000_000}); read != 0.05 {
		t.Errorf("cache read %v", read)
	}
}

// TestProviderURL: the address field of a provider Automan knows is empty
// with the service's own address as its placeholder; an address typed in
// is kept, and emptying the field goes back to the service's own address,
// which the field does not fill in.
func TestProviderURL(t *testing.T) {
	ta, _, tt := newProvidersApp(t)
	ta.prov.shown.Set("openai")
	settle(tt)
	field := func() mg.AccessInfo {
		f, ok := tt.AccessByRole(mg.RoleTextField, locales.SettingsAskURL())
		if !ok {
			t.Fatalf("no address field in %q", tt.Texts())
		}
		return f
	}
	if f := field(); f.Value != "" || f.Placeholder != "https://api.openai.com/v1" {
		t.Fatalf("the field holds %q, says %q", f.Value, f.Placeholder)
	}
	typeAndLeave(t, tt, locales.SettingsAskURL(), "https://proxy.example/v1/")
	if p := provider(ta, "openai"); p.BaseURL != "https://proxy.example/v1" || field().Value != "https://proxy.example/v1" {
		t.Fatalf("saved %q, the field %q", p.BaseURL, field().Value)
	}
	typeAndLeave(t, tt, locales.SettingsAskURL(), "")
	if p := provider(ta, "openai"); p.BaseURL != "" || field().Value != "" || p.URL() != "https://api.openai.com/v1" {
		t.Fatalf("emptied: %q, the field %q", p.BaseURL, field().Value)
	}
	typeAndLeave(t, tt, locales.SettingsAskURL(), "proxy.example")
	if !tt.HasText(locales.SettingsAskURLErr()) || provider(ta, "openai").BaseURL != "" {
		t.Fatalf("an address without its scheme: %q", tt.Texts())
	}
}

// Selecting a provider moves no row of the list.
func TestProviderSelectMovesNothing(t *testing.T) {
	ta, _, tt := newProvidersApp(t)
	ta.prov.shown.Set("anthropic")
	settle(tt)
	before, _ := tt.Find("OpenAI")
	press(t, tt, "OpenAI")
	settle(tt)
	if after, _ := tt.Find("OpenAI"); after != before || ta.prov.shown.Peek() != "openai" {
		t.Errorf("OpenAI's row moved from %v to %v", before, after)
	}
}

// TestProviderRegions: a service with a China and an international entry
// is one row; the page switches between its regions, and only one of them
// is on, asking first when Ask Automan uses the other.
func TestProviderRegions(t *testing.T) {
	ta, lp, tt := newProvidersApp(t)
	cn, intl := ProviderName(provider(ta, "kimi-cn")), ProviderName(provider(ta, "kimi-intl"))
	if _, ok := tt.AccessByRole(mg.RoleButton, "Kimi"); !ok {
		t.Fatalf("no Kimi row in %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(mg.RoleButton, cn); ok {
		t.Fatalf("a row per region: %q", tt.Texts())
	}
	press(t, tt, "Kimi")
	settle(tt)
	if ta.prov.shown.Peek() != "kimi-cn" {
		t.Fatalf("shows %q", ta.prov.shown.Peek())
	}
	press(t, tt, locales.SettingsAskRegionGlobal())
	settle(tt)
	if ta.prov.shown.Peek() != "kimi-intl" {
		t.Fatalf("the region switch shows %q", ta.prov.shown.Peek())
	}

	// Saving the key of one region while the other is on leaves it off.
	keySaved(t, ta, tt, "kimi-cn")
	keySaved(t, ta, tt, "kimi-intl")
	useModel(ta, "kimi-cn", "kimi-k3")
	n := len(lp.checks())
	ta.saveProviderKey("kimi-intl", "sk-new", func(error) {})
	ta.waitFor(t, "the check", func() bool { tt.Frame(); return len(lp.checks()) > n })
	if provider(ta, "kimi-intl").On {
		t.Fatal("saving the key turned on a second region")
	}

	// Turning on the other region asks while Ask Automan uses this one.
	clickRole(t, tt, mg.RoleSwitch, intl)
	settle(tt)
	if !tt.HasText(locales.ProvidersRegionInUse(cn, intl)) || provider(ta, "kimi-intl").On {
		t.Fatalf("no question: %q", tt.Texts())
	}
	press(t, tt, locales.ProvidersTurnOn())
	settle(tt)
	if !provider(ta, "kimi-intl").On || provider(ta, "kimi-cn").On {
		t.Fatalf("on: cn %v, intl %v", provider(ta, "kimi-cn").On, provider(ta, "kimi-intl").On)
	}
	if _, ok := tt.AccessByRole(mg.RoleButton, "Kimi"); !ok || !tt.HasText(locales.SettingsAskRegionGlobal()) {
		t.Fatalf("the row: %q", tt.Texts())
	}

	// Back to China, with nothing in use: no question.
	press(t, tt, locales.SettingsAskRegionChina())
	settle(tt)
	clickRole(t, tt, mg.RoleSwitch, cn)
	settle(tt)
	if !provider(ta, "kimi-cn").On || provider(ta, "kimi-intl").On {
		t.Fatalf("on: cn %v, intl %v", provider(ta, "kimi-cn").On, provider(ta, "kimi-intl").On)
	}
}

// TestModelsOnFirst: the models on come first; a switch leaves its row in
// place until the models change.
func TestModelsOnFirst(t *testing.T) {
	ta, _, tt := newProvidersApp(t)
	ms := provider(ta, "openai").Models
	if len(ms) < 2 {
		t.Fatalf("openai has %d models", len(ms))
	}
	first, last := ms[0].ID, ms[len(ms)-1].ID
	for _, m := range ms {
		ta.setModelOn("openai", m.ID, m.ID == last)
	}
	ta.prov.shown.Set("openai")
	frameUntil(t, ta, tt, labelOf(ta, "openai", last))
	y := func(model string) float32 {
		t.Helper()
		el, ok := tt.AccessByRole(mg.RoleSwitch, labelOf(ta, "openai", model))
		if !ok {
			t.Fatalf("no switch for %s in %q", model, tt.Texts())
		}
		return el.Bounds.Center().Y
	}
	if y(last) > y(first) {
		t.Fatalf("%s is on but below %s", last, first)
	}
	ta.setModelOn("openai", last, false)
	settle(tt)
	if y(last) > y(first) {
		t.Fatalf("turning %s off moved its row", last)
	}
	ta.addModel("openai", "gpt-hand")
	settle(tt)
	if y("gpt-hand") > y(first) || y(first) > y(last) {
		t.Fatalf("not sorted again after adding: hand %v, %s %v, %s %v", y("gpt-hand"), first, y(first), last, y(last))
	}
}

// The select Agent shows once the person has a definition of their own that
// the harness accepts, not before; it sets what the tasks run.
func TestAskAgentSelect(t *testing.T) {
	ta, lp, _ := newProvidersApp(t)
	fp := lp.fakePilot
	tt := askSettingsTester(t, ta)
	reread := func() {
		tt.Advance(listRefresh)
		tt.Frame()
	}
	has := func() bool { _, ok := tt.AccessByRole(mg.RolePopUpButton, locales.SettingsAskAgent()); return ok }
	if has() {
		t.Fatal("the select shows with the built-in only")
	}

	// A file that was refused is not a definition.
	bad := []byte("---\nname: risky\ndescription: x\ntools: [phone_connect]\n---\nx\n")
	if err := os.MkdirAll(fp.defsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fp.defsDir, "risky.md"), bad, 0o644); err != nil {
		t.Fatal(err)
	}
	reread()
	if has() {
		t.Fatal("the select shows with a refused file")
	}

	err := fp.defs.Write("", operator.Definition{Name: "careful", Description: "Careful",
		Extensions: []string{"phone", "guides", "notes", "memory", "skills", "finish"},
		Tools:      []string{"phone_*", "finish"}, Body: "Do the task.\n"})
	if err != nil {
		t.Fatal(err)
	}
	reread()
	if !has() {
		t.Fatalf("no select in %q", tt.Texts())
	}
	if ta.settings.Peek().PilotAgent != "" || ta.pilotConfig().Agent != "" {
		t.Fatalf("the built-in is not the default: %q", ta.settings.Peek().PilotAgent)
	}
	list, _ := fp.defs.List()
	if names, _, _ := agentNames(list); !slices.Equal(names, []string{"operator", "careful"}) {
		t.Fatalf("the select offers %q, operators only", names)
	}
	chooseOption(t, tt, locales.SettingsAskAgent(), "careful")
	if ta.settings.Peek().PilotAgent != "careful" || ta.pilotConfig().Agent != "careful" {
		t.Fatalf("PilotAgent %q", ta.settings.Peek().PilotAgent)
	}
	chooseOption(t, tt, locales.SettingsAskAgent(), "operator")
	if ta.settings.Peek().PilotAgent != "" {
		t.Fatalf("back to the built-in: %q", ta.settings.Peek().PilotAgent)
	}
}

// Usage says what the models used today, in the last days, and by model.
func TestAskSettingsUsage(t *testing.T) {
	ta, lp, _ := newProvidersApp(t)
	today := time.Now().Format(time.DateOnly)
	lp.rows = []runtime.UsageRow{
		{Day: today, Provider: "deepseek", Model: "deepseek-flash", Requests: 3, Input: 40_000, Output: 1_000, Cost: 0.0123},
	}
	tt := askSettingsTester(t, ta)
	ta.waitFor(t, "the usage", func() bool { tt.Frame(); return tt.HasText("Usage") && len(ta.prov.usage.Peek()) == 1 })
	tt.Frame()
	for _, want := range []string{"Last 7 days", "3 requests · 41,000 tokens · US$0.012", ProviderName(provider(ta, "deepseek")) + " · "} {
		if !tt.HasText(want) {
			t.Errorf("no %q: %q", want, tt.Texts())
		}
	}
}

// TestProvidersScreenshots draws Settings › Providers, Add Provider, the
// picker of Ask Automan's model, and a model's prices and capabilities, in
// each language and theme.
func TestProvidersScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			theme := map[bool]string{false: "light", true: "dark"}[dark]
			name := func(part string) string { return "providers-" + part + "-" + theme + "-" + langShort(lang) + ".png" }
			ta, _, _ := newProvidersApp(t)
			useModel(ta, "deepseek", "deepseek-flash")
			ta.prov.shown.Set("deepseek")
			tt := shotTester(t, ta, lang, dark, 1280, 900)
			keySaved(t, ta, tt, "deepseek")
			ta.runProviderCheck("deepseek", "")
			ta.waitFor(t, "the check", func() bool { tt.Frame(); return ta.prov.checkRun.Peek()["deepseek"] == "" })
			settle(tt)
			shot(tt, name("page"))
			ta.prov.shown.Set("qwen-intl")
			settle(tt)
			shot(tt, name("region"))
			ta.prov.shown.Set("deepseek")
			settle(tt)
			press(t, tt, "+ "+locales.ProvidersAdd())
			settle(tt)
			shot(tt, name("add"))
			tt.Key(0, mg.KeyEscape)
			settle(tt)

			flash := labelOf(ta, "deepseek", "deepseek-flash")
			clickIn(t, tt, flash, locales.ProvidersModelSettings())
			settle(tt)
			shot(tt, name("prices"))

			ta.prov.shown.Set("openrouter")
			keySaved(t, ta, tt, "openrouter")
			ta.addModel("openrouter", "acme/reasoner")
			settle(tt)
			clickIn(t, tt, "acme/reasoner", locales.ProvidersModelSettings())
			settle(tt)
			press(t, tt, locales.ProvidersCapReasoning())
			clickRole(t, tt, mg.RoleCheckBox, levelName(ai.ThinkingOff))
			typeAndLeave(t, tt, locales.ProvidersCapWindow(), "128000")
			settle(tt)
			shot(tt, name("caps"))

			at := askSettingsTester(t, ta)
			at.SetScale(2)
			at.SetDark(dark)
			inLanguage(t, lang, at)
			press(t, at, locales.ProvidersPickModel())
			settle(at)
			if !strings.Contains(strings.Join(at.Texts(), "\n"), flash) {
				t.Errorf("%s: no picker: %q", lang, at.Texts())
			}
			shot(at, name("picker"))
		}
	}
}
