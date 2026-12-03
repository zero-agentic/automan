package harness

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/transcript"
)

// restartHarness is a harness whose gateway keeps its history in data and
// whose Runner keeps transcripts in dir: made twice over the same folders,
// the second is the Automan that starts after the first closed or crashed.
func restartHarness(t *testing.T, data, dir string) *harness {
	t.Helper()
	return newHarnessWith(t, func(o *Options) { o.TranscriptDir = dir },
		func(o *gateway.Options) { o.DataDir = data })
}

// cutOff runs a task on h that Automan's closing interrupts: the model
// launches Dinely, looks, and its third request is in flight when the Runner
// closes. It returns the requests the fake service had by then.
func cutOff(t *testing.T, h *harness, x Extra) []request {
	t.Helper()
	return cutOffBy(t, h, func() error {
		return h.r.StartWith(Config{Service: llm.Anthropic}, "pixel", "Add my usual lunch to the cart", x)
	})
}

// cutOffBy is cutOff for a task that start begins.
func cutOffBy(t *testing.T, h *harness, start func() error) []request {
	t.Helper()
	closed := make(chan struct{})
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 100, say("Opening Dinely."), use("t1", "phone_launch", map[string]any{"app": "Dinely"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, say("Looking."), use("t2", "phone_observe", map[string]any{}))
		},
		func(_ string, r *http.Request) any {
			go func() {
				h.r.Close()
				close(closed)
			}()
			<-r.Context().Done()
			return nil
		},
	}
	if err := start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(15 * time.Second):
		t.Fatal("the Runner did not close")
	}
	h.g.Flush()
	return h.api.requests()
}

// messagesOf are the messages of a Messages API request.
func messagesOf(t *testing.T, r request) []string {
	t.Helper()
	msgs, _ := r.body["messages"].([]any)
	var out []string
	for _, m := range msgs {
		b, _ := json.Marshal(m)
		out = append(out, string(b))
	}
	return out
}

