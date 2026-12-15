package ui

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// historyRows are the conversations the sheet lists; History has older
// ones.
const historyRows = 30

// historyEntry is a row of a phone's conversations: the thread it opens,
// its title, and when, by whom and how it went, after its mark.
type historyEntry struct {
	ref         threadRef
	title, meta string
	mark        outcomeMark
}

// outcomeMark is the dot of how a task went: in its color, pulsing while
// it runs, or a ring.
type outcomeMark struct {
	col          s.Color
	live, hollow bool
}

// taskOutcome is how a task ended, in a word and its mark.
func taskOutcome(t gateway.TaskView) (string, outcomeMark) {
	switch {
	case t.Outcome == gateway.OutcomeInterrupted:
		// Its State is TaskFailed, which it is not.
		return locales.ActivityOutcomeInterrupted(), outcomeMark{col: pal.amberDot}
	case t.State == gateway.TaskStopped:
		return locales.ActivityOutcomeStopped(), outcomeMark{col: pal.ink3}
	case t.State == gateway.TaskFailed:
		return locales.ActivityOutcomeFailed(), outcomeMark{col: pal.red}
	case denied(t) && !strings.HasPrefix(lastText(t), "You allowed") && !allowedLater(t):
		return locales.ActivityOutcomeDenied(), outcomeMark{hollow: true}
	}
	return locales.ActivityOutcomeDone(), outcomeMark{col: pal.green}
}

// conversationsSheet lists a phone's conversations and tasks, newest
// first, what runs there on top: a click opens one in the thread.
func (a *app) conversationsSheet(id string) {
	history := mg.NewSignalFunc([]gateway.TaskView(nil), nil)
	readWhileShown(func() {
		a.async.Go(func() {
			tasks, err := a.api.History(a.ctx, gateway.HistoryQuery{Device: id, Limit: historyRows})
			if err == nil {
				a.post(func() { history.Set(tasks) })
			}
		})
	})
	cur := mg.NewMemo(func() threadRef { return a.threadRefOf(id) })
	rows := mg.NewMemoFunc(func() []historyEntry { return a.historyEntries(id, history.Get()) }, nil)
	mg.For(rows, func(e historyEntry) string { return e.ref.key() }, func(e historyEntry) {
		a.historyRow(id, e, cur)
	})
	mg.Row().Style(s.Justify(s.Center), s.MarginTop(sp2)).Children(func() {
		quietButton(locales.ThreadEarlier()).OnClick(func() { a.page.Set(pageActivity) })
	})
}

// historyEntries are the rows of a phone's conversations: what runs there,
// then History's tasks and the conversations that never had one, merged
// newest first; followed.
func (a *app) historyEntries(id string, tasks []gateway.TaskView) []historyEntry {
	var out []historyEntry
	seen := map[string]bool{}
	live := outcomeMark{col: pal.green, live: true}
	if t := taskOf(a.tasks.Get(), id); t != nil && running(t.State) {
		seen[t.ID] = true
		ref := threadRef{Task: t.ID}
		if conv := a.convOf(t.ID); conv != "" {
			ref = threadRef{Conv: conv}
		}
		out = append(out, historyEntry{ref, t.Title, locales.ThreadRunning() + " · " + nonEmpty(t.Agent, locales.AgentGeneric()), live})
	} else if st, ok := a.activeConv(id); ok {
		seen[st.TaskID] = true
		out = append(out, historyEntry{threadRef{Conv: st.ID}, firstLine(st.Task), locales.ThreadRunning() + " · Automan", live})
	}
	var unreached []operator.Status
	if a.pilotOn() {
		a.pilot.Get()
		unreached = a.opt.Pilot.Unreached(id)
	}
	now := time.Now()
	when := func(at time.Time) string { return dayLabel(at, now) + " " + at.Format("15:04") }
	for len(tasks) > 0 || len(unreached) > 0 {
		if len(unreached) > 0 && (len(tasks) == 0 || unreached[0].Started.After(tasks[0].Started)) {
			st := unreached[0]
			unreached = unreached[1:]
			word, _ := pilotEnd(st)
			out = append(out, historyEntry{threadRef{Conv: st.ID}, firstLine(st.Task), when(st.Started) + " · Automan · " + word,
				outcomeMark{col: pal.ink3}})
			continue
		}
		t := tasks[0]
		tasks = tasks[1:]
		if seen[t.ID] {
			continue
		}
		ref := threadRef{Task: t.ID}
		who := nonEmpty(t.Agent, locales.AgentGeneric())
		if conv := a.convOf(t.ID); conv != "" {
			ref = threadRef{Conv: conv}
			if st, ok := a.opt.Pilot.Conversation(conv); ok && st.Scheduled != nil {
				who = locales.ThreadScheduled()
			}
		}
		word, mark := taskOutcome(t)
		out = append(out, historyEntry{ref, t.Title, when(t.Started) + " · " + who + " · " + word, mark})
	}
	return out
}

// historyRow is a conversation or task of the phone in the sheet: its mark,
// which says how it went, its title, and when, by whom and how it went.
// The one the thread shows is filled.
func (a *app) historyRow(id string, e historyEntry, cur *mg.Memo[threadRef]) {
	on := func() bool { return cur.Get() == e.ref }
	mg.ButtonBase().Label(e.title).Style(historyStyle, s.When(on, historyOn)).OnClick(func() { a.pickThread(id, e.ref) }).Children(func() {
		mg.Box().Style(s.Width(8), s.Height(18), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			if e.mark.hollow {
				hollowDot()
			} else {
				dot(e.mark.col, func() bool { return e.mark.live })
			}
		})
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			mg.Text(e.title).Style(s.FontSize(fsSmall), s.SingleLine(true))
			mg.Text(e.meta).Style(caption, s.TextColor(pal.ink3), s.SingleLine(true))
		})
	})
}

var (
	historyStyle = s.Of(s.Gap(10), s.Align(s.Start), s.Justify(s.Start), s.Padding(sp2, 10), s.Radius(10), s.BorderWidth(1),
		s.BorderColor(pal.line), s.Background(pal.card), fade, s.Hover(s.Background(pal.bg3)))
	historyOn = s.Of(s.Background(pal.sel), s.Hover(s.Background(pal.sel)))
)
