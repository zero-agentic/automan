package ui

import (
	"context"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/operator"
)

// listingPilot is a checkingPilot whose providers offer models.
type listingPilot struct {
	*checkingPilot
	models []string
}

func (f *listingPilot) ListModels(_ context.Context, cfg operator.Config) ([]string, error) {
	return f.models, nil
}

// newProvidersApp is Ask Automan's app on Settings › Providers, with a pilot
// that checks and lists models.
func newProvidersApp(t *testing.T) (*testApp, *listingPilot, *mg.Tester) {
	t.Helper()
	ta, fp, _ := newAskApp(t, true, false)
	lp := &listingPilot{checkingPilot: &checkingPilot{fakePilot: fp}, models: []string{"gw-large", "gw-small"}}
	ta.app.opt.Pilot = lp
	ta.page, ta.set.sec = pageSettings, secProviders
	return ta, lp, mg.NewTester(ta.view, 1280, 900)
}

// TestProvidersAddAndPick adds a provider at an address of the person's:
// Add Provider fetches its models, turns them on and checks it, the file
// keeps it, and Ask Automan can pick its model.
func TestProvidersAddAndPick(t *testing.T) {
	ta, lp, tt := newProvidersApp(t)
	frameUntil(t, ta, tt, locales.SettingsSectionProviders())
	if err := tt.Click("+ " + locales.ProvidersAdd()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("Gateway")
	tt.Key(0, mg.KeyTab)
	tt.Type("https://gw.example/v1/")
	tt.Frame()
	tt.Key(0, mg.KeyEnter)
	ta.waitFor(t, "the check", func() bool { ta.sync(); tt.Frame(); return len(lp.checks()) > 0 })
	i := slices.IndexFunc(ta.prov.list, func(p models.Provider) bool { return p.Name == "Gateway" })
	if i < 0 {
		t.Fatalf("no provider: %+v", ta.prov.list)
	}
	gw := ta.prov.list[i]
	if !gw.Custom() || !gw.On || gw.BaseURL != "https://gw.example/v1" || gw.APIOf() != ai.APIOpenAICompletions ||
		len(gw.Models) != 2 || !gw.Models[0].On || !gw.Models[1].On || ta.prov.sel != gw.ID {
		t.Fatalf("added %+v", gw)
	}
	if c := lp.checks()[0]; c.Provider != gw.ID || c.Model != "gw-large" || c.BaseURL != "https://gw.example/v1" {
		t.Fatalf("checked %+v", c)
	}
	ta.waitFor(t, "the file", func() bool {
		_, ok := ta.prov.store.List().Find(gw.ID)
		return ok
	})
	frameUntil(t, ta, tt, locales.ProvidersCheckOK("gw-large", "1.2"))

	// Ask Automan picks it from the models that are on.
	ta.openAskSettings()
	frameUntil(t, ta, tt, locales.ProvidersPickModel())
	if err := tt.Click(locales.ProvidersPickModel()); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "gw-small")
	if hasText(tt, "Claude Opus 5.5") {
		t.Errorf("a model of a provider that is off is offered: %q", tt.Texts())
	}
	if err := tt.Click("gw-small"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if cfg := ta.pilotConfig(); ta.settings.PilotModel != gw.ID+"/gw-small" || cfg.Provider != gw.ID || cfg.Model != "gw-small" {
		t.Fatalf("picked %q: %+v", ta.settings.PilotModel, cfg)
	}
}

// TestProvidersTurnOffInUse: turning on a provider without its key asks for
// the key; saving one turns it on and checks it; turning off the model Ask
// Automan uses asks first, and then Settings › Agents says to pick another.
func TestProvidersTurnOffInUse(t *testing.T) {
	ta, lp, tt := newProvidersApp(t)
	ta.selectProvider("deepseek")
	frameUntil(t, ta, tt, "deepseek-flash")
	ta.setProviderOn("deepseek", true, false)
	if p, _ := ta.prov.list.Find("deepseek"); p.On || !ta.prov.keyEdit {
		t.Fatalf("on without a key: %+v, editing %v", p, ta.prov.keyEdit)
	}
	ta.saveProviderKey("deepseek", " sk-deep ")
	ta.waitFor(t, "the check", func() bool { ta.sync(); return len(lp.checks()) == 1 })
	if p, _ := ta.prov.list.Find("deepseek"); !p.On || !p.Models[0].On {
		t.Fatalf("saving the key did not turn it on: %+v", p)
	}
	ta.settings.PilotModel = "deepseek/deepseek-flash"
	ta.waitFor(t, "the model", func() bool { ta.sync(); tt.Frame(); return ta.pickOK() })

	ta.setModelOn("deepseek", "deepseek-flash", false, false)
	tt.Frame()
	if !hasText(tt, locales.ProvidersModelOffInUse()) || !ta.pickOK() {
		t.Fatalf("no question: %q", tt.Texts())
	}
	if err := tt.Click(locales.ProvidersTurnOff()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.pickOK() || !ta.pilotConfig().NoModel() {
		t.Fatalf("the model is still in use: %+v", ta.pilotConfig())
	}
	ta.openAskSettings()
	frameUntil(t, ta, tt, locales.ProvidersPickOff())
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
	ta.selectProvider("openrouter")
	frameUntil(t, ta, tt, "anthropic/claude-sonnet-5.5")
	if err := tt.Click(locales.ProvidersModelSettings()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ta.prov.prices = [4]string{"x", "15"}
	ta.setModelPrice("openrouter", "anthropic/claude-sonnet-5.5")
	if ta.prov.priceErr == "" || ta.pilotConfig().Priced() {
		t.Fatal("a price that is not a number was kept")
	}
	ta.prov.prices[0] = "3"
	ta.setModelPrice("openrouter", "anthropic/claude-sonnet-5.5")
	cfg := ta.pilotConfig()
	if c, ok := ai.CalculateCost(cfg.LLM(), timeNow(), ai.Usage{Input: 1_000_000, Output: 1_000_000}); !ok || c != 18 {
		t.Fatalf("cost %v %v", c, ok)
	}
	frameUntil(t, ta, tt, locales.ProvidersPriceLine("US$3", "US$15"))
	if err := tt.Click(locales.ProvidersPriceReset()); err != nil {
		t.Fatal(err)
	}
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
	ta.selectProvider("openrouter")
	ta.addModel("openrouter", "acme/plain")
	useModel(ta, "openrouter", "acme/plain")
	frameUntil(t, ta, tt, "acme/plain")
	describe := func() ai.Model { return ta.prov.list.Describe(ta.pilotConfig().LLM()) }
	if m := describe(); m.Reasoning || m.ContextWindow != 0 {
		t.Fatalf("an unknown model is described as %+v", m)
	}
	if err := tt.Click(locales.ProvidersModelSettings()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !ta.prov.caps.images {
		t.Error("pictures go to a model of unknown inputs, yet the box is clear")
	}
	if err := tt.Click(locales.ProvidersCapReasoning()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m := describe(); !m.Reasoning || !ai.ReadsImages(m, nil) || len(m.Input) != 0 {
		t.Fatalf("saying it reasons said something of its pictures: %+v", m)
	}
	if err := tt.Click(locales.ProvidersModelPictures()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if m := describe(); ai.ReadsImages(m, nil) {
		t.Fatalf("still reads pictures: %+v", m)
	}
	if err := tt.Click(locales.ProvidersModelPictures()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ta.prov.caps.levels[ai.ThinkingOff] = false
	ta.prov.caps.window = "64000"
	ta.setModelCaps("openrouter", "acme/plain")
	m := describe()
	if !m.Reasoning || !ai.ReadsImages(m, nil) || !readsPictures(m) || m.ContextWindow != 64000 || m.MaxTokens != 0 {
		t.Fatalf("described as %+v", m)
	}
	if got, want := reasonChoices(m), []ai.ThinkingLevel{ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh}; !slices.Equal(got, want) {
		t.Errorf("levels %v, want %v", got, want)
	}
	for _, l := range reasonLevels {
		ta.prov.caps.levels[l] = l == ai.ThinkingOff
	}
	ta.setModelCaps("openrouter", "acme/plain")
	if m := describe(); !slices.Equal(reasonChoices(m), []ai.ThinkingLevel{ai.ThinkingOff}) || reasonLevel(m, ai.ThinkingMedium) != ai.ThinkingOff {
		t.Errorf("only off: levels %v, medium goes at %s", ai.SupportedThinkingLevels(m), reasonLevel(m, ai.ThinkingMedium))
	}
	ta.prov.caps.out = "many"
	ta.setModelCaps("openrouter", "acme/plain")
	if ta.prov.caps.err == "" {
		t.Error("a count that is not a number was kept")
	}
	ta.prov.caps.out = ""
	tt.Frame()
	if err := tt.Click(locales.ProvidersPriceReset()); err != nil {
		t.Fatal(err)
	}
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
		c, ok := ai.CalculateCost(ta.pilotConfig().LLM(), timeNow(), u)
		if !ok {
			t.Fatal("unpriced")
		}
		return c
	}
	ta.prov.prices = [4]string{"1", "5"}
	ta.setModelPrice(providers.Anthropic, "claude-sonnet-5-5")
	if in, read, write := cost(ai.Usage{Input: 1_000_000}), cost(ai.Usage{CacheRead: 1_000_000}), cost(ai.Usage{CacheWrite: 1_000_000}); in != 1 || read != 0.10 || write != 2.50 {
		t.Errorf("input %v, cache read %v, cache write %v", in, read, write)
	}
	ta.prov.prices[2] = "0.05"
	ta.setModelPrice(providers.Anthropic, "claude-sonnet-5-5")
	if read := cost(ai.Usage{CacheRead: 1_000_000}); read != 0.05 {
		t.Errorf("cache read %v", read)
	}
}

// TestProvidersScreenshots draws Settings › Providers and Add Provider in
// each language and theme.
func TestProvidersScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			ta, _, tt := newProvidersApp(t)
			saveTestKey(t, ta, "deepseek")
			tt.SetScale(2)
			tt.SetDark(dark)
			inLanguage(t, lang, tt)
			useModel(ta, "deepseek", "deepseek-flash")
			ta.waitFor(t, "the lookups", func() bool { ta.sync(); return !slices.Contains(slices.Collect(maps.Values(ta.ask.checking)), true) })
			ta.forgetKey("deepseek")
			ta.waitFor(t, "the key", func() bool { ta.sync(); has, _ := ta.askKey("deepseek"); return has })
			ta.selectProvider("deepseek")
			ta.runProviderCheck("deepseek", "")
			ta.waitFor(t, "the check", func() bool { ta.sync(); tt.Frame(); return ta.prov.checkRun["deepseek"] == "" })
			theme := map[bool]string{false: "light", true: "dark"}[dark]
			shot := func(name string) {
				tt.Frame()
				tt.Frame()
				f, err := os.Create(filepath.Join(dir, "providers-"+name+"-"+theme+"-"+langShort(lang)+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
			tt.Move(595, 500)
			shot("page")
			tt.Move(0, 0)
			ta.openAddProvider()
			shot("add")
			ta.prov.add.open = false
			ta.openAskSettings()
			tt.Frame()
			ta.prov.pickOpen = true
			shot("picker")
			if !strings.Contains(strings.Join(tt.Texts(), "\n"), "deepseek-flash") {
				t.Errorf("%s: no picker: %q", lang, tt.Texts())
			}
		}
	}
}

// TestProviderURL: the address field of a provider Automan knows is empty
// with the service's own address as its placeholder; an address typed in
// is kept, and emptying the field goes back to the service's own address,
// which the field does not fill in.
func TestProviderURL(t *testing.T) {
	ta, _, tt := newProvidersApp(t)
	ta.selectProvider("openai")
	frameUntil(t, ta, tt, locales.SettingsAskURL())
	if ta.prov.url != "" {
		t.Fatalf("the field holds %q", ta.prov.url)
	}
	// The field is at the foot of the card, which shares its name.
	card, _ := tt.Find(locales.SettingsAskURL())
	field := func() { tt.ClickAt(card.X+card.W/2, card.Y+card.H-sp4-18) }
	field()
	tt.Type("https://proxy.example/v1/")
	tt.Key(0, mg.KeyTab)
	tt.Frame()
	if p, _ := ta.prov.list.Find("openai"); p.BaseURL != "https://proxy.example/v1" {
		t.Fatalf("saved %q", p.BaseURL)
	}
	field()
	tt.Key(mg.Cmd, mg.KeyA)
	tt.Key(0, mg.KeyBackspace)
	tt.Key(0, mg.KeyTab)
	tt.Frame()
	tt.Frame()
	if p, _ := ta.prov.list.Find("openai"); p.BaseURL != "" || ta.prov.url != "" || p.URL() != "https://api.openai.com/v1" {
		t.Fatalf("emptied: %q, the field %q", p.BaseURL, ta.prov.url)
	}
}

// Selecting a provider moves no row of the list.
func TestProviderSelectMovesNothing(t *testing.T) {
	ta, _, tt := newProvidersApp(t)
	ta.selectProvider("anthropic")
	frameUntil(t, ta, tt, "OpenAI")
	before, _ := tt.Find("OpenAI")
	ta.selectProvider("openai")
	tt.Frame()
	if after, _ := tt.Find("OpenAI"); after != before {
		t.Errorf("OpenAI's row moved from %v to %v", before, after)
	}
}