// An Automan that closed while a task ran: the next one shows the task as
// Interrupted, in the Runner's Status and as the gateway's outcome, and
// Continue goes on with the whole conversation, as a new task of the gateway
// that the transcript links to the first.
func TestInterruptedTaskContinuesAfterARestart(t *testing.T) {
	ctx := context.Background()
	data, dir := t.TempDir(), t.TempDir()
	picture := []byte{0x89, 'P', 'N', 'G', 4, 5}

	h1 := restartHarness(t, data, dir)
	before := cutOff(t, h1, Extra{Images: []Image{{Data: picture, MIME: "image/png"}}})
	if len(before) != 3 {
		t.Fatalf("%d requests before the close", len(before))
	}
	info := onlyTranscript(t, dir)
	if info.Ended || len(info.Tasks) != 1 {
		t.Fatalf("a closed Runner wrote an end: %+v", info)
	}
	first := info.Tasks[0]

	h2 := restartHarness(t, data, dir)
	st, ok := h2.r.Status("pixel")
	if !ok || st.End != Interrupted || !st.Continuable || st.Running() {
		t.Fatalf("status after the restart: %+v, %v", st, ok)
	}
	if st.TaskID != first || st.Task != "Add my usual lunch to the cart" || st.Device != "pixel" || st.Config.Model != "claude-opus-5-5" ||
		!st.Priced || st.Cost <= 0 || st.Tokens == 0 || st.Steps != 2 || st.ID == "" || st.Started.IsZero() || st.Ended.IsZero() {
		t.Fatalf("status: %+v", st)
	}
	tasks, err := h2.g.History(ctx, gateway.HistoryQuery{})
	if err != nil || len(tasks) != 1 || tasks[0].ID != first || tasks[0].Outcome != gateway.OutcomeInterrupted {
		t.Fatalf("history: %+v, %v", tasks, err)
	}
	// Nothing happens to the phone, or to the file, until Continue.
	if got := onlyTranscript(t, dir); got.Ended {
		t.Fatalf("restoring ended the transcript: %+v", got)
	}

	h2.api.turns = []func(string, *http.Request) any{finishes("Added it.")}
	if err := h2.r.Continue("pixel", "Go on, please"); err != nil {
		t.Fatal(err)
	}
	st = h2.wait(t)
	if st.End != Done || st.Summary != "Added it." || st.Continues != 1 || st.TaskID == first || st.TaskID == "" {
		t.Fatalf("status after Continue: %+v", st)
	}

	// The next request holds the whole conversation: the first message with
	// the picture, the model's two turns and what they came to, then the
	// message that continues it. The first three messages are those the
	// model had when Automan closed.
	req := h2.api.requests()
	if len(req) != 1 {
		t.Fatalf("%d requests after Continue", len(req))
	}
	got, want := messagesOf(t, req[0]), messagesOf(t, before[2])
	if len(got) != len(want) || len(want) != 5 {
		t.Fatalf("%d messages, had %d:\n%s", len(got), len(want), req[0].raw)
	}
	for i := range want[:4] {
		if got[i] != want[i] {
			t.Errorf("message %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
	// The last user message is the results the model had not answered when
	// Automan closed, now with the message that continues the task.
	if !strings.HasPrefix(got[4], strings.TrimSuffix(want[4], `],"role":"user"}`)) ||
		!strings.Contains(got[4], "The task had ended") || !strings.Contains(got[4], "Go on, please") {
		t.Errorf("the continuing message:\n got %s\nwant %s and more", got[4], want[4])
	}
	if !strings.Contains(got[0], base64.StdEncoding.EncodeToString(picture)) {
		t.Errorf("the shared picture is not in the first message: %s", got[0])
	}
	if req[0].header.Get("Authorization") != "Bearer "+testKey {
		t.Errorf("headers: %v", req[0].header)
	}

	// The transcript runs as both tasks, and ends.
	info = onlyTranscript(t, dir)
	if !info.Ended || info.End != string(Done) || len(info.Tasks) != 2 || info.Tasks[0] != first || info.Tasks[1] != st.TaskID {
		t.Fatalf("transcript after Continue: %+v", info)
	}
	// Another start finds nothing to continue.
	h3 := restartHarness(t, data, dir)
	if st, ok := h3.r.Status("pixel"); ok {
		t.Errorf("an ended task was restored: %+v", st)
	}
}

// The file may have been cut anywhere: in the middle of a line, or after a
// request that never got its answer. Continue still goes on.
func TestInterruptedTaskWithACutFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		cut  func(t *testing.T, path string)
		msgs int // the messages of the request after Continue, the last of them the continuing one
	}{
		{"half a line added", func(t *testing.T, path string) {
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			f.WriteString(`{"type":"message","kind":"assistant","id":"m9","at":"2026-12-01T21:5`)
		}, 5},
		{"the last line cut", func(t *testing.T, path string) {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// The last line is the send of the third request.
			lines := bytes.SplitAfter(bytes.TrimRight(b, "\n"), []byte("\n"))
			last := lines[len(lines)-1]
			if !bytes.HasPrefix(last, []byte(`{"type":"send"`)) {
				t.Fatalf("the last line: %s", last)
			}
			if err := os.Truncate(path, int64(len(b)-len(last)/2)); err != nil {
				t.Fatal(err)
			}
		}, 5},
		{"the last answer cut", func(t *testing.T, path string) {
			// Automan died while it wrote the last turn's results: the turn
			// goes, with what follows, and the model is asked again.
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := bytes.SplitAfter(bytes.TrimRight(b, "\n"), []byte("\n"))
			var keep int
			for i := len(lines) - 1; i >= 0; i-- {
				if bytes.HasPrefix(lines[i], []byte(`{"type":"message","kind":"tool_result"`)) {
					keep = len(bytes.Join(lines[:i], nil)) + len(lines[i])/2
					break
				}
			}
			if err := os.Truncate(path, int64(keep)); err != nil {
				t.Fatal(err)
			}
		}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, dir := t.TempDir(), t.TempDir()
			cutOff(t, restartHarness(t, data, dir), Extra{})
			tc.cut(t, onlyTranscript(t, dir).Path)

			h := restartHarness(t, data, dir)
			if st, ok := h.r.Status("pixel"); !ok || st.End != Interrupted || !st.Continuable {
				t.Fatalf("status: %+v, %v", st, ok)
			}
			h.api.turns = []func(string, *http.Request) any{finishes("Added it.")}
			if err := h.r.Continue("pixel", "Go on"); err != nil {
				t.Fatal(err)
			}
			if st := h.wait(t); st.End != Done {
				t.Fatalf("status: %+v", st)
			}
			got := messagesOf(t, h.api.requests()[0])
			if len(got) != tc.msgs || !strings.Contains(got[0], "Add my usual lunch to the cart") ||
				!strings.Contains(got[len(got)-1], "The task had ended") || !strings.Contains(got[len(got)-1], "Go on") {
				t.Fatalf("request of %d messages, want %d, the last the continuing one:\n%s", len(got), tc.msgs, h.api.requests()[0].raw)
			}
			// The file reads whole again: every line parses, and it ends.
			transcriptLines(t, dir)
			if info := onlyTranscript(t, dir); !info.Ended || info.End != string(Done) {
				t.Fatalf("transcript: %+v", info)
			}
		})
	}
}

