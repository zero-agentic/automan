package harness

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
)

// bare takes the Demo App off the phones, for a job that installs it.
func (sr *secretRig) bare() {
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

// A row of a job that installs a file and types secrets: the phone has the
// file from its first row only, its data is cleared after each row, the
// model is told which words are secrets and given neither them nor the tools
// that would show them, and what it types is the row's own.
func TestRowsInstallClearAndTypeSecrets(t *testing.T) {
	sr := newSecretRig(t, 2, 6)
	sr.bare()
	id, err := sr.r.StartJob(Config{}, sr.installing(sr.signIn("p1", "p2")))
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
	for _, banned := range []string{"phone_app", "phone_traffic", "remember"} {
		if slices.Contains(sr.smodel.tools, banned) {
			t.Errorf("a row has %s", banned)
		}
	}
	for _, first := range sr.smodel.firsts {
		for _, c := range []string{"🔒Password", "🔒API Token", "column", "Sign in as user"} {
			if !strings.Contains(first, c) {
				t.Errorf("the first message lacks %q:\n%s", c, first)
			}
		}
	}
}

// A job that types no secret keeps the tools it had.
func TestRowsWithoutSecretsKeepTheirTools(t *testing.T) {
	sr := newSecretRig(t, 1, 2)
	spec := JobSpec{Steps: []string{"Open Dinely", "Search for {{Email}}"}, Dataset: sr.table(), Phones: []string{"p1"}}
	id, err := sr.r.StartJob(Config{}, spec)
	if err != nil {
		t.Fatal(err)
	}
	sr.settled(id)
	sr.smodel.mu.Lock()
	defer sr.smodel.mu.Unlock()
	if !slices.Contains(sr.smodel.tools, "phone_traffic") || strings.Contains(sr.smodel.firsts[0], "column") {
		t.Errorf("tools %v\n%s", sr.smodel.tools, sr.smodel.firsts[0])
	}
}

// A file that is not the one the person picked is not installed: the row
// fails at its first step, before the model has a word.
func TestRowFailsWhenTheFileChanged(t *testing.T) {
	sr := newSecretRig(t, 1, 1)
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
	spec.Install, spec.ClearAfterRow, spec.Apps = nil, false, nil
	in, err := ReadInstall(file)
	if err != nil {
		t.Fatal(err)
	}
	spec.Install = &in
	if err := os.WriteFile(file, append(data, 0), 0o600); err != nil {
		t.Fatal(err)
	}
	id, err := sr.r.StartJob(Config{}, spec)
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobFailed || !strings.Contains(j.Subs[0].Summary, "changed after it was picked") || len(sr.smodel.requests()) != 0 || len(sr.devs[0].Inputs()) != 0 {
		t.Errorf("%s: %+v, %d requests, inputs %v", j.State, j.Subs, len(sr.smodel.requests()), sr.devs[0].Inputs())
	}
}

// What the model says in its summary and what the row's words and results
// carry never hold a secret value: not the summary, the status, the
// transcript, the history, nor an export.
func TestSecretsAreScrubbedFromWhatARowSays(t *testing.T) {
	dir := t.TempDir()
	sr := newSecretRig(t, 1, 2, func(o *Options) { o.TranscriptDir = dir })
	sr.smodel.says = " Typed " + sr.accounts.passwords[0] + " and " + sr.accounts.tokens[0] + "."
	id, err := sr.r.StartJob(Config{}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobDone || !strings.Contains(j.Subs[0].Summary, "Typed 🔒Password and 🔒API Token.") {
		t.Fatalf("%s: %q", j.State, j.Subs[0].Summary)
	}
	csv, jsn := j.CSV(), mustExport(t, j)
	for _, v := range sr.accounts.values() {
		for name, text := range map[string]string{"csv": string(csv), "json": string(jsn), "task": j.Subs[0].Summary + j.Subs[1].Summary} {
			if strings.Contains(text, v) {
				t.Errorf("%s holds %s", name, v)
			}
		}
	}
	header, _, _ := strings.Cut(string(csv), "\n")
	if strings.TrimPrefix(header, "\ufeff") != "Row,Email,Region,Phone,Outcome,Reason,Files" {
		t.Errorf("the export's columns: %s", header)
	}
	var rows []struct{ Values map[string]string }
	if err := json.Unmarshal(jsn, &rows); err != nil || len(rows) != 2 || len(rows[0].Values) != 2 || rows[0].Values["Email"] == "" {
		t.Errorf("the export's values: %+v, %v", rows, err)
	}
	var seen int
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		seen++
		for _, v := range sr.accounts.values() {
			if strings.Contains(string(data), v) {
				t.Errorf("%s holds %s", d.Name(), v)
			}
		}
		return nil
	})
	if err != nil || seen != 2 {
		t.Fatalf("%d transcripts: %v", seen, err)
	}
	tasks, err := sr.g.History(context.Background(), gateway.HistoryQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, tk := range tasks {
		text := tk.Title
		for _, s := range tk.Steps {
			text += s.Text + s.Args
		}
		for _, v := range sr.accounts.values() {
			if strings.Contains(text, v) {
				t.Errorf("history task %s holds %s", tk.ID, v)
			}
		}
	}
	if st, _ := sr.r.Status("p1"); strings.Contains(st.Summary+st.Task, sr.accounts.passwords[1]) {
		t.Errorf("status %+v", st)
	}
}

func mustExport(t *testing.T, j Job) []byte {
	t.Helper()
	data, err := j.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return data
}
