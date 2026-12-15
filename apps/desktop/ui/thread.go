package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// The right panel shows a conversation as a thread of items: what the
// person and agents said, a line for each run of the model with its steps,
// Automan's replies, the notes it suggests, the person's answers to what
// it asked, the models the person switched to, where the earlier steps
// were summarized, and the days between. buildThread makes the items from the
// conversation and its gateway task; the view draws items, never the raw
// state.

// itemKind is what an item of the thread is.
type itemKind uint8

const (
	itemDay        itemKind = iota // a separator with the day and time
	itemPerson                     // the person's words, or the task an agent handed over
	itemAgent                      // an agent's message in the conversation
	itemRun                        // a stretch's run of the model, with its steps
	itemReply                      // how a stretch ended, in the model's words
	itemMemory                     // the notes the conversation suggests keeping
	itemReceipt                    // the person's answer to a need of the task
	itemModel                      // the model the person switched to
	itemCompaction                 // where the earlier steps were summarized
	itemCard                       // a task or batch task the assistant started or proposed
)

// item is one thing in the thread. ID stays the same while the item does,
// whatever else changes.
type item struct {
	ID   string
	Kind itemKind
	At   time.Time
	// Msg is the words of a person, agent or pending item, Pictures how
	// many pictures went with them, and Screen whether they ask about the
	// screen.
	Msg      *runtime.Message
	Pictures int
	Screen   bool
	// Files and Phones are, for a message, the files it attached and how
	// many phones were selected.
	Files  []string
	Phones int
	// N is the stretch a run, reply or opening is of, and Stretch the
	// stretch itself: one the task alone makes up when it has no
	// conversation.
	N       int
	Stretch *runtime.Stretch
	// Until is, for a part of a stretch's run that a message read during it
	// cut off, when that part ended; zero for the stretch's last part.
	Until time.Time
	// Steps are a run's on the phone, and Live says the run goes on. Calls
	// are the run's calls that are not the phone's (its files, datasets,
	// tasks), and Card the call of a card.
	Steps []gateway.StepView
	Live  bool
	Calls []operator.Step
	Card  *operator.Step
	// Opening marks the words the conversation started with.
	Opening    bool
	Receipt    *receipt
	Switch     *runtime.Switch
	Compaction *runtime.Compaction
}

// receipt is the person's answer to a need, which the thread of its task
// keeps.
type receipt struct {
	Need gateway.NeedView
	D    gateway.Decision
	Note string
	At   time.Time
}

// threadInput is what a thread is made of: a conversation of Automan's own
// agent and its gateway task, or a task alone (an outside agent's), and
// the answers the person gave its needs. Now tells which day it is.
type threadInput struct {
	Conv     *operator.Status
	Task     *gateway.TaskView
	Receipts []receipt
	Now      time.Time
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
	it      item
	stretch int
	sec     int
	seq     int
}

