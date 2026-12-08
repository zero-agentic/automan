package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zero-agentic/automan/harness/agent"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/extensions"
	"github.com/zero-agentic/automan/harness/session"
)

func TestRunToTheEnd(t *testing.T) {
	m := newModel(call("c1", "note"), call("c2", "finish"))
	f := &fake{ref: "r1"}
	s := start(t, options(t, m), f)
	st := ended(t, s)
	if st.End != Done || st.Summary != "finished" || st.Ref != "r1" || !st.Continuable {
		t.Fatalf("status = %+v", st)
	}
	if st.Steps != 2 || st.Tokens != 20 || len(st.Stretches) != 1 || st.Stretches[0].Steps != 2 || st.Stretches[0].End != Done {
		t.Fatalf("counts = %d steps, %d tokens, stretches %+v", st.Steps, st.Tokens, st.Stretches)
	}
	if f.ended != 1 || len(f.starts) != 1 || !f.starts[0].First || !f.starts[0].Fresh {
		t.Fatalf("hooks: ended %d, starts %+v", f.ended, f.starts)
	}
	if got := texts(m.sent()[0].Messages); !slices.Equal(got, []string{"Begin."}) {
		t.Fatalf("first request = %q", got)
	}
	b, err := session.Peek(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != "c1" || b.Agent != "helper" || b.Ref != "r1" || b.Words != "Do it." || string(b.Meta) != `{"app":true}` ||
		!b.Ended || b.End != "done" || b.Summary != "finished" {
		t.Fatalf("file = %+v", b)
	}
	// Filed hears of the file as it is made and as it ends.
	if len(f.briefs) != 2 || f.briefs[0].Ended || !f.briefs[1].Ended || f.briefs[1].End != "done" {
		t.Fatalf("briefs = %+v", f.briefs)
	}
}

// redactor masks a word in the file, and records what it saw of a turn's
// results as the turn was written.
type redactor struct {
	mu      sync.Mutex
	results [][]string
}

func (r *redactor) Entry(e session.Entry, m agent.Message, results map[string]agent.AgentToolResult) session.Entry {
	if m.Kind == agent.KindAssistant {
		var ids []string
		for id := range results {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		r.mu.Lock()
		r.results = append(r.results, ids)
		r.mu.Unlock()
	}
	e.Text = strings.ReplaceAll(e.Text, "secret", "***")
	return e
}

func (r *redactor) Text(s string) string { return strings.ReplaceAll(s, "secret", "***") }

func TestRedact(t *testing.T) {
	m := newModel(call("c1", "note"), call("c2", "finish"))
	f := &fake{ref: "r1", open: "the secret is out"}
	h := f.hooks()
	red := &redactor{}
	h.Redact = red
	stretch := h.Stretch
	h.Stretch = func(ctx context.Context, st StretchStart) (StretchHooks, error) {
		sh, err := stretch(ctx, st)
		sh.End = func(context.Context, End, string, *agent.End) (End, string) { return Failed, "a secret" }
		return sh, err
	}
	s := New(t.Context(), options(t, m), request(), h, app{})
	s.Start()
	if st := ended(t, s); st.Summary != "a secret" {
		t.Fatalf("status summary = %q", st.Summary)
	}
	// A turn is written once its calls have their results.
	if want := [][]string{{"c1"}, {"c1", "c2"}}; !slices.EqualFunc(red.results, want, slices.Equal) {
		t.Fatalf("results as each turn was written = %v, want %v", red.results, want)
	}
	l, err := session.Load(s.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Snapshot.Messages[0].Text(); got != "the *** is out" {
		t.Fatalf("first message in the file = %q", got)
	}
	if b, _ := session.Peek(s.Path()); b.Summary != "a ***" {
		t.Fatalf("summary in the file = %q", b.Summary)
	}
}

func TestSteer(t *testing.T) {
	release := make(chan struct{})
	m := newModel(after(release, call("c1", "note")), say("ok"), call("c2", "finish"))
	f := &fake{ref: "r1"}
	o := options(t, m)
	var s *AgentSession[app]
	var mu sync.Mutex
	var checked int
	var done bool
	// Each message is in the file when the status shows it.
	o.Notify = func() {
		mu.Lock()
		defer mu.Unlock()
		if done || s.Path() == "" {
			return
		}
		st := s.Status()
		ol, err := session.ReadOutline(s.Path(), asIs)
		if err != nil {
			t.Error(err)
			return
		}
		for _, p := range append(st.Steering, st.FollowUp...) {
			if !slices.ContainsFunc(ol.Pending, func(q agent.Message) bool { return q.ID == p.ID && q.Text() == p.Text }) {
				t.Errorf("%s %q shows before it is in the file", p.ID, p.Text)
			}
		}
		checked++
	}
	s = f.conversation(t.Context(), o, request(), f.hooks())
	s.Start()
	eventually(t, func() bool { return len(m.sent()) == 1 })
	if _, err := s.Steer(Message{Text: "  "}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty steer: %v", err)
	}
	a, err := s.Steer(Message{Text: " first ", Quotes: []string{" quoted ", " "}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Text != "first" || !slices.Equal(a.Quotes, []string{"quoted"}) {
		t.Fatalf("message = %+v", a)
	}
	s.Steer(Message{From: "agent", Text: "second"})
	s.FollowUp(Message{Text: "when done"})
	if st := s.Status(); len(st.Steering) != 2 || len(st.FollowUp) != 1 {
		t.Fatalf("queued = %+v, %+v", st.Steering, st.FollowUp)
	}
	close(release)
	st := ended(t, s)
	if len(st.Steering)+len(st.FollowUp)+len(st.Returned) != 0 {
		t.Fatalf("queued after the run = %+v", st)
	}
	// Both steered messages go at once with the results; the follow-up when
	// the agent would stop.
	sent := m.sent()
	if got := texts(sent[1].Messages); !strings.Contains(got[len(got)-1], "first\n\nsecond") {
		t.Fatalf("second request = %q", got)
	}
	if got := texts(sent[2].Messages); got[len(got)-1] != "when done" {
		t.Fatalf("third request = %q", got)
	}
	if _, err := s.Steer(Message{Text: "late"}); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("steer after the end: %v", err)
	}
	mu.Lock()
	done = true
	n := checked
	mu.Unlock()
	if n == 0 {
		t.Fatal("Notify never checked")
	}
}

// ClearQueue takes what it is asked for back into the person's box, and
// leaves the rest queued in order.
func TestClearQueue(t *testing.T) {
	release := make(chan struct{})
	png := ai.ImageContent{Data: []byte("png"), MimeType: "image/png"}
	m := newModel(after(release, call("c1", "note")), call("c2", "finish"))
	s := start(t, options(t, m), &fake{ref: "r1"})
	eventually(t, func() bool { return len(m.sent()) == 1 })
	s.Steer(Message{Text: "mine", Images: []ai.ImageContent{png}})
	s.Steer(Message{From: "agent", Text: "theirs"})
	s.FollowUp(Message{Text: "later"})
	steering, followUp := s.ClearQueue(func(m Message) bool { return m.From == "" })
	if len(steering) != 1 || steering[0].Text != "mine" || len(steering[0].Images) != 1 || len(followUp) != 1 || followUp[0].Text != "later" {
		t.Fatalf("taken %+v, %+v", steering, followUp)
	}
	if st := s.Status(); len(st.Steering) != 1 || st.Steering[0].Text != "theirs" || len(st.FollowUp) != 0 {
		t.Fatalf("left %+v, %+v", st.Steering, st.FollowUp)
	}
	close(release)
	ended(t, s)
	got := texts(m.sent()[1].Messages)
	if last := got[len(got)-1]; last != "theirs" {
		t.Fatalf("second request = %q", got)
	}
	if ol, err := session.ReadOutline(s.Path(), asIs); err != nil || len(ol.Pending)+len(ol.Returned) != 0 {
		t.Fatalf("outline pending %+v returned %+v, %v", ol.Pending, ol.Returned, err)
	}
}

// A stopped stretch gives the person's queued messages back, with their
// pictures, through a restore too, and drops the others; nothing is sent.
func TestStopReturns(t *testing.T) {
	never := make(chan struct{})
	png := ai.ImageContent{Data: []byte("png"), MimeType: "image/png"}
	m := newModel(after(never, say("")))
	o := options(t, m)
	s := start(t, o, &fake{ref: "r1"})
	eventually(t, func() bool { return len(m.sent()) == 1 })
	s.Steer(Message{Text: "mine", Images: []ai.ImageContent{png}})
	s.FollowUp(Message{From: "agent", Text: "theirs"})
	s.Stop()
	st := ended(t, s)
	if st.End != Stopped || len(st.Returned) != 1 || st.Returned[0].Text != "mine" || len(st.Steering)+len(st.FollowUp) != 0 {
		t.Fatalf("status = %+v", st)
	}
	if len(m.sent()) != 1 {
		t.Fatalf("%d requests", len(m.sent()))
	}
	r, err := Restore(t.Context(), o, s.Path(), func(session.Outline, *Status[app]) (Hooks[app], error) { return Hooks[app]{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	back := r.Status().Returned
	if len(back) != 1 || back[0].Text != "mine" || len(back[0].Images) != 1 || string(back[0].Images[0].Data) != "png" {
		t.Fatalf("returned after the restore = %+v", back)
	}
	taken, err := r.TakeReturned()
	if err != nil || len(taken) != 1 || len(r.Status().Returned) != 0 {
		t.Fatalf("taken %+v, %v", taken, err)
	}
	if ol, err := session.ReadOutline(s.Path(), asIs); err != nil || len(ol.Returned) != 0 {
		t.Fatalf("returned in the file after taking: %+v, %v", ol.Returned, err)
	}
}

// Messages queued after the run's last poll start another run in the same
// stretch.
func TestQueuedAtTheEndRunsAgain(t *testing.T) {
	var s *AgentSession[app]
	m := newModel(call("c1", "finish"), call("c2", "finish"))
	f := &fake{ref: "r1"}
	f.extra = []Extension{{Path: "late", Extension: func(api *extensions.API) {
		api.OnToolResult(func(extensions.Context, extensions.ToolResultEvent) (*extensions.ToolResultEventResult, error) {
			if len(m.sent()) == 1 {
				s.FollowUp(Message{Text: "one more thing"})
			}
			return nil, nil
		})
	}}}
	s = start(t, options(t, m), f)
	st := ended(t, s)
	if st.End != Done || len(m.sent()) != 2 || len(st.Stretches) != 1 {
		t.Fatalf("status = %+v after %d requests", st, len(m.sent()))
	}
	if got := texts(m.sent()[1].Messages); got[len(got)-1] != "one more thing" {
		t.Fatalf("second request = %q", got)
	}
}

// agent_before_settle's continue makes another run with its entries.
func TestBeforeSettleContinues(t *testing.T) {
	m := newModel(say("done?"), call("c1", "finish"))
	f := &fake{ref: "r1"}
	asked := false
	f.extra = []Extension{{Path: "settle", Extension: func(api *extensions.API) {
		api.OnAgentBeforeSettle(func(extensions.Context, extensions.AgentBeforeSettleEvent) (*extensions.BoundaryResult, error) {
			if asked {
				return nil, nil
			}
			asked = true
			goOn := true
			return &extensions.BoundaryResult{Continue: &goOn, Entries: []extensions.SessionBoundaryDraft{extensions.CustomMessageEntryDraft{
				CustomMessage: extensions.CustomMessage{CustomType: "note", Content: []ai.Content{ai.TextContent{Text: "finish it"}}}}}}, nil
		})
	}}}
	s := start(t, options(t, m), f)
	st := ended(t, s)
	if st.End != Done || len(m.sent()) != 2 {
		t.Fatalf("status = %+v after %d requests", st, len(m.sent()))
	}
	if got := texts(m.sent()[1].Messages); got[len(got)-1] != "finish it" {
		t.Fatalf("second request = %q", got)
	}
}

// A message the extensions' message_end handler replaces is the one the
// conversation keeps.
func TestMessageEndReplacement(t *testing.T) {
	m := newModel(say("raw"))
	f := &fake{ref: "r1"}
	f.extra = []Extension{{Path: "replace", Extension: func(api *extensions.API) {
		api.OnMessageEnd(func(_ extensions.Context, e extensions.MessageEndEvent) (*extensions.MessageEndEventResult, error) {
			r := e.Message
			r.Message = ai.AssistantMessage{Content: []ai.Content{ai.TextContent{Text: "replaced"}}, StopReason: ai.StopReasonStop}
			return &extensions.MessageEndEventResult{Message: &r}, nil
		})
	}}}
	s := start(t, options(t, m), f)
	ended(t, s)
	l, err := session.Load(s.Path(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Snapshot.Messages[len(l.Snapshot.Messages)-1].Text(); got != "replaced" {
		t.Fatalf("answer in the file = %q", got)
	}
}

func TestContinue(t *testing.T) {
	m := newModel(call("c1", "finish"), call("c2", "finish"))
	f := &fake{ref: "r1"}
	s := start(t, options(t, m), f)
	ended(t, s)
	if err := s.Continue(Message{Text: "  "}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty continue: %v", err)
	}
	if err := s.Continue(Message{From: "agent", Text: "more"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Continue(Message{Text: "again"}); !errors.Is(err, ErrBusy) {
		t.Fatalf("continue while it runs: %v", err)
	}
	st := ended(t, s)
	if st.Continues != 1 || len(st.Stretches) != 2 || st.Stretches[1].By != "agent" || st.Stretches[1].Opening != "more" ||
		st.Stretches[1].Steps != 1 || st.Steps != 2 {
		t.Fatalf("status = %+v", st)
	}
	if len(f.starts) != 2 || f.starts[1].First || f.starts[1].Fresh || f.starts[1].By != "agent" {
		t.Fatalf("starts = %+v", f.starts)
	}
	// The model goes on from the conversation so far.
	got := texts(m.sent()[1].Messages)
	if len(got) < 2 || got[0] != "Begin." || !strings.Contains(got[len(got)-1], "Go on.") || !strings.Contains(got[len(got)-1], "more") {
		t.Fatalf("second request = %q", got)
	}
	ol, err := session.ReadOutline(s.Path(), asIs)
	if err != nil {
		t.Fatal(err)
	}
	if len(ol.Stretches) != 2 || ol.Stretches[1].By != "agent" || ol.Stretches[1].End != "done" {
		t.Fatalf("outline = %+v", ol.Stretches)
	}
}

func TestCannotContinue(t *testing.T) {
	for _, tc := range []struct {
		name string
		ref  string
		once bool
	}{{"unreached", "", false}, {"once", "r1", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{ref: tc.ref}
			r := request()
			r.Once = tc.once
			s := New(t.Context(), options(t, newModel(call("c1", "finish"))), r, f.hooks(), app{})
			s.Start()
			if st := ended(t, s); st.Continuable {
				t.Fatal("continuable")
			}
			if err := s.Continue(Message{Text: "more"}); !errors.Is(err, ErrCannotContinue) {
				t.Fatalf("continue: %v", err)
			}
		})
	}
}

func TestStop(t *testing.T) {
	never := make(chan struct{})
	f := &fake{ref: "r1"}
	m := newModel(after(never, say("")))
	s := start(t, options(t, m), f)
	eventually(t, func() bool { return len(m.sent()) == 1 })
	s.Stop()
	if st := ended(t, s); st.End != Stopped {
		t.Fatalf("end = %q", st.End)
	}
	if b, _ := session.Peek(s.Path()); !b.Ended || b.End != "stopped" {
		t.Fatalf("file = %+v", b)
	}
}

func TestClosing(t *testing.T) {
	never := make(chan struct{})
	f := &fake{ref: "r1"}
	m := newModel(after(never, say("")))
	ctx, cancel := context.WithCancel(t.Context())
	s := New(ctx, options(t, m), request(), f.hooks(), app{})
	s.Start()
	eventually(t, func() bool { return len(m.sent()) == 1 })
	cancel()
	if st := ended(t, s); st.End != Stopped {
		t.Fatalf("end = %q", st.End)
	}
	// Cut off, not stopped: the file has no end.
	if b, _ := session.Peek(s.Path()); b.Ended {
		t.Fatalf("file = %+v", b)
	}
	if err := s.Continue(Message{Text: "more"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("continue after closing: %v", err)
	}
}

func TestNoKey(t *testing.T) {
	for _, once := range []bool{false, true} {
		o := options(t, newModel())
		o.Key = func(context.Context, ai.Model) (string, error) { return "", ErrNoKey }
		r := request()
		r.Once = once
		f := &fake{ref: "r1"}
		s := f.conversation(t.Context(), o, r, f.hooks())
		s.Start()
		if st := ended(t, s); st.End != NoKey || st.Ref != "" {
			t.Fatalf("status = %+v", st)
		}
		// One that never reached anything keeps a file to be listed, unless
		// it runs once.
		if once {
			if s.Path() != "" {
				t.Fatalf("once: file %s", s.Path())
			}
			continue
		}
		b, err := session.Peek(s.Path())
		if err != nil {
			t.Fatal(err)
		}
		if b.Ref != "" || !b.Ended || b.End != "no_key" {
			t.Fatalf("file = %+v", b)
		}
	}
}

func TestSetModel(t *testing.T) {
	release := make(chan struct{})
	m := newModel(after(release, call("c1", "note")), call("c2", "finish"))
	o := options(t, m)
	var asked []string
	o.Key = func(_ context.Context, m ai.Model) (string, error) {
		asked = append(asked, m.ID)
		return "key-" + m.ID, nil
	}
	s := start(t, o, &fake{ref: "r1"})
	eventually(t, func() bool { return len(m.sent()) == 1 })
	if err := s.SetModel(testModel); err != nil || len(s.Status().Switches) != 0 {
		t.Fatalf("the same model: %v, %+v", err, s.Status().Switches)
	}
	two := ai.Model{Provider: "test", ID: "two"}
	if err := s.SetModel(two); err != nil {
		t.Fatal(err)
	}
	close(release)
	st := ended(t, s)
	if st.Config.Model.ID != "two" || len(st.Switches) != 1 || st.Switches[0].Model != "two" {
		t.Fatalf("status = %+v", st)
	}
	if got := m.sent()[1].Model.ID; got != "two" {
		t.Fatalf("second request went to %s", got)
	}
	if !slices.Equal(asked, []string{"one", "two"}) {
		t.Fatalf("keys asked = %v", asked)
	}
	ol, _ := session.ReadOutline(s.Path(), asIs)
	if len(ol.Switches) != 1 || ol.Switches[0].Model.ID != "two" || ol.Model.ID != "two" {
		t.Fatalf("outline switches = %+v", ol.Switches)
	}
	o.Key = func(context.Context, ai.Model) (string, error) { return "", ErrNoKey }
	s.o.Key = o.Key
	if err := s.SetModel(ai.Model{Provider: "test", ID: "three"}); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
}

// The key lasts as long as the stretch it was asked for: once it ended, the
// conversation holds none, a model chosen then keeps none, and the next
// stretch asks for it again.
func TestKeyEndsWithTheStretch(t *testing.T) {
	m := newModel(call("c1", "finish"), call("c2", "finish"))
	o := options(t, m)
	var mu sync.Mutex
	asked := 0
	o.Key = func(_ context.Context, md ai.Model) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		asked++
		return fmt.Sprintf("key-%s-%d", md.ID, asked), nil
	}
	s := start(t, o, &fake{ref: "r1"})
	ended(t, s)
	held := func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.key
	}
	if k := held(); k != "" {
		t.Fatalf("after the stretch: %q", k)
	}
	if err := s.SetModel(ai.Model{Provider: "test", ID: "two"}); err != nil {
		t.Fatal(err)
	}
	if k := held(); k != "" {
		t.Fatalf("after a switch once ended: %q", k)
	}
	if err := s.Continue(Message{Text: "more"}); err != nil {
		t.Fatal(err)
	}
	ended(t, s)
	if k := held(); k != "" {
		t.Fatalf("after the second stretch: %q", k)
	}
	var keys []string
	for _, r := range m.sent() {
		keys = append(keys, r.Key)
	}
	if !slices.Equal(keys, []string{"key-one-1", "key-two-3"}) {
		t.Fatalf("keys sent = %v", keys)
	}
}

// The level is the person's choice: each request carries it, the status
// shows it clamped to the model, and it comes back with a model that has
// it. The last change in the file wins, and a restore goes on with it.
func TestSetThinking(t *testing.T) {
	first, second := make(chan struct{}), make(chan struct{})
	m := newModel(after(first, call("c1", "note")), after(second, call("c2", "note")), call("c3", "finish"))
	o := options(t, m)
	thinks := ai.Model{Provider: "test", ID: "one", Reasoning: true, ThinkingLevelMap: ai.ThinkingLevelMap{ai.ThinkingXHigh: nil}}
	plain := ai.Model{Provider: "test", ID: "two"}
	req := request()
	req.Config.Model, req.Config.Thinking = thinks, ai.ThinkingXHigh
	s := (&fake{}).conv(t.Context(), o, req)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return len(m.sent()) == 1 })
	if st := s.Status(); st.Config.Thinking != ai.ThinkingXHigh || st.Thinking != ai.ThinkingHigh {
		t.Fatalf("status = %q, at %q", st.Config.Thinking, st.Thinking)
	}
	if err := s.SetThinking("hard"); !errors.Is(err, ErrBadLevel) {
		t.Fatalf("an unknown level: %v", err)
	}
	if err := s.SetModel(plain); err != nil {
		t.Fatal(err)
	}
	if err := s.SetThinking(ai.ThinkingLow); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Config.Thinking != ai.ThinkingLow || st.Thinking != ai.ThinkingOff {
		t.Fatalf("on a model that does not think: %q, at %q", st.Config.Thinking, st.Thinking)
	}
	close(first)
	eventually(t, func() bool { return len(m.sent()) == 2 })
	if err := s.SetModel(thinks); err != nil {
		t.Fatal(err)
	}
	close(second)
	if st := ended(t, s); st.Thinking != ai.ThinkingLow {
		t.Fatalf("back on the first model: %q", st.Thinking)
	}
	var levels []ai.ThinkingLevel
	for _, r := range m.sent() {
		levels = append(levels, r.Thinking)
	}
	if want := []ai.ThinkingLevel{ai.ThinkingXHigh, ai.ThinkingLow, ai.ThinkingLow}; !slices.Equal(levels, want) {
		t.Fatalf("requests at %v, want %v", levels, want)
	}
	if err := s.SetThinking(ai.ThinkingMax); err != nil {
		t.Fatal(err)
	}
	if info, err := session.Stat(s.Path()); err != nil || info.Thinking != ai.ThinkingMax {
		t.Fatalf("file: %q %v", info.Thinking, err)
	}
	// The file names the model; the catalog says how it thinks.
	o.Resolve = func(md ai.Model) ai.Model {
		if md.ID == thinks.ID {
			return thinks
		}
		return md
	}
	r, err := Restore(t.Context(), o, s.Path(), func(session.Outline, *Status[app]) (Hooks[app], error) { return (&fake{}).hooks(), nil })
	if err != nil {
		t.Fatal(err)
	}
	if st := r.Status(); st.Config.Thinking != ai.ThinkingMax || st.Thinking != ai.ThinkingHigh {
		t.Fatalf("restored: %q, at %q", st.Config.Thinking, st.Thinking)
	}
}

// The context is the last answer's, as its usage tells it. A model whose window it outgrew takes over only when
// it could read the conversation to summarize it; a window not known
// always does.
func TestContext(t *testing.T) {
	big := func(context.Context) (ai.AssistantMessage, error) {
		return ai.AssistantMessage{Content: ai.Contents{ai.ToolCall{ID: "c1", Name: "note", Arguments: map[string]any{}}},
			StopReason: ai.StopReasonToolUse, Usage: ai.Usage{Input: 25_000, CacheRead: 5_000}}, nil
	}
	release := make(chan struct{})
	m := newModel(big, after(release, say("done")))
	o := options(t, m)
	req := request()
	req.Config.Model.ContextWindow = 200_000
	s := (&fake{}).conv(t.Context(), o, req)
	if st := s.Status(); st.Context != (Context{Window: 200_000, Estimated: true}) {
		t.Fatalf("before a request: %+v", st.Context)
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return len(m.sent()) == 2 })
	if st := s.Status(); st.Context != (Context{Tokens: 30_000, Window: 200_000}) {
		t.Fatalf("after an answer: %+v", st.Context)
	}
	small := func(window int) ai.Model { return ai.Model{Provider: "test", ID: "small", ContextWindow: window} }
	if err := s.SetModel(small(16_500)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("a model that cannot read the summary's request: %v", err)
	}
	if err := s.SetModel(small(40_000)); err != nil {
		t.Fatalf("a model that can summarize the conversation: %v", err)
	}
	close(release)
	if st := ended(t, s); st.Context != (Context{Tokens: 10, Window: 40_000}) {
		t.Fatalf("ended: %+v", st.Context)
	}
	r, err := Restore(t.Context(), o, s.Path(), func(session.Outline, *Status[app]) (Hooks[app], error) { return (&fake{}).hooks(), nil })
	if err != nil {
		t.Fatal(err)
	}
	// The file names the model; its window is what Options.Resolve says,
	// here nothing.
	if c := r.Status().Context; c != (Context{Tokens: 10}) {
		t.Fatalf("restored: %+v", c)
	}
	if err := r.SetModel(small(0)); err != nil {
		t.Fatalf("a window not known: %v", err)
	}
}

func TestRestore(t *testing.T) {
	m := newModel(call("c1", "note"), call("c2", "finish"), call("c3", "finish"))
	o := options(t, m)
	f := &fake{ref: "r1"}
	s := start(t, o, f)
	was := ended(t, s)
	var outline session.Outline
	f2 := &fake{ref: "r1"}
	r, err := Restore(t.Context(), o, s.Path(), func(ol session.Outline, st *Status[app]) (Hooks[app], error) {
		outline = ol
		st.App.Note = "restored"
		return f2.hooks(), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st := r.Status()
	if st.ID != was.ID || st.Task != was.Task || st.Ref != "r1" || st.End != Done || st.Summary != "finished" || !st.Continuable ||
		st.Steps != 2 || st.Tokens != was.Tokens || len(st.Stretches) != 1 || st.App.Note != "restored" || !sameModel(st.Config.Model, was.Config.Model) || st.Config.Limits != was.Config.Limits {
		t.Fatalf("restored = %+v\nwas %+v", st, was)
	}
	if outline.Path != s.Path() {
		t.Fatalf("outline of %s", outline.Path)
	}
	if err := r.Continue(Message{Text: "more"}); err != nil {
		t.Fatal(err)
	}
	st = ended(t, r)
	if st.End != Done || st.Continues != 1 {
		t.Fatalf("continued = %+v", st)
	}
	// The stretch goes on from the file's conversation.
	if len(f2.starts) != 1 || f2.starts[0].First || !f2.starts[0].Fresh || len(f2.starts[0].Loaded) == 0 {
		t.Fatalf("starts = %+v", f2.starts)
	}
	if got := texts(m.sent()[2].Messages); len(got) < 2 || got[0] != "Begin." {
		t.Fatalf("request after the restore = %q", got)
	}
}

func TestStartGoesOn(t *testing.T) {
	m := newModel(call("c1", "finish"), call("c2", "finish"))
	o := options(t, m)
	s := start(t, o, &fake{})
	ended(t, s)
	f := &fake{}
	r, err := Restore(t.Context(), o, s.Path(), func(session.Outline, *Status[app]) (Hooks[app], error) { return f.hooks(), nil })
	if err != nil {
		t.Fatal(err)
	}
	// Nothing to continue with an unreached conversation; Start goes on all
	// the same, with what the extensions open it with.
	if err := r.Continue(Message{Text: "more"}); !errors.Is(err, ErrCannotContinue) {
		t.Fatalf("continue: %v", err)
	}
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	if st := ended(t, r); st.End != Done || len(st.Stretches) != 2 {
		t.Fatalf("status = %+v", st)
	}
	got := texts(m.sent()[1].Messages)
	if !strings.Contains(got[len(got)-1], "Go on.") {
		t.Fatalf("request = %q", got)
	}
}

func TestEndInterrupted(t *testing.T) {
	never := make(chan struct{})
	m := newModel(after(never, say("")))
	o := options(t, m)
	ctx, cancel := context.WithCancel(t.Context())
	s := (&fake{ref: "r1"}).conv(ctx, o, request())
	s.Start()
	eventually(t, func() bool { return len(m.sent()) == 1 })
	cancel()
	ended(t, s)
	b, _ := session.Peek(s.Path())
	if err := EndInterrupted(s.Path(), b.Last); err != nil {
		t.Fatal(err)
	}
	r, err := Restore(t.Context(), o, s.Path(), func(session.Outline, *Status[app]) (Hooks[app], error) { return Hooks[app]{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if st := r.Status(); st.End != Interrupted || !st.Continuable {
		t.Fatalf("status = %+v", st)
	}
}

// The app's changes of its state reach the file in order: one made before
// the file once it is made, one while a stretch runs and one after it ended.
func TestRecord(t *testing.T) {
	first := make(chan struct{})
	m := newModel(after(first, call("c1", "note")), call("c2", "finish"))
	s := New(t.Context(), options(t, m), request(), (&fake{ref: "r1"}).hooks(), app{})
	record := func(n string) {
		t.Helper()
		if err := s.Record(json.RawMessage(`{"n":` + n + `}`)); err != nil {
			t.Fatal(err)
		}
	}
	record("1")
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return len(m.sent()) == 1 })
	record("2")
	close(first)
	ended(t, s)
	record("3")
	o, err := session.ReadOutline(s.Path(), asIs)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range o.App {
		got = append(got, string(d))
	}
	if want := []string{`{"n":1}`, `{"n":2}`, `{"n":3}`}; !slices.Equal(got, want) {
		t.Errorf("app changes %q, want %q", got, want)
	}
}
