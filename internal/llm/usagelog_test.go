package llm

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.json")
	models := CreateModels(
		CreateProvider(CreateProviderOptions{ID: "anthropic", BaseURL: AnthropicURL, API: streamsFunc(nil)}),
		CreateProvider(CreateProviderOptions{ID: "custom-1", API: streamsFunc(nil)}),
	)
	u := OpenUsageLog(path, models)
	day := time.Date(2026, 11, 13, 12, 0, 0, 0, time.Local)
	opus := Model{Provider: "anthropic", ID: "claude-opus-5-5", BaseURL: "https://proxy.example", Cost: &ModelCost{ModelCostRates: ModelCostRates{Input: 4, Output: 20}}}
	u.Add(day, opus, Usage{Input: 1_000_000, Output: 100_000})
	u.Add(day, opus, Usage{Input: 1_000_000})
	u.Add(day, Model{Provider: "custom-1", ID: "kimi-k3", BaseURL: "https://GW.example/v1"}, Usage{Input: 5_000_000})
	u.Add(day.AddDate(0, 0, -1), opus, Usage{Input: 10})
	u.Add(day, opus, Usage{}) // nothing used: no request counted
	rows := u.Rows("")
	if len(rows) != 3 {
		t.Fatalf("%+v", rows)
	}
	if r := rows[0]; r.Day != "2026-11-13" || r.Provider != "custom-1" || r.Host != "gw.example" || r.Unpriced != 5_000_000 || r.Cost != 0 {
		t.Errorf("most used first, by its host: %+v", r)
	}
	if r := rows[1]; r.Requests != 2 || r.Input != 2_000_000 || r.Host != "" || math.Abs(r.Cost-(8+2)) > 1e-9 || !r.Priced() {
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
	if got := OpenUsageLog(path, models).Rows(""); len(got) != 3 {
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
