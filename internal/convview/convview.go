// Package convview makes a conversation into the items of its thread: what
// the person and agents said, a line for each run of the model with its
// steps, Automan's replies, the notes it suggests, the person's answers to
// what it asked, the models the person switched to, where the earlier
// steps were summarized, the cards of what it started, and the days
// between. Build makes the items from the conversation and its gateway
// task; a view draws items, never the raw state.
package convview

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// Kind is what an item of the thread is.
type Kind string

const (
	KindDay        Kind = "day"        // a separator with the day and time
	KindPerson     Kind = "person"     // the person's words, or the task an agent handed over
	KindAgent      Kind = "agent"      // an agent's message in the conversation
	KindRun        Kind = "run"        // a stretch's run of the model, with its steps
	KindReply      Kind = "reply"      // how a stretch ended, in the model's words
	KindMemory     Kind = "memory"     // the notes the conversation suggests keeping
	KindReceipt    Kind = "receipt"    // the person's answer to a need of the task
	KindModel      Kind = "model"      // the model the person switched to
	KindCompaction Kind = "compaction" // where the earlier steps were summarized
	KindCard       Kind = "card"       // tasks or a batch task the assistant started or proposed
)

// Item is one thing in the thread. ID stays the same while the item does,
// whatever else changes.
type Item struct {
	ID   string    `json:"id"`
	Kind Kind      `json:"kind"`
	At   time.Time `json:"at"`
	// N is the stretch a run, reply or opening is of, and Stretch the
	// stretch itself: one the task alone makes up when it has no
	// conversation.
	N          int                 `json:"n"`
	Stretch    *runtime.Stretch    `json:"stretch,omitempty"`
	Message    *Message            `json:"message,omitempty"`
	Run        *Run                `json:"run,omitempty"`
	Card       *Card               `json:"card,omitempty"`
	Receipt    *Receipt            `json:"receipt,omitempty"`
	Switch     *runtime.Switch     `json:"switch,omitempty"`
	Compaction *runtime.Compaction `json:"compaction,omitempty"`
}

// Message is the words of the person or an agent (From), what they quoted,
// how many pictures went with them, whether they ask about the screen, the
// files attached and how many phones were selected.
type Message struct {
	Text     string   `json:"text,omitempty"`
	From     string   `json:"from,omitempty"`
	Quotes   []string `json:"quotes,omitempty"`
	Pictures int      `json:"pictures,omitempty"`
	Screen   bool     `json:"screen,omitempty"`
	Files    []string `json:"files,omitempty"`
	Phones   int      `json:"phones,omitempty"`
	// Opening marks the words the conversation started with; Scheduled,
	// and Job and Row of a batch task's row, say where it came from.
	Opening   bool   `json:"opening,omitempty"`
	Scheduled bool   `json:"scheduled,omitempty"`
	Job       string `json:"job,omitempty"`
	Row       int    `json:"row,omitempty"`
}

// Run is a stretch's run of the model, or the part of it a message read
// during it cut off.
type Run struct {
	// Steps are the run's on the phone, Calls its calls that are not the
	// phone's (files, datasets, tasks), and Thoughts the model's thinking
	// by the Index of the step it goes under.
	Steps    []gateway.StepView `json:"steps,omitempty"`
	Calls    []operator.Step    `json:"calls,omitempty"`
	Thoughts map[int]string     `json:"thoughts,omitempty"`
	// Actions is how many of Steps and Calls are not messages.
	Actions int `json:"actions"`
	// Until is, for a part a message cut off, when that part ended; zero
	// for the stretch's last part.
	Until time.Time `json:"until,omitzero"`
	// Live says the run goes on, and Now what its model does beyond its
	// steps, when Input.Streaming is given.
	Live bool `json:"live,omitempty"`
	Now  *Now `json:"now,omitempty"`
	// Replied says the stretch's reply follows as an item of its own.
	Replied bool `json:"replied,omitempty"`
}

// Card is what a call of the assistant's started: tasks on phones (Call,
// and its Tasks), or a batch task, proposed or running (Job).
type Card struct {
	Call  string          `json:"call,omitempty"`
	Job   string          `json:"job,omitempty"`
	Tasks []operator.Task `json:"tasks,omitempty"`
}

// Receipt is the person's answer to a need, which the thread of its task
// keeps.
type Receipt struct {
	Need     gateway.NeedView `json:"need"`
	Decision gateway.Decision `json:"decision"`
	Note     string           `json:"note,omitempty"`
	At       time.Time        `json:"at"`
}

