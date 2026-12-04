package models

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
)

// TestDefaults lists the services Automan knows, without the phones'
// custom entries, each with its suggested models and the first on.
func TestDefaults(t *testing.T) {
	l := Defaults()
	if _, ok := l.Find(providers.CustomOpenAI); ok {
		t.Fatal("a custom entry is a provider")
	}
	a, ok := l.Find(providers.Anthropic)
	if !ok || a.On || len(a.Models) != 3 || !a.Models[0].On || a.Models[1].On || a.URL() != ai.AnthropicURL || a.APIOf() != ai.APIAnthropicMessages {
		t.Fatalf("Anthropic: %+v", a)
	}
	if o, _ := l.Find("ollama"); !o.KeyOptional() || len(o.Models) != 0 {
		t.Fatalf("Ollama: %+v", o)
	}
	if d, _ := l.Find("deepseek"); d.KeyOptional() {
		t.Fatal("DeepSeek needs a key")
	}
	if len(l.Enabled()) != 0 {
		t.Fatalf("enabled at first: %+v", l.Enabled())
	}
}

// TestResolve picks a model only of an enabled provider, and only one
// that is on, with the provider's address, API and the model's price.
func TestResolve(t *testing.T) {
	price := &ai.ModelCost{ModelCostRates: ai.ModelCostRates{Input: 1, Output: 2}}
	gw := Provider{ID: "custom-a1", Name: "Gateway", API: ai.APIOpenAIResponses, BaseURL: "https://gw.example/v1", On: true,
		Models: []Model{{ID: "openai/gpt-x", On: true, Price: price}, {ID: "off"}}}
	l := merge([]Provider{gw})
	got, ok := l.Resolve(ParseRef("custom-a1/openai/gpt-x"))
	want := ai.Model{Provider: "custom-a1", API: ai.APIOpenAIResponses, ID: "openai/gpt-x", BaseURL: "https://gw.example/v1", Cost: price}
	if p, _ := l.Find("custom-a1"); !ok || !reflect.DeepEqual(got, want) || p.KeyName() != "custom-a1" || !p.KeyOptional() {
		t.Fatalf("resolved %+v %v", got, ok)
	}
	an := Provider{ID: "anthropic", On: true, Models: []Model{{ID: "claude-opus-5-5", On: true}}}
	if m := an.LLM(an.Models[0]); m.Cost != nil {
		t.Fatalf("a catalog model without the person's price has a cost: %+v", m.Cost)
	}
	for _, r := range []string{"custom-a1/off", "custom-a1/none", "gpt-x", "anthropic/claude-opus-5-5"} {
		if _, ok := l.Resolve(ParseRef(r)); ok {
			t.Errorf("%s resolved", r)
		}
	}
	if e := l.Enabled(); len(e) != 1 || len(e[0].Models) != 1 || e[0].ID != gw.ID {
		t.Fatalf("enabled: %+v", e)
	}
	if r := ParseRef("openrouter/anthropic/claude-sonnet-5.5"); r.Provider != "openrouter" || r.Model != "anthropic/claude-sonnet-5.5" || r.String() != "openrouter/anthropic/claude-sonnet-5.5" {
		t.Fatalf("ref %+v", r)
	}
}

