package operator

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
)

// bare takes the Demo App off the phones, for a job that installs it.
func (sr *signInRig) bare() {
	sr.t.Helper()
	for _, d := range sr.devs {
		if err := d.UninstallApp(context.Background(), demo.DemoApp); err != nil {
			sr.t.Fatal(err)
		}
	}
}

// count is how many of the inputs of a phone are of kind.
func count(d *demo.Device, kind, text string) int {
	n := 0
	for _, in := range d.Inputs() {
		if in.Kind == kind && (text == "" || in.Text == text) {
			n++
		}
	}
	return n
}

// stepTexts are the texts of the steps of every task in the gateway's
// history that has a step with the tool.
func stepTexts(t *testing.T, g *gateway.Gateway, tool string) []string {
	t.Helper()
	tasks, err := g.History(context.Background(), gateway.HistoryQuery{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tk := range tasks {
		for _, s := range tk.Steps {
			if tool == "" || s.Tool == tool {
				out = append(out, s.Text)
			}
		}
	}
	return out
}

// A row of a job that installs a file: the phone has the file from its first
// row only, its data is cleared after each row, the model has no phone_app,
// and what it types is the row's own.
func TestRowsInstallAndClear(t *testing.T) {
	sr := newSignInRig(t, 2, 6)
	sr.bare()
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.installing(sr.signIn("p1", "p2")))
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobDone {
		t.Fatalf("%s: %+v", j.State, j.Subs)
	}
	var all []string
	for _, d := range sr.devs {
		all = append(all, typed(d)...)
	}
	want := append(append(slices.Clone(sr.accounts.emails), sr.accounts.passwords...), sr.accounts.tokens...)
	slices.Sort(all)
	slices.Sort(want)
	if !slices.Equal(all, want) {
		t.Errorf("typed %q", all)
	}
	rows := map[string]int{}
	for _, s := range j.Subs {
		rows[s.Device]++
	}
	for _, d := range sr.devs {
		if n := count(d, "clear", demo.DemoApp); n != rows[d.Info().ID] {
			t.Errorf("%s: %d clears for %d rows", d.Info().ID, n, rows[d.Info().ID])
		}
		staged := filepath.Join(sr.g.FilesDir(d.Info().ID), "jobs", id, "install", "automan-test-1.apk")
		if _, err := os.Stat(staged); err != nil {
			t.Errorf("%s: the file is not staged: %v", d.Info().ID, err)
		}
	}
	var installs int
	for _, s := range stepTexts(t, sr.g, "phone_app") {
		if strings.Contains(s, "nstall") {
			installs++
		}
	}
	if installs != 2 {
		t.Errorf("%d installs for 2 phones: %q", installs, stepTexts(t, sr.g, "phone_app"))
	}
	sr.smodel.mu.Lock()
	defer sr.smodel.mu.Unlock()
	for _, banned := range []string{"phone_app", "remember"} {
		if slices.Contains(sr.smodel.tools, banned) {
			t.Errorf("a row has %s", banned)
		}
	}
}

// A file that is not the one the person picked is not installed: the row
// fails at its first step, before the model has a word, and is not retried.
func TestRowFailsWhenTheFileChanged(t *testing.T) {
	sr := newSignInRig(t, 1, 1)
	sr.bare()
	data, err := os.ReadFile(apk(t))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	spec := sr.signIn("p1")
	spec.Install, spec.ClearAfterRow, spec.Apps, spec.Retry = nil, false, nil, 2
	in, err := ReadInstall(file)
	if err != nil {
		t.Fatal(err)
	}
	spec.Install = &in
	if err := os.WriteFile(file, append(data, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, spec)
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobFailed || len(j.Subs) != 1 || j.Subs[0].Cause != CauseSetup || !strings.Contains(j.Subs[0].Summary, "changed after it was picked") ||
		len(sr.smodel.requests()) != 0 || len(sr.devs[0].Inputs()) != 0 {
		t.Errorf("%s: %+v, %d requests, inputs %v", j.State, j.Subs, len(sr.smodel.requests()), sr.devs[0].Inputs())
	}
}