// Input is what a thread is made of: a conversation of Automan's own agent
// and its gateway task, or a task alone (an outside agent's), and the
// answers the person gave its needs. Now tells which day it is, and
// Streaming, when set, the answer the conversation's model writes now
// (operator.Runner.Streaming).
type Input struct {
	Conv      *operator.Status
	Task      *gateway.TaskView
	Receipts  []Receipt
	Now       time.Time
	Streaming func(id string) (ai.AssistantMessage, bool)
}

// The places of items within a stretch, in order.
const (
	secOpening = iota
	secRun
	secDuring
	secReply
	secAfter
	secMemory
)

type placed struct {
	it      Item
	stretch int
	sec     int
	seq     int
}

// Build makes the items of a thread, oldest first.
func Build(in Input) []Item {
	if in.Conv == nil && in.Task == nil {
		return nil
	}
	stretches := threadStretches(in)
	// The steps of each stretch, by when they happened: a step at a
	// stretch's start is the stretch's.
	steps := make([][]gateway.StepView, len(stretches))
	var thoughts map[int]string
	if in.Task != nil {
		for _, s := range in.Task.Steps {
			k := stretchAt(stretches, s.At)
			steps[k] = append(steps[k], s)
		}
		thoughts = stepThoughts(in.Conv, in.Task.Steps)
	}
	calls := make([][]operator.Step, len(stretches))
	if in.Conv != nil {
		for _, s := range in.Conv.Log {
			if s.Tool != gateway.PersonStep && !s.OnPhone() {
				k := stretchAt(stretches, s.At)
				calls[k] = append(calls[k], s)
			}
		}
	}
	var out []placed
	add := func(it Item, k, sec int) {
		out = append(out, placed{it: it, stretch: k, sec: sec, seq: len(out)})
	}
	last := len(stretches) - 1
	live := false
	switch {
	case in.Conv != nil:
		live = in.Conv.Running()
	default:
		live = running(in.Task.State)
	}
	for k := range stretches {
		st := &stretches[k]
		if k == 0 && !assistantLogged(in.Conv) {
			m := &Message{Text: st.Opening, From: st.By, Opening: true}
			if c := in.Conv; c != nil {
				m.Pictures, m.Screen, m.Files = c.Pictures, c.Screen, c.Files
				m.Scheduled, m.Job, m.Row = c.Scheduled != nil, c.Job, c.Row
			}
			add(Item{ID: "open:0", Kind: KindPerson, At: st.Started, N: 0, Stretch: st, Message: m}, 0, secOpening)
		}
		for _, s := range calls[k] {
			if s.Call == "" && s.Job == "" {
				continue
			}
			c := &Card{Call: s.Call, Job: s.Job}
			if s.Call != "" {
				for _, t := range in.Conv.Tasks {
					if t.Call == s.Call {
						c.Tasks = append(c.Tasks, t)
					}
				}
			}
			add(Item{ID: "card:" + s.Call + s.Job, Kind: KindCard, At: s.At, Card: c}, k, secDuring)
		}
		if in.Conv != nil && replyOf(*st) {
			add(Item{ID: fmt.Sprintf("reply:%d", k), Kind: KindReply, At: st.Ended, N: k, Stretch: st}, k, secReply)
		}
	}
	// What was said: the gateway's steps of the messages where there is a
	// task, else the conversation's own log of them.
	if in.Task != nil {
		for k := range stretches {
			opening := true
			for _, s := range steps[k] {
				it, ok := stepItem(s)
				if !ok {
					// The model read the messages that came before its
					// first step on the phone, past the phone's connect:
					// the continue's words and what waited with them.
					opening = opening && s.Tool == "phone_connect"
					continue
				}
				sec := secDuring
				if opening && k > 0 {
					sec = secOpening
				}
				add(it, k, sec)
			}
		}
	} else if in.Conv != nil {
		for _, s := range in.Conv.Log {
			if s.Tool != gateway.PersonStep {
				continue
			}
			it := messageItem(fmt.Sprintf("l%d", s.At.UnixNano()), s.At,
				&Message{Text: s.Note, From: s.From, Pictures: s.Pictures, Screen: s.Screen, Files: s.Files, Phones: s.Phones})
			k, sec := placeAt(stretches, s.At, live)
			// An assistant's message read before its stretch's first call opens it.
			if !in.Conv.HasPhone() && sec == secDuring && !slices.ContainsFunc(calls[k], func(d operator.Step) bool { return d.At.Before(s.At) }) {
				sec = secOpening
			}
			add(it, k, sec)
		}
	}
	// Each run, cut where a message was read during its stretch: the steps
	// before it, the message, then the steps after it, the last part the
	// one that goes on.
	n := len(out)
	for k := range stretches {
		var cuts []time.Time
		for _, p := range out[:n] {
			if p.stretch == k && p.sec == secDuring && (p.it.Kind == KindPerson || p.it.Kind == KindAgent) {
				cuts = append(cuts, p.it.At)
			}
		}
		slices.SortFunc(cuts, time.Time.Compare)
		st := &stretches[k]
		part := func(at time.Time) int {
			return sort.Search(len(cuts), func(j int) bool { return at.Before(cuts[j]) })
		}
		stepsOf := make([][]gateway.StepView, len(cuts)+1)
		for _, x := range steps[k] {
			if x.Tool == gateway.PersonStep && slices.ContainsFunc(cuts, x.At.Equal) {
				continue // shows between the parts
			}
			i := part(x.At)
			stepsOf[i] = append(stepsOf[i], x)
		}
		callsOf := make([][]operator.Step, len(cuts)+1)
		for _, x := range calls[k] {
			i := part(x.At)
			callsOf[i] = append(callsOf[i], x)
		}
		replied := in.Conv != nil && replyOf(*st)
		// The first part keeps the run's id, so a run opened stays so
		// when a message cuts it, and the part after opens folded.
		for i := range len(cuts) + 1 {
			end := i == len(cuts)
			acts := actions(stepsOf[i], callsOf[i])
			if !end && acts == 0 {
				continue
			}
			r := &Run{Steps: stepsOf[i], Calls: callsOf[i], Thoughts: thoughtsOf(thoughts, stepsOf[i]), Actions: acts,
				Live: end && live && k == last, Replied: replied}
			if !end {
				r.Until = cuts[i]
			}
			if r.Live && in.Streaming != nil {
				if now := NowOf(in.Conv, in.Streaming); now != (Now{}) {
					r.Now = &now
				}
			}
			it := Item{ID: fmt.Sprintf("run:%d", k), Kind: KindRun, At: st.Started, N: k, Stretch: st, Run: r}
			sec := secRun
			if i > 0 {
				it.ID, it.At, sec = fmt.Sprintf("run:%d.%d", k, i), cuts[i-1], secDuring
			}
			add(it, k, sec)
		}
	}
	for _, r := range in.Receipts {
		k, sec := placeAt(stretches, r.At, live)
		add(Item{ID: "rcpt:" + r.Need.ID, Kind: KindReceipt, At: r.At, Receipt: &r}, k, sec)
	}
	if in.Conv != nil {
		for i, sw := range in.Conv.Switches {
			k, sec := placeAt(stretches, sw.At, live)
			add(Item{ID: fmt.Sprintf("model:%d", i), Kind: KindModel, At: sw.At, Switch: &sw}, k, sec)
		}
		for i, x := range in.Conv.Compactions {
			k, sec := placeAt(stretches, x.At, live)
			add(Item{ID: fmt.Sprintf("compact:%d", i), Kind: KindCompaction, At: x.At, Compaction: &x}, k, sec)
		}
	}
	if in.Conv != nil && len(in.Conv.Suggested) > 0 {
		add(Item{ID: "memory", Kind: KindMemory, At: stretches[last].Ended}, last, secMemory)
	}
	slices.SortStableFunc(out, func(a, b placed) int {
		switch ao, bo := opening(a.it), opening(b.it); {
		case a.stretch != b.stretch:
			return a.stretch - b.stretch
		case a.sec != b.sec:
			return a.sec - b.sec
		case ao != bo:
			if ao {
				return -1
			}
			return 1
		}
		if c := a.it.At.Compare(b.it.At); c != 0 {
			return c
		}
		return a.seq - b.seq
	})
	items := make([]Item, 0, len(out)+4)
	for _, p := range out {
		items = append(items, p.it)
	}
	return withDays(items, in.Now)
}

