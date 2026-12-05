package runtime

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
)

// UsageRow is what one model of one provider used on one day, as the
// provider reported it.
type UsageRow struct {
	Day      string `json:"day"`     // the day in local time, 2006-01-02
	Provider string `json:"service"` // the provider's id
	// Host is the address's host for a provider without an address of
	// its own, so that two addresses typed by hand stay apart.
	Host       string `json:"host,omitempty"`
	Model      string `json:"model"`
	Requests   int    `json:"requests"`
	Input      int64  `json:"input"`
	Output     int64  `json:"output"`
	CacheRead  int64  `json:"cache_read,omitempty"`
	CacheWrite int64  `json:"cache_write,omitempty"`
	// Cost is in US dollars, for the requests whose prices were known;
	// Unpriced counts the tokens of the others.
	Cost     float64 `json:"cost,omitempty"`
	Unpriced int64   `json:"unpriced,omitempty"`
}

// Tokens is every token the row counts, sent and received.
func (r UsageRow) Tokens() int64 { return r.Input + r.Output + r.CacheRead + r.CacheWrite }

// Priced reports whether Cost covers all of the row's tokens.
func (r UsageRow) Priced() bool { return r.Unpriced == 0 }

// UsageKeepDays is how many days UsageLog keeps.
const UsageKeepDays = 180

// UsageLog counts the tokens the conversations use, by day, provider
// and model, in a small JSON file on this device only. Nothing of it
// leaves the device. A nil *UsageLog counts nothing.
type UsageLog struct {
	path   string
	models *ai.Models

	mu     sync.Mutex
	rows   []UsageRow
	loaded bool
}

// OpenUsageLog counts usage in the file at path; empty keeps it in memory.
// The file is read when first needed. The usage of a provider without an
// address of its own in models is kept by the host of its model's.
func OpenUsageLog(path string, models *ai.Models) *UsageLog {
	return &UsageLog{path: path, models: models}
}

type usageFile struct {
	Version int        `json:"version"`
	Rows    []UsageRow `json:"rows"`
}

// Add counts the usage of a request to the model m at t, which is the
// time of its price too. A request that used nothing is not counted.
func (u *UsageLog) Add(t time.Time, m ai.Model, us ai.Usage) {
	if u == nil || us == (ai.Usage{}) {
		return
	}
	row := UsageRow{Day: t.Local().Format(time.DateOnly), Provider: m.Provider, Model: m.ID}
	if p, ok := u.models.GetProvider(m.Provider); !ok || p.BaseURL() == "" {
		row.Host = host(m.BaseURL)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.load()
	i := slices.IndexFunc(u.rows, func(r UsageRow) bool {
		return r.Day == row.Day && r.Provider == row.Provider && r.Host == row.Host && r.Model == row.Model
	})
	if i < 0 {
		u.rows = append(u.rows, row)
		i = len(u.rows) - 1
	}
	r := &u.rows[i]
	r.Requests++
	r.Input += us.Input
	r.Output += us.Output
	r.CacheRead += us.CacheRead
	r.CacheWrite += us.CacheWrite
	if cost, ok := ai.CalculateCost(m, t, us); ok {
		r.Cost += cost
	} else {
		r.Unpriced += us.Input + us.Output + us.CacheRead + us.CacheWrite
	}
	u.prune(t)
	u.save()
}

// Rows returns the rows of the days from since on (2006-01-02; empty for
// all), the newest day first, and within a day the most used first.
func (u *UsageLog) Rows(since string) []UsageRow {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.load()
	var out []UsageRow
	for _, r := range u.rows {
		if r.Day >= since {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b UsageRow) int {
		if c := cmp.Compare(b.Day, a.Day); c != 0 {
			return c
		}
		return cmp.Compare(b.Tokens(), a.Tokens())
	})
	return out
}

// Clear forgets all usage.
func (u *UsageLog) Clear() error {
	if u == nil {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.rows, u.loaded = nil, true
	if u.path == "" {
		return nil
	}
	if err := os.Remove(u.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (u *UsageLog) load() {
	if u.loaded {
		return
	}
	u.loaded = true
	if u.path == "" {
		return
	}
	data, err := os.ReadFile(u.path)
	if err != nil {
		return
	}
	var f usageFile
	if json.Unmarshal(data, &f) == nil {
		u.rows = f.Rows
	}
}

// prune drops the days before the last UsageKeepDays.
func (u *UsageLog) prune(now time.Time) {
	first := now.Local().AddDate(0, 0, -UsageKeepDays+1).Format(time.DateOnly)
	u.rows = slices.DeleteFunc(u.rows, func(r UsageRow) bool { return r.Day < first })
}

// save writes the file; a failure only costs the count, never the task.
func (u *UsageLog) save() {
	if u.path == "" {
		return
	}
	data, err := json.Marshal(usageFile{Version: 1, Rows: u.rows})
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(u.path), 0o700)
	tmp := u.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, u.path)
	}
}

// UsageTotal sums rows.
type UsageTotal struct {
	Tokens   int64
	Cost     float64 // US dollars, of the priced tokens
	Unpriced int64   // tokens whose prices were not known
	Requests int
}

// host is the host of an address.
func host(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Host)
}

// Total sums rows.
func Total(rows []UsageRow) UsageTotal {
	var t UsageTotal
	for _, r := range rows {
		t.Tokens += r.Tokens()
		t.Cost += r.Cost
		t.Unpriced += r.Unpriced
		t.Requests += r.Requests
	}
	return t
}