// Dismissing an interrupted task ends it for good: the transcript says so,
// and the next start offers nothing. Its Activity outcome stays.
func TestDismissInterruptedTask(t *testing.T) {
	ctx := context.Background()
	data, dir := t.TempDir(), t.TempDir()
	cutOff(t, restartHarness(t, data, dir), Extra{})

	h2 := restartHarness(t, data, dir)
	if st, ok := h2.r.Status("pixel"); !ok || st.End != Interrupted {
		t.Fatalf("status: %+v, %v", st, ok)
	}
	h2.r.Dismiss("pixel")
	if _, ok := h2.r.Status("pixel"); ok {
		t.Fatal("dismissed, and still there")
	}
	if err := h2.r.Continue("pixel", "Go on"); !errors.Is(err, ErrCannotContinue) {
		t.Errorf("Continue after Dismiss: %v", err)
	}
	h2.r.Close() // the end is written off the caller's goroutine; Close waits for it
	if info := onlyTranscript(t, dir); !info.Ended || info.End != string(Interrupted) {
		t.Fatalf("transcript: %+v", info)
	}
	h3 := restartHarness(t, data, dir)
	if st, ok := h3.r.Status("pixel"); ok {
		t.Errorf("restored after it was dismissed: %+v", st)
	}
	tasks, _ := h3.g.History(ctx, gateway.HistoryQuery{})
	if len(tasks) != 1 || tasks[0].Outcome != gateway.OutcomeInterrupted {
		t.Errorf("history: %+v", tasks)
	}
}

// A new task on the phone puts the interrupted one away, as dismissing does.
func TestNewTaskEndsTheInterruptedOne(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	cutOff(t, restartHarness(t, data, dir), Extra{})
	h := restartHarness(t, data, dir)
	h.api.turns = []func(string, *http.Request) any{finishes("Looked.")}
	if st := h.run(t, Config{Service: llm.Anthropic}, "Look at the phone"); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	h.r.Close() // the old task's end is written off the caller's goroutine; Close waits for it
	infos, err := transcript.List(dir, time.Time{})
	if err != nil || len(infos) != 2 {
		t.Fatalf("transcripts: %d, %v", len(infos), err)
	}
	for _, in := range infos {
		if !in.Ended {
			t.Errorf("a transcript is still open: %+v", in)
		}
	}
}

