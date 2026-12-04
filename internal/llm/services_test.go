package llm

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServicesFiles(t *testing.T) {
	want := ServicesJSON()
	for _, f := range ServicesFiles {
		got, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date: run go generate ./internal/llm", f)
		}
	}
}

func TestServices(t *testing.T) {
	seen := map[string]bool{}
	names := map[string]bool{}
	for _, s := range Services() {
		if s.ID == "" || seen[s.ID] {
			t.Errorf("ID %q missing or twice", s.ID)
		}
		seen[s.ID] = true
		if n := s.Name + "/" + s.Region; names[n] {
			t.Errorf("two services named %s", n)
		} else {
			names[n] = true
		}
		if s.API != Anthropic && s.API != OpenAI {
			t.Errorf("%s: API %q", s.ID, s.API)
		}
		switch {
		case s.Custom || s.ID == Anthropic:
			if s.BaseURL != "" {
				t.Errorf("%s: an address of its own", s.ID)
			}
		case s.Local:
			if !strings.HasPrefix(s.BaseURL, "http://localhost:") || !s.KeyOptional {
				t.Errorf("%s: %+v", s.ID, s)
			}
		default:
			if !strings.HasPrefix(s.BaseURL, "https://") || strings.HasSuffix(s.BaseURL, "/") || s.KeyOptional {
				t.Errorf("%s: %+v", s.ID, s)
			}
		}
		if s.Region != "" && s.Region != RegionChina && s.Region != RegionGlobal {
			t.Errorf("%s: region %q", s.ID, s.Region)
		}
		if KeyName(s.ID) == "" {
			t.Errorf("%s: no key name", s.ID)
		}
		// A service's own table prices its models, not another's.
		for _, m := range s.PricedModels {
			if _, ok := priceOf(Model{Service: s.ID, Provider: s.API, Name: m}); !ok {
				t.Errorf("%s: %s listed as priced", s.ID, m)
			}
		}
	}
	for id := range servicePrices {
		if !seen[id] {
			t.Errorf("prices for no service: %s", id)
		}
	}
	if s, _ := ServiceByID(Anthropic); len(s.PricedModels) == 0 {
		t.Error("Anthropic's models are not priced")
	}
	// The copies are the caller's.
	s, _ := ServiceByID(Anthropic)
	s.Models[0].ID = "changed"
	if s, _ := ServiceByID(Anthropic); s.Models[0].ID == "changed" {
		t.Error("ServiceByID shares its models")
	}
}

func TestKeyName(t *testing.T) {
	for svc, key := range map[string]string{
		"": Anthropic, Anthropic: Anthropic, CustomAnthropic: Anthropic,
		OpenAI: OpenAI, CustomOpenAI: OpenAI, "deepseek": "deepseek",
	} {
		if got := KeyName(svc); got != key {
			t.Errorf("%q: %s", svc, got)
		}
	}
}

func TestNormalizeService(t *testing.T) {
	c := Model{Service: "deepseek"}.Normalize()
	if c.Provider != OpenAI || c.BaseURL != "https://api.deepseek.com" || c.Name != "deepseek-flash" || c.KeyName() != "deepseek" || c.KeyOptional() {
		t.Fatalf("%+v", c)
	}
	c = Model{Service: "deepseek", Name: "deepseek-v4-pro", BaseURL: "https://proxy.example/v1/"}.Normalize()
	if c.Provider != OpenAI || c.BaseURL != "https://proxy.example/v1" || c.Name != "deepseek-v4-pro" {
		t.Fatalf("%+v", c)
	}
	c = Model{Service: "ollama"}.Normalize()
	if c.Name != "" || !c.KeyOptional() || c.BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("%+v", c)
	}
	c = Model{Service: CustomAnthropic, BaseURL: "https://x"}.Normalize()
	if c.Provider != Anthropic || c.Name != DefaultModel || c.KeyName() != Anthropic {
		t.Fatalf("%+v", c)
	}
	c = Model{Service: OpenAI, Name: "m"}.Normalize()
	if c.Provider != OpenAI || c.BaseURL != DefaultOpenAIURL || c.KeyName() != OpenAI {
		t.Fatalf("%+v", c)
	}
	// No service is Anthropic's.
	c = Model{}.Normalize()
	if c.Service != Anthropic || c.Provider != Anthropic || c.Name != DefaultModel {
		t.Fatalf("%+v", c)
	}
}

