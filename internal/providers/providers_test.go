package providers

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/zero-agentic/automan/internal/llm"
)

// TestDefaults lists the services Automan knows, without the phones'
// custom entries, each with its suggested models and the first on.
func TestDefaults(t *testing.T) {
	l := Defaults()
	if _, ok := l.Find(llm.CustomOpenAI); ok {
		t.Fatal("a custom entry is a provider")
	}
	a, ok := l.Find(llm.Anthropic)
	if !ok || a.On || len(a.Models) != 3 || !a.Models[0].On || a.Models[1].On || a.URL() != llm.AnthropicURL || a.APIOf() != APIAnthropic {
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
	price := &llm.Price{Input: 1, Output: 2}
	gw := Provider{ID: "custom-a1", Name: "Gateway", API: APIResponses, BaseURL: "https://gw.example/v1", On: true,
		Models: []Model{{ID: "openai/gpt-x", On: true, Price: price}, {ID: "off"}}}
	l := merge([]Provider{gw})
	got, ok := l.Resolve(ParseRef("custom-a1/openai/gpt-x"))
	want := llm.Model{Service: "custom-a1", Provider: llm.OpenAI, Name: "openai/gpt-x", BaseURL: "https://gw.example/v1", Responses: true, Price: price}
	if !ok || got != want || got.KeyName() != "custom-a1" || !got.KeyOptional() {
		t.Fatalf("resolved %+v %v", got, ok)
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
	if last.Name != "Gateway" || last.APIOf() != APIChat || last.API != APIChat || !last.Custom() {
		t.Fatalf("custom: %+v", last)
	}
	if _, ok := got.Find("custom-x"); ok {
		t.Fatal("a provider without a name was kept")
	}
}

// The providers the person added are in the store's Models, as saved.
func TestStoreModels(t *testing.T) {
	ms := llm.CreateModels()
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
