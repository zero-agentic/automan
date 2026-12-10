package operator

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/golden"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/approval"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// assistantHarness is a harness whose Runner keeps the assistant's conversations, and asks
// the person through the gateway.
func assistantHarness(t *testing.T, more ...func(*Options)) *harness {
	t.Helper()
	data := t.TempDir()
	return newHarnessWith(t, func(o *Options) {
		o.WorkspacesDir = filepath.Join(data, "workspaces")
		o.Extensions = Capabilities()
		o.TranscriptDir = filepath.Join(data, "transcripts")
		o.OwnDirs = []string{data}
		for _, f := range more {
			f(o)
		}
	}, func(*gateway.Options) {})
}

// startAssistant starts a conversation of the assistant's and returns its id.
func (h *harness) startAssistant(t *testing.T, task string, mode policy.Mode) string {
	t.Helper()
	if h.r.opt.Ask == nil {
		h.r.opt.Ask = h.g.Confirm
	}
	id, err := h.r.Start(Config{Provider: providers.Anthropic, Agent: assistantAgent}, Request{Task: task, Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// ended waits for the conversation id to end.
func (h *harness) ended(t *testing.T, id string) Status {
	t.Helper()
	var st Status
	eventually(t, "the conversation ends", func() bool {
		var ok bool
		st, ok = h.r.Conversation(id)
		return ok && !st.Running()
	})
	return st
}

// offered are the names of the tools a request offers.
func offered(r request) []string {
	list, _ := r.body["tools"].([]any)
	var out []string
	for _, x := range list {
		m, _ := x.(map[string]any)
		name, _ := m["name"].(string)
		out = append(out, name)
	}
	return out
}

// The assistant's conversation has no phone: a turn of text is its reply and ends
// the stretch Done, with no nudge; it is continued without a gateway task,
// also after a restart, and Delete takes its folder.
func TestAssistantConversation(t *testing.T) {
	h := assistantHarness(t)
	h.api.turns = []turn{writes("Hello. What shall we do?"), writes("Done that.")}
	id := h.startAssistant(t, "Hi there", "")
	st := h.ended(t, id)
	if st.End != runtime.Done || st.Summary != "Hello. What shall we do?" || st.HasPhone() || st.Device != "" || st.TaskID != "" || !st.Continuable {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests: a nudge?", len(reqs))
	}
	first := userBlocks(t, reqs[0], 0)
	text, _ := first[len(first)-1]["text"].(string)
	if !strings.Contains(text, "Permission mode: Auto") || !strings.HasSuffix(text, "The person wrote to you in Automan:\n<message>\nHi there\n</message>") {
		t.Errorf("the first message: %q", text)
	}
	if list := h.r.Conversations(false); len(list) != 1 || list[0].ID != id {
		t.Errorf("conversations: %+v", list)
	}
	folder := h.r.workspace(id)
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		t.Fatalf("its folder: %v", err)
	}
	if err := h.r.Continue(id, "And now?", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.ended(t, id); st.End != runtime.Done || st.Summary != "Done that." || st.Continues != 1 {
		t.Fatalf("continued: %+v", st)
	}

	// A restart: the transcript is the assistant's, and it goes on.
	h.r.Close()
	r := New(h.r.opt)
	t.Cleanup(r.Close)
	if list := r.Conversations(false); len(list) != 1 || list[0].ID != id || list[0].HasPhone() {
		t.Fatalf("conversations after a restart: %+v", list)
	}
	r.Open(id)
	eventually(t, "it opens", func() bool { _, ok := r.Conversation(id); return ok })
	if st, _ := r.Conversation(id); !st.Continuable {
		t.Fatalf("opened: %+v", st)
	}
	h.api.turns = []turn{writes("Back again.")}
	if err := r.Continue(id, "Still there?", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it ends", func() bool { st, _ := r.Conversation(id); return st.End == runtime.Done && st.Summary == "Back again." })
	reqs = h.api.requests()
	if last := reqs[len(reqs)-1]; !strings.Contains(last.raw, "Hi there") || !strings.Contains(last.raw, "Done that.") {
		t.Errorf("the conversation so far is not in the request: %s", last.raw)
	}
	// The sweep keeps the assistant's transcript.
	r.sweep(context.Background())
	if _, ok := r.index.get(id); !ok {
		t.Error("swept")
	}
	if err := r.Delete(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("the folder stays: %v", err)
	}
}

// A conversation read back keeps the folder its file's header names, also
// when the Runner's folder of folders moved.
func TestResumedConversationKeepsItsFolder(t *testing.T) {
	h := assistantHarness(t)
	h.api.turns = []turn{writes("Hello.")}
	id := h.startAssistant(t, "Hi", "")
	h.ended(t, id)
	folder := h.r.workspace(id)
	h.r.Close()
	o := h.r.opt
	o.WorkspacesDir = t.TempDir()
	r := New(o)
	t.Cleanup(r.Close)
	r.Open(id)
	eventually(t, "it opens", func() bool { _, ok := r.Conversation(id); return ok })
	r.mu.Lock()
	got := r.runs[id].folder
	r.mu.Unlock()
	if got != folder {
		t.Errorf("folder %q, want %q", got, folder)
	}
}

// TestRecordedAssistant records the assistant's system prompt and every tool it is
// offered.
func TestRecordedAssistant(t *testing.T) {
	h := assistantHarness(t)
	h.r.opt.Memories, _ = OpenMemories("")
	h.api.turns = []turn{writes("Hello.")}
	id := h.startAssistant(t, "Hi", "")
	h.ended(t, id)
	reqs := h.api.requests()
	raw := strings.ReplaceAll(reqs[0].raw, filepath.ToSlash(h.r.workspace(id)), "<folder>")
	golden.Compare(t, "testdata/operator/assistant.txt", describeAssistant(t, raw))
}

// describeAssistant is a request's system prompt and every tool in full.
func describeAssistant(t *testing.T, raw string) string {
	t.Helper()
	var body struct {
		System []struct{ Text string }
		Tools  []map[string]json.RawMessage
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	var system []string
	for _, b := range body.System {
		system = append(system, b.Text)
	}
	return describeTools(t, strings.Join(system, "\n"), body.Tools, func(string) bool { return true })
}

// The permission mode decides what the assistant's file tools may do: a write
// outside its folder asks the person in Auto, with its diff, and runs on
// their yes; in Full access it does not ask; Read only does not offer it,
// and a change to Read only blocks it at once and takes it away from the
// next request. A write into its own folder never asks.
func TestAssistantPermissions(t *testing.T) {
	outside := t.TempDir()
	target := filepath.Join(outside, "notes.txt")
	write := func(id, path string) call {
		return tool(id, "write", map[string]any{"path": path, "content": "hello\n"})
	}

	t.Run("auto asks", func(t *testing.T) {
		h := assistantHarness(t)
		h.api.turns = []turn{calls(write("w1", target), write("w2", "out/a.txt")), writes("Written.")}
		id := h.startAssistant(t, "Write it", policy.ModeAuto)
		n, ok := needsApproval(t, h)
		if !ok || n.Approval != approval.KindConfirm || n.TaskID != id || n.Detail != target || !strings.Contains(n.Diff, "+hello") {
			t.Fatalf("the question: %+v", n)
		}
		if st, _ := h.r.Conversation(id); st.Waiting != WaitApproval {
			t.Errorf("waiting: %q", st.Waiting)
		}
		if err := h.g.Decide(n.ID, gateway.AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
		st := h.ended(t, id)
		if b, err := os.ReadFile(target); err != nil || string(b) != "hello\n" {
			t.Errorf("the file: %q %v", b, err)
		}
		if !slices.ContainsFunc(st.Log, func(s Step) bool { return s.Tool == "write" && s.Intent == target && s.Status == "done" }) {
			t.Errorf("the log: %+v", st.Log)
		}
		if b, err := os.ReadFile(filepath.Join(h.r.workspace(id), "out", "a.txt")); err != nil || string(b) != "hello\n" {
			t.Errorf("the file in its folder: %q %v", b, err)
		}
		if len(h.g.Needs()) != 0 {
			t.Errorf("asked twice: %+v", h.g.Needs())
		}
		// The write the person approved has the mark in its result's
		// details, kept in the file; the one in its folder has none.
		es, err := session.LoadEntries(onlyTranscript(t, h.r.opt.TranscriptDir).Path)
		if err != nil {
			t.Fatal(err)
		}
		marked := map[string]bool{}
		for _, e := range es {
			if e.Kind == agent.KindToolResult {
				marked[e.CallID] = approvedResult(e.Details)
			}
		}
		if !marked["w1"] || marked["w2"] {
			t.Errorf("approval marks: %v", marked)
		}
	})

	t.Run("full access does not ask", func(t *testing.T) {
		h := assistantHarness(t)
		h.api.turns = []turn{calls(write("w1", target)), writes("Written.")}
		id := h.startAssistant(t, "Write it", policy.ModeFull)
		h.ended(t, id)
		if b, _ := os.ReadFile(target); string(b) != "hello\n" {
			t.Errorf("the file: %q", b)
		}
	})

	t.Run("read only", func(t *testing.T) {
		h := assistantHarness(t)
		var id string
		h.api.turns = []turn{
			calls(tool("l1", "ls", map[string]any{})),
			then(func() {
				if err := h.r.SetMode(id, policy.ModeReadOnly); err != nil {
					t.Error(err)
				}
			}, calls(write("w1", filepath.Join(outside, "late.txt")))),
			writes("I may not."),
		}
		id = h.startAssistant(t, "Write it", policy.ModeAuto)
		h.ended(t, id)
		reqs := h.api.requests()
		if !slices.Contains(offered(reqs[0]), "write") || slices.Contains(offered(reqs[2]), "write") || !slices.Contains(offered(reqs[2]), "read") {
			t.Errorf("tools: %v, then %v", offered(reqs[0]), offered(reqs[2]))
		}
		if _, err := os.Stat(filepath.Join(outside, "late.txt")); !os.IsNotExist(err) {
			t.Error("written in Read only")
		}
		if !strings.Contains(reqs[2].raw, "is not allowed in the permission mode Read only") {
			t.Errorf("no refusal: %s", reqs[2].raw)
		}
	})
}

// Even in Full access, the assistant writes neither into a shell's startup files
// (Windows' Startup folder) nor into Automan's own folders, but for its own
// folder there.
func TestAssistantProtectedPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	startup, written := "~/.ZSHRC", filepath.Join(home, ".ZSHRC")
	if goruntime.GOOS == "windows" {
		t.Setenv("APPDATA", home)
		written = filepath.Join(home, `Microsoft\Windows\Start Menu\Programs\STARTUP\run.bat`)
		startup = written
	}
	h := assistantHarness(t)
	h.api.turns = []turn{
		calls(tool("w1", "write", map[string]any{"path": startup, "content": "x"}),
			tool("w2", "write", map[string]any{"path": filepath.Join(h.r.opt.OwnDirs[0], "rules.yaml"), "content": "x"}),
			tool("w3", "write", map[string]any{"path": "out/ok.txt", "content": "x"})),
		writes("Done."),
	}
	id := h.startAssistant(t, "Write them", policy.ModeFull)
	h.ended(t, id)
	if _, err := os.Stat(written); !os.IsNotExist(err) {
		t.Error("wrote " + startup)
	}
	if _, err := os.Stat(filepath.Join(h.r.opt.OwnDirs[0], "rules.yaml")); !os.IsNotExist(err) {
		t.Error("wrote into Automan's folder")
	}
	if _, err := os.Stat(filepath.Join(h.r.workspace(id), "out", "ok.txt")); err != nil {
		t.Error(err)
	}
	reqs := h.api.requests()
	if n := strings.Count(reqs[1].raw, "is protected"); n != 2 {
		t.Errorf("%d refusals: %s", n, reqs[1].raw)
	}
}

// The files the person attaches and the text they paste go into the assistant's
// folder, and its message says what they are and what was selected. A
// phone's conversation takes files only when its definition has files,
// into its first message, and never a selection.
func TestAssistantContext(t *testing.T) {
	h := assistantHarness(t)
	h.r.opt.Phones = h.g
	src := filepath.Join(t.TempDir(), "leads.csv")
	os.WriteFile(src, []byte("Shop,City\nOslo,Rome\n"), 0o644)
	h.api.turns = []turn{writes("Got them.")}
	if h.r.opt.Ask == nil {
		h.r.opt.Ask = h.g.Confirm
	}
	x := Extra{Files: []string{src, src}, Pasted: []string{"long text"}, Phones: []string{"pixel"}}
	id, err := h.r.Start(Config{Provider: providers.Anthropic, Agent: assistantAgent}, Request{Task: "Look at these", Extra: x})
	if err != nil {
		t.Fatal(err)
	}
	st := h.ended(t, id)
	if len(st.Log) == 0 || !slices.Equal(st.Log[0].Files, []string{"leads.csv", "leads (2).csv", "pasted-1.txt"}) || st.Log[0].Phones != 1 {
		t.Errorf("the message's step: %+v", st.Log)
	}
	folder := h.r.workspace(id)
	for _, f := range []string{"leads.csv", "leads (2).csv", "pasted-1.txt"} {
		if _, err := os.Stat(filepath.Join(folder, "files", f)); err != nil {
			t.Error(err)
		}
	}
	first := userBlocks(t, h.api.requests()[0], 0)
	text, _ := first[len(first)-1]["text"].(string)
	want := "<message>\n<context>\nPhones selected: Pixel 9 (pixel)\n" +
		"Files attached: files/leads.csv (20B, table), files/leads (2).csv (20B, table), files/pasted-1.txt (9B, text)\n</context>\nLook at these\n</message>"
	if !strings.Contains(text, want) {
		t.Errorf("the message: %q", text)
	}

	op := Config{Provider: providers.Anthropic}
	if _, err := h.r.Start(op, Request{Device: "pixel", Task: "Look", Extra: Extra{Phones: []string{"pixel"}}}); !errors.Is(err, ErrExtra) {
		t.Errorf("a phone's conversation with a selection: %v", err)
	}
	h.api.turns = []turn{finishes("Looked.")}
	phoneID, err := h.r.Start(op, Request{Device: "pixel", Task: "Look", Extra: Extra{Files: []string{src}}})
	if err != nil {
		t.Fatal(err)
	}
	if st := h.ended(t, phoneID); !slices.Equal(st.Files, []string{"leads.csv"}) {
		t.Errorf("the phone's first message's files: %v", st.Files)
	}
	reqs := h.api.requests()
	if last := reqs[len(reqs)-1]; !strings.Contains(last.raw, `Files attached: files/leads.csv (20B, table)`) {
		t.Errorf("the phone's first message: %s", last.raw)
	}
	h.api.turns = []turn{finishes("Looked again.")}
	if err := h.r.Continue(phoneID, "And this", nil, Extra{Files: []string{src}}); err != nil {
		t.Fatal(err)
	}
	h.ended(t, phoneID)
	var files []any
	for _, s := range h.task(t).Steps {
		if s.Tool == gateway.PersonStep {
			var args map[string]any
			json.Unmarshal([]byte(s.Args), &args)
			files, _ = args["files"].([]any)
		}
	}
	if len(files) != 1 || files[0] != "leads (2).csv" {
		t.Errorf("the phone's step of the message: %v", files)
	}
	if _, err := os.Stat(filepath.Join(h.r.workspace(phoneID), "files", "leads.csv")); err != nil {
		t.Error(err)
	}
	if err := h.r.Continue(id, "", nil, Extra{Files: []string{src}}); !errors.Is(err, ErrEmpty) {
		t.Errorf("no words: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(folder, "files")); len(entries) != 3 {
		t.Errorf("%d files", len(entries))
	}
}