func opening(it Item) bool { return it.Message != nil && it.Message.Opening }

func running(s gateway.TaskState) bool {
	return s == gateway.TaskWorking || s == gateway.TaskWaiting || s == gateway.TaskPaused
}

// actions counts what a part of a run did: its steps on the phone that are
// not messages, and its other calls.
func actions(steps []gateway.StepView, calls []operator.Step) int {
	n := len(calls)
	for _, s := range steps {
		if _, msg := stepItem(s); !msg && s.Tool != "phone_connect" {
			n++
		}
	}
	return n
}

// thoughtsOf are the thinking of steps, of all thoughts.
func thoughtsOf(thoughts map[int]string, steps []gateway.StepView) map[int]string {
	var out map[int]string
	for _, s := range steps {
		if th, ok := thoughts[s.Index]; ok {
			if out == nil {
				out = map[int]string{}
			}
			out[s.Index] = th
		}
	}
	return out
}

// assistantLogged reports an assistant conversation whose log has the person's first
// message, which it queues as any other.
func assistantLogged(s *operator.Status) bool {
	return s != nil && !s.HasPhone() && slices.ContainsFunc(s.Log, func(st operator.Step) bool { return st.Tool == gateway.PersonStep })
}

// replyOf reports whether a stretch that ended has a reply: the model's
// words on how it went. Automan's own words on a limit or an error go
// under the run's line instead.
func replyOf(s runtime.Stretch) bool {
	return !s.Ended.IsZero() && strings.TrimSpace(s.Summary) != "" && (s.End == runtime.Done || s.End == runtime.Failed)
}

