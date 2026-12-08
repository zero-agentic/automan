package operator

import (
	"bytes"
	"context"
	"log"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
)

// syncBuffer is a log that many goroutines write.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// captureLogs sends every line of the log package, the default slog handler
// and the gateway's logger to one buffer, until the test ends.
func captureLogs(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	h := slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	rigGateway = func(o *gateway.Options) {
		o.Logger = slog.New(h)
		o.NoScreenshots = false
	}
	t.Cleanup(func() {
		rigGateway = nil
		slog.SetDefault(prev)
		log.SetOutput(os.Stderr)
	})
	return buf
}

// A batch job over 20 accounts on 4 phones, each row signing in with its own
// password and saving its own token, one row failing its first attempt: every
// row is done with the values typed on the phones, and none of the 40 secret
// values is anywhere Automan wrote, sent or showed. The secret columns
// reach the phones only through the grant.
func TestScenarioTwentyRowsOnFourPhones(t *testing.T) {
	logs := captureLogs(t)
	transcripts := t.TempDir()
	var notified atomic.Int64
	sr := newSecretRig(t, 4, 20, func(o *Options) {
		o.TranscriptDir = transcripts
		o.Notify = func() { notified.Add(1) }
	})
	sr.bare()
	retried := sr.accounts.emails[4]
	sr.smodel.errs[retried] = 1
	spec := sr.installing(sr.signIn("p1", "p2", "p3", "p4"))
	spec.Retry = 1
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobDone || len(j.Subs) != 21 {
		t.Fatalf("%s, %d subs", j.State, len(j.Subs))
	}
	attempts := 0
	for row, s := range latest(j) {
		if s.State != SubDone || s.Name != sr.accounts.emails[row-1] {
			t.Errorf("row %d: %+v", row, s)
		}
		if s.Attempt == 2 {
			attempts++
			if s.Name != retried {
				t.Errorf("row %d was retried", row)
			}
		}
	}
	if attempts != 1 {
		t.Errorf("%d rows retried", attempts)
	}

	// The phones got the real values, the app was installed once on each, and
	// its data was cleared after every attempt.
	var all []string
	clears := 0
	for _, d := range sr.devs {
		all = append(all, typed(d)...)
		clears += count(d, "clear", demo.DemoApp)
	}
	want := append(append(slices.Clone(sr.accounts.emails), sr.accounts.passwords...), sr.accounts.tokens...)
	slices.Sort(all)
	slices.Sort(want)
	if !slices.Equal(all, want) {
		t.Errorf("the phones were typed %d texts, want %d", len(all), len(want))
	}
	if clears != 21 {
		t.Errorf("%d clears for 21 attempts", clears)
	}
	if installs := stepTexts(t, sr.g, "phone_app"); countContaining(installs, "nstall") != 4 {
		t.Errorf("installs: %q", installs)
	}
	eventually(t, "the grant ends", func() bool { return len(sr.r.Grants()) == 0 })
	if len(sr.asked) != 1 || notified.Load() == 0 {
		t.Errorf("asked %q, notified %d", sr.asked, notified.Load())
	}

	// What Automan wrote, sent and showed.
	src := sr.sources(t, transcripts, j)
	src.requests = sr.smodel.requests()
	src.texts["log"] = logs.String()
	table, err := sr.datasets.Get(spec.Source.Dataset)
	if err != nil {
		t.Fatal(err)
	}
	src.texts["dataset export"] = string(table.CSV())
	tasks, err := sr.g.History(context.Background(), gateway.HistoryQuery{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	kinds := looked(sr.noLeaks(t, src))
	if kinds["model request"] < 21*8 || kinds["transcript"] != 21 || kinds["job file"] == 0 || kinds["dataset file"] < 2 ||
		kinds["gateway data"] == 0 || len(logs.String()) == 0 || len(tasks) != 21 {
		t.Fatalf("what was looked at: %v, %d history rows, %d bytes of log", kinds, len(tasks), len(logs.String()))
	}
}

func countContaining(texts []string, sub string) int {
	n := 0
	for _, s := range texts {
		if strings.Contains(s, sub) {
			n++
		}
	}
	return n
}