// buildThread makes the items of a thread, oldest first, the messages that
// wait last.
func buildThread(in threadInput) []item {
	if in.Conv == nil && in.Task == nil {
		return nil
	}
	stretches := threadStretches(in)
	// The steps of each stretch, by when they happened: a step at a
	// stretch's start is the stretch's.
	steps := make([][]gateway.StepView, len(stretches))
	if in.Task != nil {
		for _, s := range in.Task.Steps {
			k := stretchAt(stretches, s.At)
			steps[k] = append(steps[k], s)
		}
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
	add := func(it item, k, sec int) {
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
			open := item{ID: "open:0", Kind: itemPerson, At: st.Started, N: 0, Stretch: st, Opening: true,
				Msg: &runtime.Message{Text: st.Opening, At: st.Started, From: st.By}}
			if in.Conv != nil {
				open.Pictures, open.Screen, open.Files = in.Conv.Pictures, in.Conv.Screen, in.Conv.Files
			}
			add(open, 0, secOpening)
		}
		for _, s := range calls[k] {
			if s.Call != "" || s.Job != "" {
				add(item{ID: "card:" + s.Call + s.Job, Kind: itemCard, At: s.At, Card: &s}, k, secDuring)
			}
		}
		if in.Conv != nil && replyOf(*st) {
			add(item{ID: fmt.Sprintf("reply:%d", k), Kind: itemReply, At: st.Ended, N: k, Stretch: st}, k, secReply)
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
			it := messageItem(runtime.Message{ID: fmt.Sprintf("l%d", s.At.UnixNano()), Text: s.Note, From: s.From, At: s.At})
			it.Pictures, it.Screen, it.Files, it.Phones = s.Pictures, s.Screen, s.Files, s.Phones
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
			if p.stretch == k && p.sec == secDuring && (p.it.Kind == itemPerson || p.it.Kind == itemAgent) {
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
		// The first part keeps the run's id, so a run opened stays so
		// when a message cuts it, and the part after opens folded.
		for i := range len(cuts) + 1 {
			end := i == len(cuts)
			if !end && actions(stepsOf[i], callsOf[i]) == 0 {
				continue
			}
			it := item{ID: fmt.Sprintf("run:%d", k), Kind: itemRun, At: st.Started, N: k, Stretch: st,
				Steps: stepsOf[i], Calls: callsOf[i], Live: end && live && k == last}
			if !end {
				it.Until = cuts[i]
			}
			sec := secRun
			if i > 0 {
				it.ID, it.At, sec = fmt.Sprintf("run:%d.%d", k, i), cuts[i-1], secDuring
			}
			add(it, k, sec)
		}
	}
	for _, r := range in.Receipts {
		k, sec := placeAt(stretches, r.At, live)
		add(item{ID: "rcpt:" + r.Need.ID, Kind: itemReceipt, At: r.At, Receipt: &r}, k, sec)
	}
	if in.Conv != nil {
		for i, sw := range in.Conv.Switches {
			k, sec := placeAt(stretches, sw.At, live)
			add(item{ID: fmt.Sprintf("model:%d", i), Kind: itemModel, At: sw.At, Switch: &sw}, k, sec)
		}
		for i, x := range in.Conv.Compactions {
			k, sec := placeAt(stretches, x.At, live)
			add(item{ID: fmt.Sprintf("compact:%d", i), Kind: itemCompaction, At: x.At, Compaction: &x}, k, sec)
		}
	}
	if in.Conv != nil && len(in.Conv.Suggested) > 0 {
		add(item{ID: "memory", Kind: itemMemory, At: stretches[last].Ended}, last, secMemory)
	}
	slices.SortStableFunc(out, func(a, b placed) int {
		switch {
		case a.stretch != b.stretch:
			return a.stretch - b.stretch
		case a.sec != b.sec:
			return a.sec - b.sec
		case a.it.Opening != b.it.Opening:
			if a.it.Opening {
				return -1
			}
			return 1
		}
		if c := a.it.At.Compare(b.it.At); c != 0 {
			return c
		}
		return a.seq - b.seq
	})
	items := make([]item, 0, len(out)+4)
	for _, p := range out {
		items = append(items, p.it)
	}
	return withDays(items, in.Now)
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
func threadStretches(in threadInput) []runtime.Stretch {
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

func messageItem(m runtime.Message) item {
	kind := itemPerson
	if m.From != "" {
		kind = itemAgent
	}
	return item{ID: "m:" + m.ID, Kind: kind, At: m.At, Msg: &m}
}

// stepItem is the message a step of the gateway's says was read: the
// person's or an agent's (gateway.PersonStep), with its words in full.
func stepItem(s gateway.StepView) (item, bool) {
	if s.Tool != gateway.PersonStep {
		return item{}, false
	}
	m := runtime.Message{ID: fmt.Sprintf("s%d", s.Index), At: s.At, Quotes: s.Quotes, Text: s.Text}
	var args struct {
		Text     string   `json:"text"`
		From     string   `json:"from"`
		Pictures int      `json:"pictures"`
		Screen   bool     `json:"screen"`
		Files    []string `json:"files"`
	}
	json.Unmarshal([]byte(s.Args), &args)
	if args.Text != "" || args.From != "" {
		m.Text, m.From = args.Text, args.From
	}
	it := messageItem(m)
	it.Pictures, it.Screen, it.Files = args.Pictures, args.Screen, args.Files
	return it, true
}

// withDays puts a separator before the first item when the thread did not
// start today, and wherever the day changes or an hour passed before a
// stretch began.
func withDays(items []item, now time.Time) []item {
	out := make([]item, 0, len(items)+2)
	var prev time.Time
	for _, it := range items {
		if !it.At.IsZero() {
			if dayBreak(prev, it, now) {
				out = append(out, item{ID: fmt.Sprintf("day:%d", it.At.Unix()), Kind: itemDay, At: it.At})
			}
			prev = it.At
		}
		out = append(out, it)
	}
	return out
}

func dayBreak(prev time.Time, it item, now time.Time) bool {
	if prev.IsZero() {
		return !sameDay(it.At, now)
	}
	if !sameDay(prev, it.At) {
		return true
	}
	return it.Kind == itemPerson && it.Msg != nil && it.At.Sub(prev) > time.Hour
}
