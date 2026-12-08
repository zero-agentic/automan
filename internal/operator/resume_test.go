package operator

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/harness/session"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/gateway"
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
		return noID(h.r.Start(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Add my usual lunch to the cart", Extra: x}))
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

// An Automan that closed while a task ran: the next one ends the cut stretch
// as Interrupted, in the transcript and as the gateway's outcome, and Continue
// goes on with the whole conversation, in the same transcript.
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
	if info.Ended || info.Header.Ref == "" {
		t.Fatalf("a closed Runner wrote an end: %+v", info)
	}
	first := info.Header.Ref

	h2 := restartHarness(t, data, dir)
	if info := onlyTranscript(t, dir); !info.Ended || info.End != string(runtime.Interrupted) {
		t.Fatalf("the restart did not end the stretch: %+v", info)
	}
	st, ok := h2.conv(t, "pixel")
	if !ok || st.End != runtime.Interrupted || !st.Continuable || st.Running() {
		t.Fatalf("status after the restart: %+v, %v", st, ok)
	}
	if st.TaskID != first || st.ID != info.Header.ID || st.Task != "Add my usual lunch to the cart" || st.Device != "pixel" ||
		st.Config.Model != "claude-opus-5-5" || !st.Priced || st.Cost <= 0 || st.Tokens == 0 || st.Steps != 2 || st.Started.IsZero() ||
		st.Ended.IsZero() || len(st.Stretches) != 1 || st.Stretches[0].Steps != 2 {
		t.Fatalf("status: %+v", st)
	}
	tasks, err := h2.g.History(ctx, gateway.HistoryQuery{})
	if err != nil || len(tasks) != 1 || tasks[0].ID != first || tasks[0].Outcome != gateway.OutcomeInterrupted {
		t.Fatalf("history: %+v, %v", tasks, err)
	}

	h2.api.turns = []func(string, *http.Request) any{finishes("Added it.")}
	if err := h2.r.Continue(st.ID, "Go on, please", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	st = h2.wait(t)
	if st.End != runtime.Done || st.Summary != "Added it." || st.Continues != 1 || st.TaskID != first || len(st.Stretches) != 2 ||
		st.Stretches[1].Opening != "Go on, please" || st.Stretches[1].End != runtime.Done {
		t.Fatalf("status after Continue: %+v", st)
	}
	// The gateway took the task back from its history: one row, done.
	h2.g.Flush()
	if tasks, err := h2.g.History(ctx, gateway.HistoryQuery{}); err != nil || len(tasks) != 1 || tasks[0].ID != first || tasks[0].Outcome != gateway.OutcomeDone {
		t.Fatalf("history after Continue: %+v, %v", tasks, err)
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

	// One transcript, of one task, with a stretch for the continue, ended.
	info = onlyTranscript(t, dir)
	if !info.Ended || info.End != string(runtime.Done) || info.Header.Ref != first {
		t.Fatalf("transcript after Continue: %+v", info)
	}
	stretches := 0
	for _, l := range transcriptLines(t, dir) {
		if l["type"] == session.TypeStretch {
			stretches++
		}
	}
	if stretches != 1 {
		t.Errorf("%d stretch entries", stretches)
	}
	// Another start finds nothing running, and the conversation as it ended.
	h3 := restartHarness(t, data, dir)
	if st, ok := h3.conv(t, "pixel"); !ok || st.Running() || st.End != runtime.Done || len(st.Stretches) != 2 {
		t.Errorf("after another restart: %+v, %v", st, ok)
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
			st, ok := h.conv(t, "pixel")
			if !ok || st.End != runtime.Interrupted || !st.Continuable {
				t.Fatalf("status: %+v, %v", st, ok)
			}
			h.api.turns = []func(string, *http.Request) any{finishes("Added it.")}
			if err := h.r.Continue(st.ID, "Go on", nil, Extra{}); err != nil {
				t.Fatal(err)
			}
			if st := h.wait(t); st.End != runtime.Done {
				t.Fatalf("status: %+v", st)
			}
			got := messagesOf(t, h.api.requests()[0])
			if len(got) != tc.msgs || !strings.Contains(got[0], "Add my usual lunch to the cart") ||
				!strings.Contains(got[len(got)-1], "The task had ended") || !strings.Contains(got[len(got)-1], "Go on") {
				t.Fatalf("request of %d messages, want %d, the last the continuing one:\n%s", len(got), tc.msgs, h.api.requests()[0].raw)
			}
			// The file reads whole again: every line parses, and it ends.
			transcriptLines(t, dir)
			if info := onlyTranscript(t, dir); !info.Ended || info.End != string(runtime.Done) {
				t.Fatalf("transcript: %+v", info)
			}
		})
	}
}

// A start ends every stretch a restart cut off, whoever started it, and each
// conversation opens: one of the person's or an agent's can be continued, a
// row of a batch job cannot. The gateway hears of each task.
func TestRestoreEndsEveryCutStretch(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	mk := func(device, words, by, job string, age time.Duration, end string) string {
		tr, err := session.Create(dir, session.Header{Agent: operatorName, Ref: "t_" + words, Words: words, By: by, Meta: meta{Device: device, Job: job}.raw(),
			Created: now.Add(-age), Model: session.Model{Provider: "anthropic", ID: "claude-opus-5-5"}})
		if err != nil {
			t.Fatal(err)
		}
		defer tr.Close()
		if end != "" {
			if err := tr.Append(session.Entry{Type: session.TypeEnd, End: end, At: now.Add(-age + time.Second)}); err != nil {
				t.Fatal(err)
			}
		}
		return tr.Header().ID
	}
	ids := map[string]string{
		"old cut":  mk("a", "old cut", "", "", 3*time.Hour, ""),
		"new cut":  mk("a", "new cut", "", "", time.Hour, ""),
		"ended":    mk("b", "ended", "", "", time.Hour, "done"),
		"agent's":  mk("c", "agent's", "claude-code", "", time.Hour, ""),
		"a row's":  mk("d", "a row's", "", "j1", time.Hour, ""),
		"no phone": mk("", "no phone", "", "", time.Hour, ""),
	}

	tasks := &fakeTasks{live: map[string]bool{}}
	for words := range ids {
		tasks.live["t_"+words] = true
	}
	r := New(Options{TranscriptDir: dir, Tasks: tasks})
	t.Cleanup(r.Close)
	for words, id := range ids {
		r.Open(id)
		var st Status
		eventually(t, words+" opens", func() bool { var ok bool; st, ok = r.Conversation(id); return ok })
		want := runtime.Interrupted
		switch words {
		case "ended":
			want = runtime.Done
		case "no phone":
			want = runtime.Interrupted // no end of its own: it is not a phone's
		}
		if st.End != want || st.Running() || st.Continuable != (words != "a row's" && words != "no phone") {
			t.Errorf("%s: %+v", words, st)
		}
	}
	if marked := tasks.marked(); len(marked) != 4 || slices.Contains(marked, "t_ended") || slices.Contains(marked, "t_no phone") {
		t.Errorf("marked %v", marked)
	}
	if id, _ := r.Latest("a"); id != ids["new cut"] {
		t.Errorf("latest of a: %s", id)
	}
	if _, ok := r.Latest("d"); ok {
		t.Error("a row is a phone's latest conversation")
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

// The sweep deletes a transcript, with its pictures, when its task is gone
// from the gateway and it is older than a minute; it keeps the others: a task
// that lives, a task it cannot ask about, one just written, and, of those with
// no task, one that is open and not a day old.
func TestSweepDeletesTranscriptsOfGoneTasks(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-time.Hour)
	write := func(device string, created time.Time, ended bool, task string) string {
		tr, err := session.Create(dir, session.Header{Agent: operatorName, Ref: task, Words: device, Created: created, Meta: meta{Device: device}.raw()})
		if err != nil {
			t.Fatal(err)
		}
		defer tr.Close()
		// A picture of the person's, which goes with the transcript.
		if err := tr.Append(session.Entry{Type: session.TypeMessage, Kind: "task", ID: "m1", At: created.Add(2 * time.Second),
			Pictures: []ai.ImageContent{{Data: []byte{1, 2, 3}, MimeType: "image/png"}}}); err != nil {
			t.Fatal(err)
		}
		if ended {
			if err := tr.Append(session.Entry{Type: session.TypeEnd, End: "done", At: created.Add(3 * time.Second)}); err != nil {
				t.Fatal(err)
			}
		}
		return tr.Path()
	}
	gone := write("gone", old, true, "t_gone1")
	alive := write("alive", old, true, "t_alive")
	unknown := write("unknown", old, true, "t_fail")
	recent := write("recent", time.Now(), true, "t_gone4")
	// With no task, as one that ended before it reached the phone, or open
	// with no phone, which no start ends: one of more than a day goes.
	none := write("none", old, true, "")
	noneOld := write("none", time.Now().Add(-26*time.Hour), true, "")
	stale := write("", time.Now().Add(-26*time.Hour), false, "")
	young := write("", time.Now().Add(-2*time.Hour), false, "")

	tasks := &fakeTasks{live: map[string]bool{"t_alive": true}, fail: map[string]bool{"t_fail": true}}
	r := New(Options{TranscriptDir: dir, Tasks: tasks})
	t.Cleanup(r.Close)
	// The start's own sweep runs on its own; a second one changes nothing.
	eventually(t, "the sweep at start", func() bool { _, err := os.Stat(gone); return os.IsNotExist(err) })
	r.sweep(context.Background())

	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	for name, path := range map[string]string{"alive": alive, "unknown": unknown, "recent": recent, "none": none, "young": young} {
		if !exists(path) {
			t.Errorf("%s was deleted", name)
		}
	}
	for name, path := range map[string]string{"none old": noneOld, "stale": stale} {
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
}

// The sweep lets go of a conversation the Runner holds once its task is gone,
// and deletes its transcript.
func TestSweepLetsGoOfAHeldConversation(t *testing.T) {
	dir := t.TempDir()
	tr, err := session.Create(dir, session.Header{Agent: operatorName, Ref: "t_gone", Created: time.Now().Add(-time.Hour), Meta: meta{Device: "d"}.raw()})
	if err != nil {
		t.Fatal(err)
	}
	tr.Append(session.Entry{Type: session.TypeEnd, End: "done", At: time.Now().Add(-time.Hour)})
	tr.Close()
	r := New(Options{TranscriptDir: dir})
	t.Cleanup(r.Close)
	id := tr.Header().ID
	r.Open(id)
	eventually(t, "the conversation opens", func() bool { _, ok := r.Conversation(id); return ok })
	r.opt.Tasks = &fakeTasks{}
	r.sweep(context.Background())
	if _, err := os.Stat(tr.Path()); !os.IsNotExist(err) {
		t.Errorf("the transcript stays: %v", err)
	}
	if _, ok := r.Conversation(id); ok {
		t.Error("the conversation is still held")
	}
	if _, ok := r.Latest("d"); ok {
		t.Error("the conversation is still listed")
	}
}

// The sweep stops when the Runner closes, and a Runner without a gateway to
// ask never deletes.
func TestSweepNeedsTheGateway(t *testing.T) {
	dir := t.TempDir()
	tr, err := session.Create(dir, session.Header{Agent: operatorName, Ref: "t_1", Created: time.Now().Add(-time.Hour), Meta: meta{Device: "d"}.raw()})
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
	if err := h.r.Continue(convID(t, h.r, "pixel"), text, nil, Extra{}); err != nil {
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
	if err := h.r.Continue(convID(t, h.r, "pixel"), "Third words", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != runtime.Done {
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
	if _, err := session.Load(info.Path, nil); err != nil {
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
		return noID(h1.r.StartScheduled(Config{Provider: providers.Anthropic}, Request{Device: "pixel", Task: "Check the price"}, Scheduled{Unattended: true, Condition: "it is under 10"}))
	})
	if info := onlyTranscript(t, dir); info.Ended || !metaOf(info.Header).Scheduled.On || !metaOf(info.Header).Scheduled.Unattended || metaOf(info.Header).Scheduled.Condition != "it is under 10" {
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
	st, ok := h2.conv(t, "pixel")
	if !ok || st.End != runtime.Interrupted || !st.Continuable || st.Scheduled == nil || !st.Scheduled.Unattended || st.Scheduled.Condition != "it is under 10" {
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
	if err := h2.r.Continue(convID(t, h2.r, "pixel"), "Go on", nil, Extra{}); err != nil {
		t.Fatal(err)
	}
	st = h2.wait(t)
	if st.End != runtime.Done || st.Met != nil || st.Scheduled == nil || st.Scheduled.Unattended || st.Scheduled.Condition != "" {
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

// A transcript whose header names no phone is not a phone's conversation: a
// start leaves it as it is.
func TestRestoreSkipsATranscriptWithNoDevice(t *testing.T) {
	dir := t.TempDir()
	tr, err := session.Create(dir, session.Header{Agent: operatorName, Ref: "t_x", Words: "no phone", Created: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	tr.Close()
	tasks := &fakeTasks{}
	r := New(Options{TranscriptDir: dir, Tasks: tasks})
	t.Cleanup(r.Close)
	if id, ok := r.Latest(""); ok {
		t.Errorf("restored %s", id)
	}
	if marked := tasks.marked(); len(marked) != 0 {
		t.Errorf("marked %v", marked)
	}
	if info := onlyTranscript(t, dir); info.Ended {
		t.Errorf("ended: %+v", info)
	}
}

// A row of a job keeps its transcript by its gateway tasks, as any task's: a
// live task keeps it, a gone one lets it go, whatever its job file says.
func TestSweepKeepsARowsTranscriptByItsTasks(t *testing.T) {
	dir, jobs := t.TempDir(), t.TempDir()
	old := time.Now().Add(-time.Hour)
	job := sampleJob(newJobID(), JobDone, old, "t_alive", "t_gone")
	if err := (jobStore{jobs}).save(job, true); err != nil {
		t.Fatal(err)
	}
	write := func(row int, task string) string {
		tr, err := session.Create(dir, session.Header{Agent: operatorName, Ref: task, Words: "row",
			Created: old, Meta: meta{Device: "pixel", Job: job.ID, Row: row}.raw()})
		if err != nil {
			t.Fatal(err)
		}
		defer tr.Close()
		if err := tr.Append(session.Entry{Type: session.TypeEnd, End: "done", At: old.Add(time.Second)}); err != nil {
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