// What a start restores: the newest transcript of each phone, if it has no
// end and the person started it.
func TestRestoreChoosesTheLastTaskOfEachPhone(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	mk := func(device, words, by string, age time.Duration, end string) string {
		tr, err := transcript.Create(dir, transcript.Header{Agent: operatorName, Device: device, Task: "t_" + words, Words: words, By: by,
			Created: now.Add(-age), Model: transcript.Model{Service: "anthropic", Name: "claude-opus-5-5"}})
		if err != nil {
			t.Fatal(err)
		}
		defer tr.Close()
		if end != "" {
			if err := tr.Append(transcript.Entry{Type: transcript.TypeEnd, End: end, At: now.Add(-age + time.Second)}); err != nil {
				t.Fatal(err)
			}
		}
		return tr.Path()
	}
	mk("a", "a old cut", "", 3*time.Hour, "")
	mk("a", "a new cut", "", time.Hour, "")
	mk("b", "b cut but ended after", "", 2*time.Hour, "")
	mk("b", "b ended", "", time.Hour, "done")
	mk("c", "c agent's", "claude-code", time.Hour, "")
	mk("c", "c person's, older", "", 2*time.Hour, "")
	mk("d", "d cut", "", 30*time.Minute, "")
	// Not Automan's own agent, or a phone it does not name.
	tr, err := transcript.Create(dir, transcript.Header{Agent: "other", Device: "e", Task: "t_e", Words: "e", Created: now})
	if err != nil {
		t.Fatal(err)
	}
	tr.Close()

	tasks := &fakeTasks{}
	r := New(Options{TranscriptDir: dir, Tasks: tasks})
	t.Cleanup(r.Close)
	got := map[string]string{}
	for _, d := range []string{"a", "b", "c", "d", "e"} {
		if st, ok := r.Status(d); ok {
			if st.End != Interrupted || !st.Continuable || st.TaskID != "t_"+st.Task {
				t.Errorf("%s: %+v", d, st)
			}
			got[d] = st.Task
		}
	}
	if fmt.Sprint(got) != "map[a:a new cut d:d cut]" {
		t.Errorf("restored %v", got)
	}
	// The gateway is told of these tasks, the last of each.
	if marked := tasks.marked(); fmt.Sprint(marked) != "[t_a new cut t_d cut]" && fmt.Sprint(marked) != "[t_d cut t_a new cut]" {
		t.Errorf("marked %v", marked)
	}
}

// fakeTasks is a gateway's answers about tasks.
type fakeTasks struct {
	live  map[string]bool
	fail  map[string]bool
	calls atomic.Int32
	ids   atomic.Pointer[[]string]
}

func (f *fakeTasks) HasTask(_ context.Context, id string) (bool, error) {
	f.calls.Add(1)
	if f.fail[id] {
		return false, errors.New("no history")
	}
	return f.live[id], nil
}

func (f *fakeTasks) MarkInterrupted(_ context.Context, ids []string) error {
	f.ids.Store(&ids)
	return nil
}

func (f *fakeTasks) marked() []string {
	if p := f.ids.Load(); p != nil {
		return *p
	}
	return nil
}

