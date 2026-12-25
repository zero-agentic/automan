package operator

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
)

var savedRe = regexp.MustCompile(`(?m)^saved: (.+\.(html|json)) · `)

// savedReport reads the report a phone_task_export saved, as HTML and as
// data, and returns the id of the task in it too.
func savedReport(t *testing.T, text string) (page, data, id string) {
	t.Helper()
	m := savedRe.FindAllStringSubmatch(text, -1)
	if len(m) != 2 || m[0][2] != "html" || m[1][2] != "json" {
		t.Fatalf("no report in:\n%s", text)
	}
	html, err := os.ReadFile(m[0][1])
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile(m[1][1])
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Tasks []struct{ ID string }
	}
	if err := json.Unmarshal(js, &doc); err != nil || len(doc.Tasks) != 1 {
		t.Fatalf("%v in:\n%s", err, js)
	}
	return string(html), string(js), doc.Tasks[0].ID
}

// withFiles gives the harness's gateway a data folder, and lets agents in.
func withFiles(dir string) func(*gateway.Options) {
	return func(o *gateway.Options) { o.DataDir, o.TrustNewAgents = dir, true }
}

// TestAgentExportsATask: an agent saves the report of a task it handed
// Automan once the task ended, whether it was done or failed, and nobody
// else's; a running one has none yet.
func TestAgentExportsATask(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, withFiles(dir))
	asked, goOn := make(chan struct{}), make(chan struct{})
	h.api.turns = []turn{
		func(_ string, r *http.Request) any {
			close(asked)
			select {
			case <-goOn:
			case <-r.Context().Done():
			}
			return message("tool_use", 100, use("t1", "phone_launch", map[string]any{"app": "Dinely", "intent": "Open Dinely"}))
		},
		finishes("Dinely is open."),
		calls(finishCall("f", "failed", "There is no such app.")),
	}
	a := h.agent(t, "claude-code", Config{Provider: providers.Anthropic}, true)
	text, _ := a.call(t, "phone_task_run", map[string]any{"task": "Open Dinely"})
	id := taskID(t, text)
	<-asked
	if text, isErr := a.call(t, "phone_task_export", map[string]any{"task_id": id}); !isErr ||
		!strings.HasPrefix(text, "error: invalid_argument") || !strings.Contains(text, "phone_task_wait") {
		t.Fatalf("export while it runs:\n%s", text)
	}
	close(goOn)
	a.waitEnd(t, id)

	other := h.agent(t, "codex", Config{Provider: providers.Anthropic}, true)
	if text, isErr := other.call(t, "phone_task_export", map[string]any{"task_id": id}); !isErr || !strings.HasPrefix(text, "error: not_found") {
		t.Fatalf("another agent's export:\n%s", text)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "files", "*", "*")); len(files) != 0 {
		t.Fatalf("refused exports saved %v", files)
	}

	text, isErr := a.call(t, "phone_task_export", map[string]any{"task_id": id})
	if isErr || firstWord(text) != "settled" || !strings.Contains(text, "recording") {
		t.Fatalf("export:\n%s", text)
	}
	page, _, activity := savedReport(t, text)
	if st, _ := h.conv(t, "pixel"); activity != st.TaskID {
		t.Errorf("the report is of task %q, want %q", activity, st.TaskID)
	}
	for _, want := range []string{"Opened Dinely", "Open Dinely", "Dinely is open.", "Finished: done"} {
		if !strings.Contains(page, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	// The phone is free: it took no lease.
	if ds := h.g.Devices(); ds[0].TaskID != "" {
		t.Errorf("the phone runs %q", ds[0].TaskID)
	}

	text, _ = a.call(t, "phone_task_run", map[string]any{"task": "Open Foo"})
	id = taskID(t, text)
	if text = a.waitEnd(t, id); firstWord(text) != "failed" {
		t.Fatalf("end:\n%s", text)
	}
	text, _ = a.call(t, "phone_task_export", map[string]any{"task_id": id})
	if page, _, _ := savedReport(t, text); !strings.Contains(page, "There is no such app.") {
		t.Error("the failed task's report lacks its summary")
	}
}

// TestAgentExportsAStoppedTask: a task the person stopped has a report too.
func TestAgentExportsAStoppedTask(t *testing.T) {
	h := newHarness(t, withFiles(t.TempDir()))
	asked := make(chan struct{})
	h.api.turns = []turn{
		func(_ string, r *http.Request) any {
			close(asked)
			<-r.Context().Done()
			return nil
		},
	}
	a := h.agent(t, "claude-code", Config{Provider: providers.Anthropic}, true)
	text, _ := a.call(t, "phone_task_run", map[string]any{"task": "Look around"})
	id := taskID(t, text)
	<-asked
	h.g.Stop("pixel")
	h.r.Stop(convID(t, h.r, "pixel"))
	a.waitEnd(t, id)
	text, _ = a.call(t, "phone_task_export", map[string]any{"task_id": id})
	if _, data, _ := savedReport(t, text); !strings.Contains(data, `"state": "stopped"`) {
		t.Errorf("the report does not say it was stopped:\n%s", data)
	}
}

// TestAgentExportWithoutAReport: a task Automan no longer keeps for its agent
// is not found, as for the other phone_task_* tools, nor one the person
// deleted in Activity; one that never reached the phone has no report.
func TestAgentExportWithoutAReport(t *testing.T) {
	h := newHarness(t, withFiles(t.TempDir()))
	h.api.turns = []turn{finishes("Done."), finishes("Done.")}
	a := h.agent(t, "claude-code", Config{Provider: providers.Anthropic}, true)
	export := func(id, code, want string) {
		t.Helper()
		if text, isErr := a.call(t, "phone_task_export", map[string]any{"task_id": id}); !isErr ||
			!strings.HasPrefix(text, "error: "+code) || !strings.Contains(text, want) {
			t.Errorf("got:\n%s\nwant %s, %q", text, code, want)
		}
	}
	run := func() string {
		t.Helper()
		text, _ := a.call(t, "phone_task_run", map[string]any{"task": "Look around"})
		id := taskID(t, text)
		a.waitEnd(t, id)
		return id
	}

	old := run()
	ru := h.r.find("Claude Code", old)
	ru.update(func(st *runtime.Status[taskState]) { st.Ended = time.Now().Add(-keepFor - time.Minute) })
	export(old, "not_found", "in the last day")
	if text, _ := a.call(t, "phone_task_list", nil); strings.Contains(text, old) {
		t.Errorf("phone_task_list has a task that ended over a day ago:\n%s", text)
	}

	deleted := run()
	st, _ := h.conv(t, "pixel")
	if err := h.g.DeleteTasks(t.Context(), []string{st.TaskID}); err != nil {
		t.Fatal(err)
	}
	export(deleted, "not_found", "Activity")

	// The agent holds the phone itself, so the task ends before it starts.
	if text, isErr := a.call(t, "phone_connect", map[string]any{"task": "Mine"}); isErr {
		t.Fatalf("connect:\n%s", text)
	}
	export(run(), "unsupported", "before")
}

// TestAgentExportHasNoQuotes: when the person continues an agent's task
// quoting Automan's reply, the agent's report leaves out what they quoted, as
// its log does; the person's own export keeps it.
func TestAgentExportHasNoQuotes(t *testing.T) {
	h := newHarness(t, withFiles(t.TempDir()))
	h.api.turns = []turn{
		finishes("The battery is at 12%."), finishes("Low Power Mode is on."), finishes("It was on already."),
	}
	a := h.agent(t, "claude-code", Config{Provider: providers.Anthropic}, true)
	text, _ := a.call(t, "phone_task_run", map[string]any{"task": "Check the battery"})
	id := taskID(t, text)
	a.waitEnd(t, id)
	quotes := []string{"battery is at 12%", "Low Power Mode is on"}
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Why so low?", quotes[:1], Extra{}); err != nil {
		t.Fatal(err)
	}
	a.waitEnd(t, id)
	if err := h.r.Continue(convID(t, h.r, "pixel"), "", quotes[1:], Extra{}); err != nil {
		t.Fatal(err)
	}
	a.waitEnd(t, id)

	// messages are the args of the person's messages in a report's data.
	messages := func(data string) string {
		var doc struct {
			Tasks []struct {
				Steps []struct {
					Tool string
					Args json.RawMessage
				}
			}
		}
		if err := json.Unmarshal([]byte(data), &doc); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, st := range doc.Tasks[0].Steps {
			if st.Tool == gateway.PersonStep {
				b.Write(st.Args)
			}
		}
		return b.String()
	}
	text, _ = a.call(t, "phone_task_export", map[string]any{"task_id": id})
	page, data, _ := savedReport(t, text)
	if !strings.Contains(page, "You said: “Why so low?”") || !strings.Contains(page, "You quoted Automan&#39;s reply") {
		t.Errorf("the report lacks the person's messages:\n%s", page)
	}
	args := messages(data)
	if !strings.Contains(args, "Why so low?") {
		t.Errorf("the data lacks the person's words: %s", args)
	}
	for _, q := range quotes {
		if strings.Contains(args, q) {
			t.Errorf("the agent's report has what the person quoted: %s", args)
		}
	}

	st, _ := h.conv(t, "pixel")
	p, err := h.g.ExportHistory(t.Context(), []string{st.TaskID}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(strings.TrimSuffix(p, ".html") + ".json")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range quotes {
		if !strings.Contains(messages(string(b)), q) {
			t.Errorf("the person's own export lacks what they quoted: %q", q)
		}
	}
}
