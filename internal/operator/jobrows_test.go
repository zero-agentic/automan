package operator

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/harness/ai/api/apitest"
	"github.com/zero-agentic/automan/harness/ai/providers"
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
	spec := JobSpec{Dist: DistRows, Instructions: instr("Open Dinely\nSearch for {{Email}}"), Source: Source{Kind: SourceDataset, Dataset: sr.table()}, Target: Target{Phones: []string{"p1"}}}
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, spec)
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
// fails at its first step, before the model has a word, and is not retried.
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

// What the model says in its summary and what the row's words and results
// carry never hold a secret value: not the summary, the status, the
// transcript, the history, nor an export.
func TestSecretsAreScrubbedFromWhatARowSays(t *testing.T) {
	dir := t.TempDir()
	sr := newSecretRig(t, 1, 2, func(o *Options) { o.TranscriptDir = dir })
	sr.smodel.says = " Typed " + sr.accounts.passwords[0] + " and " + sr.accounts.tokens[0] + "."
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobDone || !strings.Contains(j.Subs[0].Summary, "Typed 🔒Password and 🔒API Token.") {
		t.Fatalf("%s: %q", j.State, j.Subs[0].Summary)
	}
	csv, jsn := j.CSV(), mustExport(t, j)
	header, _, _ := strings.Cut(string(csv), "\n")
	if strings.TrimPrefix(header, "\ufeff") != "Row,Email,Region,Phone,Outcome,Reason,Files" {
		t.Errorf("the export's columns: %s", header)
	}
	var rows []struct{ Values map[string]string }
	if err := json.Unmarshal(jsn, &rows); err != nil || len(rows) != 2 || len(rows[0].Values) != 2 || rows[0].Values["Email"] == "" {
		t.Errorf("the export's values: %+v, %v", rows, err)
	}
	kinds := looked(sr.noLeaks(t, sr.sources(t, dir, j)))
	if kinds["transcript"] != 2 {
		t.Errorf("looked at %v", kinds)
	}
	if st, _ := rowOn(sr.r, "p1"); !strings.Contains(st.Summary, "🔒Password") {
		t.Errorf("status summary %q", st.Summary)
	}
}

// The words the model writes before a call are the log's notes; they lose the
// secret values as they come in.
func TestSecretsAreScrubbedFromTheNotesOfTheLog(t *testing.T) {
	dir := t.TempDir()
	sr := newSecretRig(t, 1, 1, func(o *Options) { o.TranscriptDir = dir })
	sr.smodel.thinks = "The password is " + sr.accounts.passwords[0] + ", the token " + sr.accounts.tokens[0] + "."
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	st, _ := rowOn(sr.r, "p1")
	var notes []string
	for _, step := range st.Log {
		notes = append(notes, step.Note)
	}
	if j.State != JobDone || !slices.Contains(notes, "The password is 🔒Password, the token 🔒API Token.") {
		t.Errorf("%s: notes %q", j.State, notes)
	}
	sr.noLeaks(t, sr.sources(t, dir, j))
}

// The thinking of the steps of the log loses the secret values as it comes
// in, as their notes do.
func TestSecretsAreScrubbedFromTheThinkingOfTheLog(t *testing.T) {
	dir := t.TempDir()
	sr := newSecretRig(t, 1, 1, func(o *Options) { o.TranscriptDir = dir })
	sr.smodel.reasons = "The password is " + sr.accounts.passwords[0] + ", the token " + sr.accounts.tokens[0] + "."
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	st, _ := rowOn(sr.r, "p1")
	var thoughts []string
	for _, step := range st.Log {
		thoughts = append(thoughts, step.Thinking)
	}
	if j.State != JobDone || !slices.Contains(thoughts, "The password is 🔒Password, the token 🔒API Token.") {
		t.Errorf("%s: thinking %q", j.State, thoughts)
	}
	sr.noLeaks(t, sr.sources(t, dir, j))
}

// The answer that streams in loses the secret values for those who follow
// it, and the session keeps it as it came.
func TestSecretsAreScrubbedFromTheStreamingAnswer(t *testing.T) {
	sr := newSecretRig(t, 1, 1)
	pw := sr.accounts.passwords[0]
	release := make(chan struct{})
	var once sync.Once
	sr.jobRig.serve = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first := false
		once.Do(func() { first = true })
		if !first {
			sr.smodel.ServeHTTP(w, r)
			return
		}
		b, _ := json.Marshal(message("tool_use", 100, say("Typing "+pw+" next."), use("c0", "phone_launch", map[string]any{"app": demo.DemoApp})))
		sse, err := apitest.Stream(r.URL.Path, b)
		if err != nil {
			t.Error(err)
			return
		}
		stop := []byte("event: content_block_stop")
		head, tail, _ := bytes.Cut(sse, stop)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write(head)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Write(append(stop, tail...))
	})
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	var row string
	eventually(t, "the answer streams in", func() bool {
		st, ok := rowOn(sr.r, "p1")
		m, streams := sr.r.Streaming(st.ID)
		row = st.ID
		return ok && streams && m.Text() != ""
	})
	if m, _ := sr.r.Streaming(row); m.Text() != "Typing 🔒Password next." {
		t.Errorf("streaming %q", m.Text())
	}
	sr.r.mu.Lock()
	ru := sr.r.runs[row]
	sr.r.mu.Unlock()
	if m, _ := ru.s.Streaming(); !strings.Contains(m.Text(), pw) {
		t.Errorf("the session's answer changed: %q", m.Text())
	}
	close(release)
	if j := sr.settled(id); j.State != JobDone {
		t.Fatalf("%s", j.State)
	}
}

// A row whose model writes twice and calls nothing fails with its words, which
// lose the secret values: in the status, in the line the history keeps for
// the task and in the transcript.
func TestSecretsAreScrubbedFromAnIdleEnd(t *testing.T) {
	dir := t.TempDir()
	sr := newSecretRig(t, 1, 1, func(o *Options) { o.TranscriptDir = dir })
	sr.smodel.idle = "Stuck: the password " + sr.accounts.passwords[0] + " is refused."
	id, err := sr.r.StartJob(Config{Provider: providers.Anthropic}, sr.signIn("p1"))
	if err != nil {
		t.Fatal(err)
	}
	j := sr.settled(id)
	if j.State != JobFailed || !strings.Contains(j.Subs[0].Summary, "Stuck: the password 🔒Password is refused.") {
		t.Fatalf("%s: %q", j.State, j.Subs[0].Summary)
	}
	sr.noLeaks(t, sr.sources(t, dir, j))
}

func mustExport(t *testing.T, j Job) []byte {
	t.Helper()
	data, err := j.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return data
}