// The sweep deletes a transcript, with its pictures, when every task it ran
// as is gone from the gateway and it is older than a minute; it keeps the
// others: a task that lives, a task it cannot ask about, one just written,
// one Status holds, and, of those with no task, one that is open and not a day old.
func TestSweepDeletesTranscriptsOfGoneTasks(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-time.Hour)
	var held string
	write := func(device string, created time.Time, ended bool, tasks ...string) string {
		tr, err := transcript.Create(dir, transcript.Header{Agent: operatorName, Device: device, Task: first(tasks), Words: device, Created: created})
		if err != nil {
			t.Fatal(err)
		}
		defer tr.Close()
		for _, id := range tasks[min(1, len(tasks)):] {
			if err := tr.Append(transcript.Entry{Type: transcript.TypeTask, Task: id, At: created.Add(time.Second)}); err != nil {
				t.Fatal(err)
			}
		}
		// A picture of the person's, which goes with the transcript.
		if err := tr.Append(transcript.Entry{Type: transcript.TypeMessage, Kind: "task", ID: "m1", At: created.Add(2 * time.Second),
			Pictures: []llm.Image{{Data: []byte{1, 2, 3}, MIME: "image/png"}}}); err != nil {
			t.Fatal(err)
		}
		if ended {
			if err := tr.Append(transcript.Entry{Type: transcript.TypeEnd, End: "done", At: created.Add(3 * time.Second)}); err != nil {
				t.Fatal(err)
			}
		}
		return tr.Path()
	}
	gone := write("gone", old, true, "t_gone1", "t_gone2")
	alive := write("alive", old, true, "t_gone3", "t_alive")
	unknown := write("unknown", old, true, "t_fail")
	recent := write("recent", time.Now(), true, "t_gone4")
	held = write("held", old, false, "t_gone5") // the last task of a phone, cut off: Status holds it
	none := write("none", old, true)
	// With no task to ask the gateway about: a transcript ended, or open for
	// a day, goes unless Status holds it; the newest of a phone is held.
	staleHeld := write("dup", time.Now().Add(-2*time.Hour), false)
	stale := write("dup", time.Now().Add(-26*time.Hour), false)
	youngHeld := write("dup2", time.Now().Add(-time.Hour), false)
	young := write("dup2", time.Now().Add(-2*time.Hour), false)

	tasks := &fakeTasks{live: map[string]bool{"t_alive": true}, fail: map[string]bool{"t_fail": true}}
	r := New(Options{TranscriptDir: dir, Tasks: tasks})
	t.Cleanup(r.Close)
	// The start's own sweep runs on its own; a second one changes nothing.
	eventually(t, "the sweep at start", func() bool { _, err := os.Stat(gone); return os.IsNotExist(err) })
	r.sweep(context.Background())

	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	for name, path := range map[string]string{"alive": alive, "unknown": unknown, "recent": recent, "held": held,
		"staleHeld": staleHeld, "youngHeld": youngHeld, "young": young} {
		if !exists(path) {
			t.Errorf("%s was deleted", name)
		}
	}
	for name, path := range map[string]string{"none": none, "stale": stale} {
		if exists(path) {
			t.Errorf("%s was kept", name)
		}
	}
	if exists(strings.TrimSuffix(gone, ".jsonl") + ".files") {
		t.Error("the pictures of a deleted transcript stay")
	}
	if !exists(strings.TrimSuffix(alive, ".jsonl") + ".files") {
		t.Error("the pictures of a kept transcript went")
	}
	if _, ok := r.Status("held"); !ok {
		t.Error("Status lost the task it holds")
	}
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// The sweep stops when the Runner closes, and a Runner without a gateway to
// ask never deletes.
func TestSweepNeedsTheGateway(t *testing.T) {
	dir := t.TempDir()
	tr, err := transcript.Create(dir, transcript.Header{Agent: operatorName, Device: "d", Task: "t_1", Created: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	tr.Close()
	r := New(Options{TranscriptDir: dir})
	r.sweep(context.Background())
	r.Close()
	if _, err := os.Stat(tr.Path()); err != nil {
		t.Fatal(err)
	}
}

// cutContinue continues the restored task on h with text, and Automan closes
// while the model's request is in flight.
func cutContinue(t *testing.T, h *harness, text string) {
	t.Helper()
	closed := make(chan struct{})
	h.api.turns = []func(string, *http.Request) any{
		func(_ string, r *http.Request) any {
			go func() {
				h.r.Close()
				close(closed)
			}()
			<-r.Context().Done()
			return nil
		},
	}
	if err := h.r.Continue("pixel", text); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(15 * time.Second):
		t.Fatal("the Runner did not close")
	}
	h.g.Flush()
}

// A person's message sent before the agent exists gets an id the transcript
// does not have yet, after any number of restarts.
func TestRestartTwiceKeepsMessageIDsApart(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	cutOff(t, restartHarness(t, data, dir), Extra{})
	cutContinue(t, restartHarness(t, data, dir), "First words")
	cutContinue(t, restartHarness(t, data, dir), "Second words")

	h := restartHarness(t, data, dir)
	h.api.turns = []func(string, *http.Request) any{finishes("Added it.")}
	if err := h.r.Continue("pixel", "Third words"); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	req := h.api.requests()
	if len(req) != 1 {
		t.Fatalf("%d requests", len(req))
	}
	last := messagesOf(t, req[0])
	for _, w := range []string{"First words", "Second words", "Third words"} {
		if !strings.Contains(strings.Join(last, "\n"), w) {
			t.Errorf("%q is not in the conversation", w)
		}
	}
	info := onlyTranscript(t, dir)
	if _, err := transcript.Load(info.Path, nil); err != nil {
		t.Fatal(err)
	}
}

// A scheduled run nobody watched, cut off by a restart, comes back as
// Interrupted with its schedule as it started. Continue is the person's, so
// it makes the run theirs as it does in one process (TestScheduledContinue):
// the model is told, the phone unlocks for it, and its tools and prompt are
// those of the run as it started.
func TestScheduledRunCutOffByARestart(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	h1 := restartHarness(t, data, dir)
	cutOffBy(t, h1, func() error {
		return h1.r.StartScheduled(Config{Service: llm.Anthropic}, "pixel", "Check the price", Scheduled{Unattended: true, Condition: "it is under 10"})
	})
	if info := onlyTranscript(t, dir); info.Ended || !info.Header.Scheduled.On || !info.Header.Scheduled.Unattended || info.Header.Scheduled.Condition != "it is under 10" {
		t.Fatalf("transcript: %+v", info)
	}

	h2 := newHarnessWith(t, func(o *Options) { o.TranscriptDir = dir }, func(o *gateway.Options) {
		o.DataDir = data
		o.UnlockWindowPIN = func(context.Context, string, time.Duration) (string, error) { return demo.PIN, nil }
	})
	if err := h2.g.OpenUnlockWindow("pixel", time.Hour); err != nil {
		t.Fatal(err)
	}
	h2.dev.SetLocked(true)
	st, ok := h2.r.Status("pixel")
	if !ok || st.End != Interrupted || !st.Continuable || st.Scheduled == nil || !st.Scheduled.Unattended || st.Scheduled.Condition != "it is under 10" {
		t.Fatalf("status after the restart: %+v, %v", st, ok)
	}
	if on, err := h2.dev.Locked(context.Background()); !on || err != nil {
		t.Fatalf("the restart touched the phone: %v, %v", on, err)
	}

	h2.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t3", finishName, map[string]any{
				"outcome": "done", "summary": "The price is 12.", conditionMet: false}))
		},
	}
	if err := h2.r.Continue("pixel", "Go on"); err != nil {
		t.Fatal(err)
	}
	st = h2.wait(t)
	if st.End != Done || st.Met != nil || st.Scheduled == nil || st.Scheduled.Unattended || st.Scheduled.Condition != "" {
		t.Fatalf("status after Continue: %+v, scheduled %+v", st, st.Scheduled)
	}
	req := h2.api.requests()
	if len(req) != 1 {
		t.Fatalf("%d requests", len(req))
	}
	if sys := fmt.Sprint(req[0].body["system"]); !strings.Contains(sys, "This task was scheduled") || !strings.Contains(sys, "there is no phone_handoff") {
		t.Errorf("the system prompt is not the scheduled run's:\n%s", sys)
	}
	tools, _ := req[0].body["tools"].([]any)
	for _, tl := range tools {
		if tl, _ := tl.(map[string]any); tl["name"] == "phone_handoff" {
			t.Error("phone_handoff offered to a run that started unattended")
		}
	}
	last := messagesOf(t, req[0])
	if text := last[len(last)-1]; !strings.Contains(text, "The person has continued it") || !strings.Contains(text, "Go on") {
		t.Errorf("the continuing message:\n%s", text)
	}
	if on, _ := h2.dev.Locked(context.Background()); on {
		t.Error("still locked for the task the person continued")
	}
	if s := windowSteps(h2.task(t)); len(s) != 1 || !strings.HasPrefix(s[0], "Unlocked without asking (until ") {
		t.Errorf("steps once continued: %q", s)
	}
}