// threadStretches are the stretches of the thread: the conversation's, or
// one the task alone makes up.
func threadStretches(in Input) []runtime.Stretch {
	if in.Conv == nil {
		t := in.Task
		return []runtime.Stretch{{Started: t.Started, Ended: t.Ended, By: t.Agent, Opening: t.Title}}
	}
	s := in.Conv
	if len(s.Stretches) > 0 {
		out := slices.Clone(s.Stretches)
		if out[0].Opening == "" {
			out[0].Opening = s.Task
		}
		if out[0].By == "" {
			out[0].By = s.By
		}
		return out
	}
	return []runtime.Stretch{{Started: s.Started, Ended: s.Ended, By: s.By, Opening: s.Task, End: s.End, Summary: s.Summary,
		Met: s.Met, Steps: s.Steps, Cost: s.Cost, Tokens: s.Tokens}}
}

// stretchAt is the stretch that ran at t: the last that started by then.
func stretchAt(stretches []runtime.Stretch, t time.Time) int {
	k := 0
	for i, s := range stretches {
		if !t.Before(s.Started) {
			k = i
		}
	}
	return k
}

// placeAt places what happened at t: during the stretch that ran then,
// after its reply once it had ended, which before the next stretch is the
// next one's opening.
func placeAt(stretches []runtime.Stretch, t time.Time, live bool) (int, int) {
	k := stretchAt(stretches, t)
	s := stretches[k]
	if s.Ended.IsZero() || !t.After(s.Ended) || live && k == len(stretches)-1 {
		return k, secDuring
	}
	if k+1 < len(stretches) {
		return k + 1, secOpening
	}
	return k, secAfter
}

func messageItem(id string, at time.Time, m *Message) Item {
	kind := KindPerson
	if m.From != "" {
		kind = KindAgent
	}
	return Item{ID: "m:" + id, Kind: kind, At: at, Message: m}
}

// stepItem is the message a step of the gateway's says was read: the
// person's or an agent's (gateway.PersonStep), with its words in full.
func stepItem(s gateway.StepView) (Item, bool) {
	if s.Tool != gateway.PersonStep {
		return Item{}, false
	}
	var args struct {
		Text     string   `json:"text"`
		From     string   `json:"from"`
		Pictures int      `json:"pictures"`
		Screen   bool     `json:"screen"`
		Files    []string `json:"files"`
	}
	json.Unmarshal([]byte(s.Args), &args)
	m := &Message{Text: s.Text, Quotes: s.Quotes, Pictures: args.Pictures, Screen: args.Screen, Files: args.Files}
	if args.Text != "" || args.From != "" {
		m.Text, m.From = args.Text, args.From
	}
	return messageItem(fmt.Sprintf("s%d", s.Index), s.At, m), true
}

// withDays puts a separator before the first item when the thread did not
// start today, and wherever the day changes or an hour passed before a
// stretch began.
func withDays(items []Item, now time.Time) []Item {
	out := make([]Item, 0, len(items)+2)
	var prev time.Time
	for _, it := range items {
		if !it.At.IsZero() {
			if dayBreak(prev, it, now) {
				out = append(out, Item{ID: fmt.Sprintf("day:%d", it.At.Unix()), Kind: KindDay, At: it.At})
			}
			prev = it.At
		}
		out = append(out, it)
	}
	return out
}

func dayBreak(prev time.Time, it Item, now time.Time) bool {
	if prev.IsZero() {
		return !sameDay(it.At, now)
	}
	if !sameDay(prev, it.At) {
		return true
	}
	return it.Kind == KindPerson && it.Message != nil && it.At.Sub(prev) > time.Hour
}

func sameDay(a, b time.Time) bool {
	y1, m1, d1 := a.Date()
	y2, m2, d2 := b.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

// Rows are a run's steps in the order they happened: the index of a step
// on the phone, or past len(steps) that of a call.
func Rows(steps []gateway.StepView, calls []operator.Step) []int {
	rows := make([]int, 0, len(steps)+len(calls))
	i, j := 0, 0
	for i < len(steps) || j < len(calls) {
		if j == len(calls) || i < len(steps) && !steps[i].At.After(calls[j].At) {
			rows = append(rows, i)
			i++
		} else {
			rows = append(rows, len(steps)+j)
			j++
		}
	}
	return rows
}