// TestStore saves the providers and reads them back merged: a known
// provider keeps its state and gets the suggested models it lacks; a
// provider without a name is dropped; an older save loses to a newer one.
func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "providers.json")
	s, err := Open(path, nil)
	l := s.List()
	if err != nil || len(l) != len(Defaults()) {
		t.Fatalf("no file: %v %d", err, len(l))
	}
	i := slices.IndexFunc(l, func(p Provider) bool { return p.ID == "deepseek" })
	l[i].On, l[i].BaseURL = true, "https://proxy.example"
	l[i].Models = []Model{{ID: "deepseek-hand", On: true, Hand: true}}
	l = append(l, Provider{ID: NewID(l), Name: "Gateway", API: "nonsense", BaseURL: "https://gw.example"}, Provider{ID: "custom-x", BaseURL: "https://x"})
	if err := s.Save(2, l); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(1, Defaults()); err != nil {
		t.Fatal(err)
	}
	if s.List()[i].BaseURL != "https://proxy.example" {
		t.Fatal("the older list was kept")
	}
	s2, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := s2.List()
	d, _ := got.Find("deepseek")
	if !d.On || d.URL() != "https://proxy.example" || len(d.Models) != 2 || d.Models[0].ID != "deepseek-hand" || d.Models[1].ID != "deepseek-flash" || d.Models[1].On {
		t.Fatalf("DeepSeek: %+v", d)
	}
	last := got[len(got)-1]
	if last.Name != "Gateway" || last.APIOf() != ai.APIOpenAICompletions || last.API != ai.APIOpenAICompletions || !last.Custom() {
		t.Fatalf("custom: %+v", last)
	}
	if _, ok := got.Find("custom-x"); ok {
		t.Fatal("a provider without a name was kept")
	}
}

// The providers the person added are in the store's Models, as saved.
func TestStoreModels(t *testing.T) {
	ms := ai.CreateModels()
	s, _ := Open("", ms)
	l := append(s.List(), Provider{ID: "custom-a", Name: "A"})
	s.Save(1, l)
	if p, ok := ms.GetProvider("custom-a"); !ok || p.Name() != "A" {
		t.Fatalf("added: %v", ok)
	}
	s.Save(2, l[:len(l)-1])
	if _, ok := ms.GetProvider("custom-a"); ok {
		t.Fatal("removed, still there")
	}
}

// TestDescribe gives a model the person typed in what they said it can do,
// over what the catalog knows of its name, and keeps it in the file. What
// they left unsaid stays what Automan knows.
func TestDescribe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "providers.json")
	s, _ := Open(path, nil)
	high, no := "high", false
	caps := &Capabilities{Reasoning: true, Levels: ai.ThinkingLevelMap{ai.ThinkingHigh: &high, ai.ThinkingMinimal: nil}, Images: &no,
		ContextWindow: 64_000, MaxTokens: 8_000}
	l := append(s.List(), Provider{ID: "custom-b2", Name: "Mine", API: ai.APIAnthropicMessages, BaseURL: "https://mine.example", On: true,
		Models: []Model{{ID: "claude-opus-5-5", Hand: true, Capabilities: caps}, {ID: "plain", Hand: true},
			{ID: "thinker", Hand: true, Capabilities: &Capabilities{Reasoning: true}}}})
	if err := s.Save(1, l); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.List().Find("custom-b2")
	m := s.Describe(p.LLM(p.Models[0]))
	want := []ai.ThinkingLevel{ai.ThinkingOff, ai.ThinkingLow, ai.ThinkingMedium, ai.ThinkingHigh}
	if m.ContextWindow != 64_000 || m.MaxTokens != 8_000 || ai.ReadsImages(m, nil) || !reflect.DeepEqual(ai.SupportedThinkingLevels(m), want) {
		t.Fatalf("typed: %+v, levels %v", m, ai.SupportedThinkingLevels(m))
	}
	if m := s.Describe(p.LLM(p.Models[1])); m.Reasoning || m.ContextWindow != 0 {
		t.Fatalf("a model the person said nothing of: %+v", m)
	}
	m = s.Describe(p.LLM(p.Models[2]))
	if !ai.ReadsImages(m, nil) || len(m.Input) != 0 {
		t.Errorf("pictures the person said nothing of: %v", m.Input)
	}
	if m.MessagesCompat == nil || !m.MessagesCompat.ForceAdaptiveThinking {
		t.Errorf("a reasoning model of the Messages API thinks as %+v", m.MessagesCompat)
	}
	opus := ai.Model{Provider: providers.Anthropic, ID: "claude-opus-5-5"}
	if !reflect.DeepEqual(s.Describe(opus), providers.Normalize(opus)) {
		t.Fatal("a catalog model is not the catalog's")
	}
}