// Dismiss returns, and the status is gone, while the transcript's end is
// still being written; Close waits for the write.
func TestDismissDoesNotWaitForTheFile(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	cutOff(t, restartHarness(t, data, dir), Extra{})
	h := restartHarness(t, data, dir)

	release, entered := make(chan struct{}), make(chan struct{})
	real := endInterrupted
	endInterrupted = func(path string) {
		close(entered)
		<-release
		real(path)
	}
	t.Cleanup(func() { endInterrupted = real })

	done := make(chan struct{})
	go func() {
		h.r.Dismiss("pixel")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Dismiss waits for the transcript")
	}
	if _, ok := h.r.Status("pixel"); ok {
		t.Error("dismissed, and still there")
	}
	<-entered
	if info := onlyTranscript(t, dir); info.Ended {
		t.Fatalf("the end was written before it was let go: %+v", info)
	}

	closed := make(chan struct{})
	go func() {
		h.r.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close did not wait for the transcript")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return")
	}
	if info := onlyTranscript(t, dir); !info.Ended || info.End != string(Interrupted) {
		t.Fatalf("transcript: %+v", info)
	}
}

// A Continue that fails ends the transcript with its error; dismissing the
// task afterwards adds no second end.
func TestDismissAfterAFailedContinueAddsNoEnd(t *testing.T) {
	data, dir := t.TempDir(), t.TempDir()
	cutOff(t, restartHarness(t, data, dir), Extra{})
	// A line the harness cannot read back, after the last good one.
	f, err := os.OpenFile(onlyTranscript(t, dir).Path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"type":"message","kind":"weird","id":"m99","at":"2026-12-01T09:00:00Z"}` + "\n")
	f.Close()

	h := restartHarness(t, data, dir)
	if err := h.r.Continue("pixel", "Go on"); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != Error {
		t.Fatalf("status: %+v", st)
	}
	h.r.Dismiss("pixel")
	h.r.Close()
	ends := 0
	for _, l := range transcriptLines(t, dir) {
		if l["type"] == transcript.TypeEnd {
			ends++
			if l["end"] != string(Error) {
				t.Errorf("end %v", l)
			}
		}
	}
	if ends != 1 {
		t.Fatalf("%d ends", ends)
	}
}

// A task that ended stays on its phone, Continuable, until another starts
// there; the new one takes its place and Continue carries on the new one.
func TestStartReplacesTheEndedTask(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{finishes("Looked.")}
	first := h.run(t, Config{Service: llm.Anthropic}, "First errand")
	if !first.Continuable {
		t.Fatalf("an ended task is not Continuable: %+v", first)
	}
	second := h.run(t, Config{Service: llm.Anthropic}, "Second errand")
	if second.ID == first.ID || second.Task != "Second errand" {
		t.Fatalf("the ended task stays: %+v", second)
	}
	h.api.turns = []func(string, *http.Request) any{finishes("Again.")}
	before := len(h.api.requests())
	if err := h.r.Continue("pixel", "More"); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	reqs := h.api.requests()
	if len(reqs) != before+1 {
		t.Fatalf("%d requests after Continue, had %d", len(reqs), before)
	}
	if raw := reqs[before].raw; !strings.Contains(raw, "Second errand") || strings.Contains(raw, "First errand") {
		t.Errorf("Continue carried on another conversation:\n%s", raw)
	}
}

// A transcript whose header names no phone is not a phone's task: restore
// holds nothing for it.
func TestRestoreSkipsATranscriptWithNoDevice(t *testing.T) {
	dir := t.TempDir()
	tr, err := transcript.Create(dir, transcript.Header{Agent: operatorName, Task: "t_x", Words: "no phone", Created: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	tr.Close()
	tasks := &fakeTasks{}
	r := New(Options{TranscriptDir: dir, Tasks: tasks})
	t.Cleanup(r.Close)
	if st, ok := r.Status(""); ok {
		t.Errorf("restored %+v", st)
	}
	if marked := tasks.marked(); len(marked) != 0 {
		t.Errorf("marked %v", marked)
	}
}

// A row of a job keeps its transcript by its gateway tasks, as any task's: a
// live task keeps it, a gone one lets it go, whatever its job file says.
func TestSweepKeepsARowsTranscriptByItsTasks(t *testing.T) {
	dir, jobs := t.TempDir(), t.TempDir()
	old := time.Now().Add(-time.Hour)
	job := sampleJob(newJobID(), JobDone, old, "t_alive", "t_gone")
	if err := (jobStore{jobs}).save(job); err != nil {
		t.Fatal(err)
	}
	write := func(row int, task string) string {
		tr, err := transcript.Create(dir, transcript.Header{Agent: operatorName, Device: "pixel", Task: task, Words: "row",
			Created: old, Job: job.ID, Row: row})
		if err != nil {
			t.Fatal(err)
		}
		defer tr.Close()
		if err := tr.Append(transcript.Entry{Type: transcript.TypeEnd, End: "done", At: old.Add(time.Second)}); err != nil {
			t.Fatal(err)
		}
		return tr.Path()
	}
	alive, gone := write(1, "t_alive"), write(2, "t_gone")
	tasks := &fakeTasks{live: map[string]bool{"t_alive": true}}
	r := New(Options{TranscriptDir: dir, JobsDir: jobs, Tasks: tasks})
	t.Cleanup(r.Close)
	eventually(t, "the sweep at start", func() bool { _, err := os.Stat(gone); return os.IsNotExist(err) })
	if _, err := os.Stat(alive); err != nil {
		t.Errorf("a row whose task lives lost its transcript: %v", err)
	}
	if _, ok := r.Job(job.ID); !ok {
		t.Error("the sweep of transcripts took the job")
	}
}
