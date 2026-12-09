package ui

import (
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
)

// historyRead is a phone's tasks from History, read off the main thread
// while its conversations show.
type historyRead struct {
	tasks []gateway.TaskView
	at    time.Time
	busy  bool
}

// historyRows are the conversations the sheet lists; History has older
// ones.
const historyRows = 30

// phoneHistory is a phone's ended tasks, newest first, read again when
// they are older than a few seconds.
func (a *app) phoneHistory(device string) []gateway.TaskView {
	st := &a.right
	if st.history == nil {
		st.history = map[string]*historyRead{}
	}
	h := st.history[device]
	if h == nil {
		h = &historyRead{}
		st.history[device] = h
	}
	if !h.busy && time.Since(h.at) > 5*time.Second {
		h.busy = true
		go func() {
			tasks, err := a.api.History(a.ctx, gateway.HistoryQuery{Device: device, Limit: historyRows})
			a.post(func() {
				h.busy, h.at = false, time.Now()
				if err == nil {
					h.tasks = tasks
				}
			})
		}()
	}
	return h.tasks
}

// conversationsSheet lists a phone's conversations and tasks, newest
// first, what runs there on top: a click opens one in the thread.
func (a *app) conversationsSheet(c *mg.Context, d gateway.DeviceView) {
	p := pal(c)
	id := d.Info.ID
	cur := a.threadRefOf(id)
	live := func() string { dot(c, p.green, true); return "" }
	seen := map[string]bool{}
	if t := a.taskOf(id); t != nil && running(t.State) {
		seen[t.ID] = true
		ref := threadRef{Task: t.ID}
		if conv := a.convOf(t.ID); conv != "" {
			ref = threadRef{Conv: conv}
		}
		meta := locales.ThreadRunning() + " · " + nonEmpty(t.Agent, locales.AgentGeneric())
		a.historyRow(c, d, ref, cur, t.Title, live, func(string) string { return meta })
	} else if s, ok := a.activeConv(id); ok {
		seen[s.TaskID] = true
		meta := locales.ThreadRunning() + " · Automan"
		a.historyRow(c, d, threadRef{Conv: s.ID}, cur, firstLine(s.Task), live, func(string) string { return meta })
	}
	// History's tasks and the conversations that never had one, merged
	// newest first.
	tasks := a.phoneHistory(id)
	var unreached []operator.Status
	if a.pilotOn() {
		unreached = a.opt.Pilot.Unreached(id)
	}
	for len(tasks) > 0 || len(unreached) > 0 {
		if len(unreached) > 0 && (len(tasks) == 0 || unreached[0].Started.After(tasks[0].Started)) {
			a.unreachedRow(c, d, cur, unreached[0])
			unreached = unreached[1:]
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
			if s, ok := a.opt.Pilot.Conversation(conv); ok && s.Scheduled != nil {
				who = locales.ThreadScheduled()
			}
		}
		when := dayLabel(t.Started, c.Now()) + " " + t.Started.Format("15:04")
		a.historyRow(c, d, ref, cur, t.Title, func() string { word, _ := outcome(c, t); return word },
			func(word string) string { return when + " · " + who + " · " + word })
	}
	mg.Row(c).Justify(mg.Center).Margin(sp2, 0, 0, 0).Children(func() {
		if quietButton(c, locales.ThreadEarlier()).Clicked() {
			a.page = pageActivity
		}
	})
}

// unreachedRow is a conversation of Automan's that ended before it reached
// the phone, which History does not list.
func (a *app) unreachedRow(c *mg.Context, d gateway.DeviceView, cur threadRef, s operator.Status) {
	p := pal(c)
	when := dayLabel(s.Started, c.Now()) + " " + s.Started.Format("15:04")
	word, _ := pilotEnd(s)
	a.historyRow(c, d, threadRef{Conv: s.ID}, cur, firstLine(s.Task), func() string { dot(c, p.ink3, false); return word },
		func(word string) string { return when + " · Automan · " + word })
}

// historyRow is a conversation or task of the phone in the sheet: its mark,
// which says how it went, its title, and when, by whom and how it went.
// The one the thread shows is filled.
func (a *app) historyRow(c *mg.Context, d gateway.DeviceView, ref, cur threadRef, title string, mark func() string, meta func(word string) string) {
	p := pal(c)
	row := mg.ButtonBase(c.Key("hist-"+ref.key())).Gap(10).AlignItems(mg.Start).Justify(mg.Start).Padding(sp2, 10).Radius(10).
		Border(1, p.line).Background(p.card).Label(title)
	switch {
	case ref == cur:
		row.Background(p.sel)
	case row.Hovered():
		row.Background(p.bg3)
	}
	if row.Clicked() {
		a.pickThread(d.Info.ID, ref)
	}
	row.Children(func() {
		var word string
		mg.Box(c).Size(8, 18).Center().Shrink(0).Children(func() { word = mark() })
		mg.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			mg.Text(c, title).FontSize(fsSmall).SingleLine()
			mg.Text(c, meta(word)).FontSize(fsCaption).TextColor(p.ink3).SingleLine()
		})
	})
}