func TestServicePrices(t *testing.T) {
	cost := func(m Model, at time.Time) float64 {
		t.Helper()
		p, ok := priceOf(m)
		if !ok {
			t.Fatalf("%+v not priced", m)
		}
		return p.at(at).cost(Usage{Input: 1_000_000})
	}
	ds := Model{Service: "deepseek", Provider: OpenAI, Name: "deepseek-flash"}
	wed := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	if got := cost(ds, wed.Add(2*time.Hour)); math.Abs(got-0.30) > 1e-9 {
		t.Errorf("DeepSeek at peak: %v", got)
	}
	for _, at := range []time.Time{wed.Add(5 * time.Hour), wed.Add(12 * time.Hour), wed.AddDate(0, 0, 3).Add(2 * time.Hour)} {
		if got := cost(ds, at); math.Abs(got-0.15) > 1e-9 {
			t.Errorf("DeepSeek off-peak at %v: %v", at, got)
		}
	}
	gc := Model{Service: "gemini", Provider: OpenAI, Name: "gemini-4-carbon"}
	if a, b := cost(gc, geminiRise.Add(-time.Second)), cost(gc, geminiRise); a != 2 || b != 4 {
		t.Errorf("Gemini 4 Carbon: %v, then %v", a, b)
	}
	// The longest start wins.
	if got := cost(Model{Service: "glm-intl", Provider: OpenAI, Name: "glm-5.3-flash"}, wed); math.Abs(got-0.15) > 1e-9 {
		t.Errorf("GLM-5.3-Flash: %v", got)
	}
	for _, m := range []Model{
		{Service: CustomOpenAI, Provider: OpenAI, Name: "gpt-5.6-terra"},
		{Service: "kimi-intl", Provider: OpenAI, Name: "kimi-k3"},
		{Service: "glm-cn", Provider: OpenAI, Name: "glm-5.3-flash"},
		{Service: "openrouter", Provider: OpenAI, Name: "anthropic/claude-sonnet-5.5"},
	} {
		if _, ok := priceOf(m); ok {
			t.Errorf("%s priced on %s", m.Name, m.Service)
		}
	}
	if !(Model{Service: OpenAI, Name: "gpt-5.6-terra"}).Normalize().Priced() {
		t.Error("OpenAI's model not priced")
	}
	if !(Model{Service: CustomAnthropic, BaseURL: "https://x"}).Normalize().Priced() {
		t.Error("a Claude model on a typed address not priced at Anthropic's prices")
	}
}

func TestUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	u := OpenUsageLog(path)
	day := time.Date(2026, 11, 13, 12, 0, 0, 0, time.Local)
	opus := Model{Service: Anthropic, Name: "claude-opus-5-5"}
	u.Add(day, opus, Usage{Input: 1_000_000, Output: 100_000})
	u.Add(day, opus, Usage{Input: 1_000_000})
	u.Add(day, Model{Service: "kimi-cn", Name: "kimi-k3"}, Usage{Input: 5_000_000})
	u.Add(day.AddDate(0, 0, -1), opus, Usage{Input: 10})
	u.Add(day, opus, Usage{}) // nothing used: no request counted
	rows := u.Rows("")
	if len(rows) != 3 {
		t.Fatalf("%+v", rows)
	}
	if r := rows[0]; r.Day != "2026-11-13" || r.Service != "kimi-cn" || r.Unpriced != 5_000_000 || r.Cost != 0 {
		t.Errorf("most used first: %+v", r)
	}
	if r := rows[1]; r.Requests != 2 || r.Input != 2_000_000 || math.Abs(r.Cost-(8+2)) > 1e-9 || !r.Priced() {
		t.Errorf("Opus: %+v", r)
	}
	if rows[2].Day != "2026-11-12" {
		t.Errorf("oldest last: %+v", rows[2])
	}
	if got := u.Rows("2026-11-13"); len(got) != 2 {
		t.Errorf("since: %+v", got)
	}
	tot := Total(rows)
	if tot.Requests != 4 || tot.Tokens != 7_100_010 || tot.Unpriced != 5_000_000 {
		t.Errorf("total: %+v", tot)
	}

	// The file has it, for the next start; and only this device's user
	// can read it.
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("file: %v %v", fi, err)
	}
	var f usageFile
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 || len(f.Rows) != 3 {
		t.Fatalf("file %s: %v", data, err)
	}
	if got := OpenUsageLog(path).Rows(""); len(got) != 3 {
		t.Fatalf("read back: %+v", got)
	}

	// Old days go.
	u.Add(day.AddDate(0, 0, UsageKeepDays), opus, Usage{Input: 1})
	if got := u.Rows(""); len(got) != 1 {
		t.Errorf("after %d days: %+v", UsageKeepDays, got)
	}
	if err := u.Clear(); err != nil || len(u.Rows("")) != 0 {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("file after Clear: %v", err)
	}
	var none *UsageLog
	none.Add(day, opus, Usage{Input: 1})
	if none.Rows("") != nil {
		t.Error("a nil UsageLog counted")
	}
}
