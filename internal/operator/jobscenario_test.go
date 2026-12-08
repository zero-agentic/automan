package operator

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/demo"
)

// A batch job over 20 accounts on 4 phones, each row signing in with its own
// password and saving its own token, one row failing its first attempt: every
// row is done with its own values typed on the phones.
func TestScenarioTwentyRowsOnFourPhones(t *testing.T) {
	var notified atomic.Int64
	sr := newSignInRig(t, 4, 20, func(o *Options) {
		o.TranscriptDir = t.TempDir()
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
	if notified.Load() == 0 {
		t.Error("nobody was notified")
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
