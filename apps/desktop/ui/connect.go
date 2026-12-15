package ui

import (
	"context"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/agents"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/policy"
)

// agentList is the gateway's agents as last read (agentLister).
type agentList struct {
	List   []gateway.AgentView
	Loaded bool
	Err    error
}

func (l agentList) equal(o agentList) bool { return reflect.DeepEqual(l, o) }

// setupList is the agents on this computer as Options.AgentSetup last
// found them.
type setupList struct {
	List   []agents.Status
	Loaded bool
}

func (l setupList) equal(o setupList) bool { return reflect.DeepEqual(l, o) }

// agentChange is how the person's last change of an agent's settings
// went: under way, failed, or done with what it did.
type agentChange struct {
	busy    bool
	err     string
	done    bool
	res     agents.Result
	removed bool
}

// agentsShared is what Settings › Agents keeps that other screens read
// too: the gateway's agents (Ask Automan's mode menu, feedback), the
// agents on this computer and their changes (the sidebar's card, the
// thread's hint while none is connected), and the agent token made here.
type agentsShared struct {
	a *app

	gw    *mg.Signal[agentList]
	gwSeq int

	setup    *mg.Signal[setupList]
	setupSeq int
	finding  bool
	// changes are the person's changes of agents' settings, by agent.
	changes *mg.Signal[map[string]agentChange]
	// later is the card's Not now, until Automan starts again.
	later *mg.Signal[bool]

	// token is the agent token the person made here last; "" while it is
	// still Options.AgentToken. renewing: a new one is being made.
	token    *mg.Signal[string]
	renewing *mg.Signal[bool]

	// cards keeps what the person chose on an open first-connection card
	// (by need id), and left holds an unanswered card that timed out for
	// cardKept so the agent's next request keeps the person's choice.
	cards    map[string]agentCardChoice
	answered map[string]bool
	left     map[string]leftAgentCard
}

// cardKept is how long what the person chose on an unanswered
// first-connection card waits for the agent's next one.
const cardKept = 10 * time.Minute

type agentCardChoice struct {
	scope scopeChoice
	mode  *mg.Signal[policy.Mode]
}

type leftAgentCard struct {
	choice agentCardChoice
	at     time.Time
}

func (s *agentsShared) init(a *app) {
	*s = agentsShared{a: a,
		gw: mg.NewSignalFunc(agentList{}, agentList.equal), setup: mg.NewSignalFunc(setupList{}, setupList.equal),
		changes: mg.NewSignalFunc[map[string]agentChange](nil, nil), later: mg.NewSignal(false),
		token: mg.NewSignal(""), renewing: mg.NewSignal(false),
		cards: map[string]agentCardChoice{}, answered: map[string]bool{}, left: map[string]leftAgentCard{},
	}
}

// cardFor returns the signals for a first-connection card, reusing what the
// person chose on an unanswered card for the same agent that timed out within
// cardKept.
func (s *agentsShared) cardFor(n gateway.NeedView) agentCardChoice {
	if c, ok := s.cards[n.ID]; ok {
		return c
	}
	if prev, ok := s.left[n.Agent]; ok && n.Agent != "" {
		delete(s.left, n.Agent)
		if time.Since(prev.at) < cardKept {
			c := prev.choice
			c.scope.asked = n.Apps
			s.cards[n.ID] = c
			return c
		}
	}
	sc := newScopeChoice(gateway.Scope{Mode: gateway.ScopeEverything, Apps: n.Apps})
	sc.asked = n.Apps
	var m policy.Mode
	if n.ReadOnly {
		m = policy.ModeReadOnly
	}
	c := agentCardChoice{scope: sc, mode: mg.NewSignal(m)}
	s.cards[n.ID] = c
	return c
}

// cardAnswered marks a first-connection need as answered by the person so its
// choice is forgotten rather than carried over.
func (s *agentsShared) cardAnswered(n gateway.NeedView) {
	if newAgentNeed(n) {
		s.answered[n.ID] = true
		delete(s.cards, n.ID)
		delete(s.left, n.Agent)
	}
}

// cardsChanged tracks open first-connection needs across updates: cards the
// person left unanswered move to left for cardKept; cards they answered are
// forgotten.
func (s *agentsShared) cardsChanged(old, now []gateway.NeedView) {
	open := func(list []gateway.NeedView, id string) bool {
		return slices.ContainsFunc(list, func(n gateway.NeedView) bool { return n.ID == id })
	}
	for _, n := range old {
		if !newAgentNeed(n) || open(now, n.ID) {
			continue
		}
		c, shown := s.cards[n.ID]
		delete(s.cards, n.ID)
		if s.answered[n.ID] || !shown || n.Agent == "" {
			delete(s.answered, n.ID)
			continue
		}
		s.left[n.Agent] = leftAgentCard{choice: c, at: time.Now()}
	}
}

// readGateway reads the gateway's agents again, off the main thread.
func (s *agentsShared) readGateway() {
	al, ok := s.a.api.(agentLister)
	if !ok {
		return
	}
	a := s.a
	readOff(a, &s.gwSeq, func() agentList {
		ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
		defer cancel()
		list, err := al.Agents(ctx)
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		return agentList{list, true, err}
	}, s.gw.Set)
}

// agentsEvery is how often what shows the gateway's agents reads them
// again.
const agentsEvery = 5 * time.Second

// followGateway reads the gateway's agents while the component making it
// shows: now, every agentsEvery, and as first connections are asked or
// answered.
func (s *agentsShared) followGateway() {
	everyWhileShown(agentsEvery, s.readGateway)
	asks := func() int {
		n := 0
		for _, x := range s.a.needs.Get() {
			if newAgentNeed(x) {
				n++
			}
		}
		return n
	}
	mg.Watch(asks, func(n, prev int) {
		if n != prev {
			s.readGateway()
		}
	})
}

// findSetup finds the agents on this computer again, off the main thread,
// unless a look or a change is under way.
func (s *agentsShared) findSetup() {
	setup := s.a.opt.AgentSetup
	if setup == nil || s.finding || s.anyBusy() {
		return
	}
	a := s.a
	s.finding = true
	s.setupSeq++
	seq := s.setupSeq
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
		defer cancel()
		list := setup.Find(ctx)
		a.post(func() {
			s.finding = false
			if seq == s.setupSeq {
				s.setup.Set(setupList{list, true})
			}
		})
	})
}

func (s *agentsShared) anyBusy() bool {
	for _, c := range s.changes.Peek() {
		if c.busy {
			return true
		}
	}
	return false
}

// change is the agent's last change, followed.
func (s *agentsShared) change(id string) agentChange { return s.changes.Get()[id] }

func (s *agentsShared) setChange(id string, c agentChange) {
	m := maps.Clone(s.changes.Peek())
	if m == nil {
		m = map[string]agentChange{}
	}
	m[id] = c
	s.changes.Set(m)
}

// changeAgent connects an agent, or removes Automan from it, off the main
// thread. Only a click of the person's does this.
func (a *app) changeAgent(id string, remove bool) {
	ag := &a.agents
	setup := a.opt.AgentSetup
	if setup == nil || ag.changes.Peek()[id].busy {
		return
	}
	ag.setChange(id, agentChange{busy: true})
	name := id
	for _, st := range ag.setup.Peek().List {
		if st.ID == id {
			name = st.Name
		}
	}
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 90*time.Second)
		defer cancel()
		var res agents.Result
		var err error
		if remove {
			res, err = setup.Remove(ctx, id)
		} else {
			res, err = setup.Connect(ctx, id)
		}
		list := setup.Find(ctx)
		a.post(func() {
			ag.setupSeq++ // a Find started before the change reads the old state
			ag.finding = false
			ag.setup.Set(setupList{list, true})
			if err != nil {
				ag.setChange(id, agentChange{err: err.Error()})
				return
			}
			ag.setChange(id, agentChange{done: true, res: res, removed: remove})
			switch {
			case res.ByHand != "":
				// Windows would not open the extension in the app: show it,
				// for the person to drag there.
				a.reveal(res.ByHand)
				a.toast(locales.ConnectToastByHand(name))
			case res.Opened != "":
				a.toast(locales.ConnectToastOpened(name))
			case !remove:
				a.toast(locales.ConnectToastConnected(name))
			}
		})
	})
}

// agentsConnected reports, followed, whether some agent can reach
// Automan: its settings have Automan, or one has connected (it is in the
// gateway's list of agents, runs a task, or ran one in Activity).
func (a *app) agentsConnected() bool {
	if slices.ContainsFunc(a.agents.setup.Get().List, func(st agents.Status) bool { return st.State != agents.NotConnected }) {
		return true
	}
	if len(a.agents.gw.Get().List) > 0 {
		return true
	}
	if slices.ContainsFunc(a.tasks.Get(), func(t gateway.TaskView) bool { return t.Agent != "" }) {
		return true
	}
	return slices.ContainsFunc(a.history.Get(), func(t gateway.TaskView) bool { return t.Agent != "" })
}

// foundAgents are the agents on this computer.
func foundAgents(list []agents.Status) []agents.Status {
	var out []agents.Status
	for _, st := range list {
		if st.Found || st.State != agents.NotConnected {
			out = append(out, st)
		}
	}
	return out
}

// setupEvery is how often Connect an agent looks for the agents again,
// and setupCardEvery the sidebar's card.
const (
	setupEvery     = 10 * time.Second
	setupCardEvery = 30 * time.Second
)

// setupRow is an agent of Connect an agent's list with how its last
// change went, and whether its row is the last.
type setupRow struct {
	st   agents.Status
	ch   agentChange
	last bool
}

// connectAgents is the Connect an agent part of Settings › Agents: the
// agents on this computer, each with Connect or Remove, then the commands
// to add one by hand.
func (a *app) connectAgents() {
	ag := &a.agents
	byHand := mg.NewSignal(false)
	if a.opt.AgentSetup != nil {
		everyWhileShown(setupEvery, ag.findSetup)
	}
	mg.Column().Style(s10gap).Label(locales.ConnectTitle()).Children(func() {
		intro := locales.ConnectIntro()
		if a.opt.AgentSetup == nil {
			intro = locales.ConnectIntroByHand()
		}
		settingsHeading(locales.ConnectTitle(), intro)
		if a.opt.AgentSetup != nil {
			rows := mg.NewMemoFunc(func() []setupRow {
				found := foundAgents(ag.setup.Get().List)
				ch := ag.changes.Get()
				out := make([]setupRow, len(found))
				for i, st := range found {
					out[i] = setupRow{st, ch[st.ID], i == len(found)-1}
				}
				return out
			}, func(x, y []setupRow) bool { return reflect.DeepEqual(x, y) })
			type shown int
			const (
				looking shown = iota
				none
				some
			)
			mg.DynamicOn(func() shown {
				switch {
				case !ag.setup.Get().Loaded:
					return looking
				case len(rows.Get()) == 0:
					return none
				}
				return some
			}, func(sh shown) {
				switch sh {
				case looking:
					mg.Text(locales.ConnectLooking()).Style(secondary, s.Padding(10, 0))
				case none:
					a.noAgents()
				default:
					group().Label(locales.ConnectFoundLabel()).Children(func() {
						mg.For(rows, func(r setupRow) string { return r.st.ID }, a.agentRow)
					})
				}
			})
			missing := func() string {
				l := ag.setup.Get()
				var names []string
				for _, st := range l.List {
					if !st.Found && st.State == agents.NotConnected {
						names = append(names, st.Name)
					}
				}
				if !l.Loaded || len(names) == 0 || len(rows.Get()) == 0 {
					return ""
				}
				return locales.ConnectNotHere(joinAnd(names))
			}
			mg.Show(func() bool { return missing() != "" }, func() {
				mg.Text(missing).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
			})
			label := func() string { return byHandLabel(byHand.Get()) }
			mg.ButtonBase().Label(label).Group().Style(s.AlignSelf(s.Start)).OnClick(func() { byHand.Set(!byHand.Peek()) }).
				Children(func() { mg.Text(label).Style(linkText) })
			mg.Show(byHand, a.byHandCommands)
			return
		}
		a.byHandCommands()
	})
}

var s10gap = s.Gap(10)

// byHandCommands are the commands to add Automan to an agent by hand.
func (a *app) byHandCommands() {
	cmd := agentCommand()
	group().Children(func() {
		commandBlock("Claude Code", locales.ConnectClaudeHint(), "claude mcp add --scope user automan -- "+cmd,
			locales.RemoteCommandLabel(), locales.ConnectCopyClaude(), false)
		commandBlock(locales.ConnectOtherTitle(), locales.ConnectOtherHint(), cmd,
			locales.ConnectCommandLabel(), locales.ConnectCopyOther(), true)
	})
}

func byHandLabel(open bool) string {
	if open {
		return locales.ConnectByHandHide()
	}
	return locales.ConnectByHand()
}

// agentRow is an agent on this computer: its name, whether it has Automan,
// the button that changes that, and how its last change went.
func (a *app) agentRow(r setupRow) {
	st, ch := r.st, r.ch
	groupRow(mg.Column().Style(s.Gap(6), s.Justify(s.Center)).Label(st.Name), r.last).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			appIcon(st.Name, 32, rControl, 14, agentColor(st.ID))
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(st.Name).Style(s.FontWeight(fwMedium))
				line := mg.Text(agentLine(st)).Style(secondary, s.LineHeight(1.4))
				if st.Problem != "" {
					line.Style(s.TextColor(pal.red))
				}
			})
			remove := func() {
				button(locales.ConnectRemove(), btnOpt{}).Label(locales.ConnectRemoveLabel(st.Name)).
					Tooltip(locales.ConnectRemoveTip(tildePath(st.Settings))).OnClick(func() { a.changeAgent(st.ID, true) })
			}
			switch {
			case ch.busy:
				mg.Spinner().Style(s.FontSize(16)).Label(locales.ConnectWorking(st.Name))
			case st.Manual || st.Problem != "" || st.Extension:
				// Only the agent's app removes or turns on its extension.
			case st.State == agents.Connected:
				remove()
			case st.State == agents.Outdated:
				mg.Row().Style(s.Gap(sp2)).Children(func() {
					remove()
					button(locales.ConnectUpdate(), btnOpt{kind: btnPrimary}).Label(locales.ConnectUpdateLabel(st.Name)).
						Tooltip(locales.ConnectTip(tildePath(st.Settings))).OnClick(func() { a.changeAgent(st.ID, false) })
				})
			default:
				button(locales.ConnectConnect(), btnOpt{kind: btnPrimary}).Label(locales.ConnectConnectLabel(st.Name)).
					Tooltip(connectTip(st)).OnClick(func() { a.changeAgent(st.ID, false) })
			}
		})
		if st.Problem != "" && !st.Manual && st.Settings != "" {
			linkButton(locales.ConnectShowFile()).Label(locales.ConnectShowFileLabel(st.Name)).Style(s.MarginLeft(44), s.AlignSelf(s.Start)).
				OnClick(func() { a.reveal(st.Settings) })
		}
		switch res := ch.res; {
		case ch.err != "":
			mg.Text(locales.ConnectFailed(ch.err)).Style(s.FontSize(fsSmall), s.TextColor(pal.red), s.PaddingLeft(44)).Role(mg.RoleStatus)
		case ch.done && !((res.Opened != "" || res.ByHand != "") && st.State == agents.Connected):
			mg.Column().Style(s.Gap(4), s.PaddingLeft(44)).Children(func() {
				mg.Text(doneLine(st, res, ch.removed)).Style(secondary).Role(mg.RoleStatus)
				if res.ByHand != "" {
					a.showBundle(res.ByHand)
				}
				if len(res.Backups) > 0 {
					path := res.Backups[len(res.Backups)-1]
					mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
						mg.Text(locales.ConnectKeptCopy()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
						linkButton(locales.ConnectShowCopy()).Label(locales.ConnectShowCopyLabel(st.Name)).OnClick(func() { a.reveal(path) })
					})
				}
			})
		}
	})
}

// showBundle is the link that shows Automan's extension, which Automan left
// for the person to drag into the agent's app, in File Explorer again.
func (a *app) showBundle(path string) {
	linkButton(locales.ConnectShowBundle(filepath.Base(path))).Style(s.AlignSelf(s.Start)).OnClick(func() { a.reveal(path) })
}

// connectTip says what Connect does for an agent.
func connectTip(st agents.Status) string {
	if st.Opens {
		return locales.ConnectTipOpens(st.Name)
	}
	return locales.ConnectTip(tildePath(st.Settings))
}

// agentLine is an agent's second line: whether it has Automan, and what is
// wrong with it.
func agentLine(st agents.Status) string {
	switch {
	case st.Problem != "" && st.Manual:
		return locales.ConnectManual()
	case st.Problem != "":
		return locales.ConnectProblem(st.Problem)
	case st.Extension && st.State == agents.Connected:
		return locales.ConnectStateExtension(st.Name)
	case st.State == agents.Connected:
		return locales.ConnectStateConnected()
	case st.State == agents.Outdated:
		switch st.Why {
		case agents.WhyOff:
			return locales.ConnectWhyOff(st.Name)
		case agents.WhyMissing:
			return locales.ConnectWhyMissing()
		case agents.WhyOtherAutoman:
			return locales.ConnectWhyOtherAutoman()
		case agents.WhySkill:
			return locales.ConnectWhySkill()
		}
		return locales.ConnectWhyOther(st.Command)
	}
	return locales.ConnectStateNotConnected()
}

// doneLine says what a change did and what the person does next.
func doneLine(st agents.Status, res agents.Result, removed bool) string {
	if res.ByHand != "" {
		return locales.ConnectDoneByHand(st.Name, filepath.Base(res.ByHand))
	}
	if res.Opened != "" {
		return locales.ConnectDoneOpened(st.Name)
	}
	if removed {
		if res.Restart == agents.RestartApp {
			return locales.ConnectRemovedRestart(st.Name)
		}
		return locales.ConnectRemoved()
	}
	switch res.Restart {
	case agents.RestartApp:
		return locales.ConnectDoneRestart(st.Name)
	case agents.RestartSession:
		return locales.ConnectDoneSession(st.Name)
	}
	return locales.ConnectDoneNow(st.Name)
}

// agentURLs are where to get the agents the card suggests to a person who
// has none.
var agentURLs = []struct{ id, name, url string }{
	{"claude-code", "Claude Code", "https://claude.com/product/claude-code"},
	{"claude-desktop", "Claude Desktop", "https://claude.com/download"},
}

// noAgents is Connect an agent without an agent on this computer: where to
// get one.
func (a *app) noAgents() {
	c := mg.Current()
	group().Style(s.Gap(sp3), s.Padding(sp4)).Children(func() {
		mg.Text(locales.ConnectNoneFound()).Style(s.FontSize(fsSmall), s.LineHeight(1.4))
		mg.Row().Style(s.Gap(sp2), s.Wrap(true)).Children(func() {
			for _, g := range agentURLs {
				button(locales.ConnectGet(g.name), btnOpt{small: true}).OnClick(func() { openURL(c, g.url, func(error) {}) })
			}
		})
		var others []string
		for _, st := range a.agents.setup.Peek().List {
			if st.ID != agentURLs[0].id && st.ID != agentURLs[1].id {
				others = append(others, st.Name)
			}
		}
		if len(others) > 0 {
			mg.Text(locales.ConnectAlsoWorks(joinAnd(others))).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
		}
	})
}

// agentColor is an agent's icon color.
func agentColor(id string) string {
	switch id {
	case "claude-code", "claude-desktop":
		return "#c96442"
	case "codex":
		return "#10a37f"
	case "cursor":
		return "#26251e"
	case "vscode":
		return "#0078d4"
	case "windsurf":
		return "#0b8f75"
	case "gemini":
		return "#4285f4"
	case "copilot":
		return "#24292f"
	}
	return "#5450d6"
}

// The sidebar's card: none, an agent whose entry starts nothing that
// works, no agent found, one, or several.
type cardKind int

const (
	cardNone cardKind = iota
	cardBroken
	cardNoAgent
	cardOne
	cardMany
)

// cardShown is what the sidebar's card shows, and of which agent.
type cardShown struct {
	kind cardKind
	id   string
}

// agentCard is the sidebar's card while no agent can reach Automan: the
// agents found here to connect, where to get one when there is none, or an
// agent whose entry no longer starts Automan.
func (a *app) agentCard() {
	if a.opt.AgentSetup == nil {
		return
	}
	ag := &a.agents
	everyWhileShown(setupCardEvery, ag.findSetup)
	_, canList := a.api.(agentLister)
	if canList {
		// The gateway's agents count too (one added by hand under another
		// name): wait for its list before suggesting one.
		ag.readGateway()
	}
	shown := func() cardShown {
		setup := ag.setup.Get()
		if !setup.Loaded || ag.later.Get() || a.page.Get() == pageSettings && a.settingsSec.Get() == secAgents {
			return cardShown{}
		}
		if canList && !ag.gw.Get().Loaded {
			return cardShown{}
		}
		for _, st := range setup.List {
			if st.State == agents.Outdated && st.Why == agents.WhyMissing && st.Problem == "" {
				return cardShown{cardBroken, st.ID}
			}
		}
		if a.agentsConnected() {
			return cardShown{}
		}
		switch found := foundAgents(setup.List); len(found) {
		case 0:
			return cardShown{kind: cardNoAgent}
		case 1:
			return cardShown{cardOne, found[0].ID}
		}
		return cardShown{kind: cardMany}
	}
	mg.DynamicOn(shown, a.agentCardOf)
}

// agentCardOf is the card of what shows.
func (a *app) agentCardOf(sh cardShown) {
	ag := &a.agents
	status := func() agents.Status {
		for _, st := range ag.setup.Peek().List {
			if st.ID == sh.id {
				return st
			}
		}
		return agents.Status{ID: sh.id, Name: sh.id}
	}
	later := func() { ag.later.Set(true) }
	choose := func(label string) {
		mg.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			button(label, btnOpt{kind: btnPrimary, small: true}).OnClick(func() { a.openSettings(secAgents) })
			quietButton(locales.ConnectCardLater()).OnClick(later)
		})
	}
	switch sh.kind {
	case cardBroken:
		st := status()
		title := locales.ConnectCardBroken(st.Name)
		sideCard(title, func() {
			cardHead(title)
			mg.Text(agentLine(st)).Style(secondary)
			a.cardButtons(st, locales.ConnectFix(), locales.ConnectFixLabel(st.Name))
		})
	case cardNoAgent:
		sideCard(locales.ConnectTitle(), func() {
			cardHead(locales.ConnectTitle())
			mg.Text(locales.ConnectCardNone()).Style(secondary)
			choose(locales.ConnectCardGet())
		})
	case cardOne:
		st := status()
		sideCard(locales.ConnectTitle(), func() {
			cardHead(locales.ConnectTitle())
			mg.Text(locales.ConnectCardFoundOne(st.Name)).Style(secondary)
			// What the last change said: why it failed, or to install or
			// drag the extension in the agent's app.
			type said struct{ err, line, bundle string }
			mg.DynamicOn(func() said {
				ch := ag.changes.Get()[st.ID]
				switch res := ch.res; {
				case ch.err != "":
					return said{err: ch.err}
				case ch.done && (res.Opened != "" || res.ByHand != ""):
					return said{line: doneLine(st, res, false), bundle: res.ByHand}
				}
				return said{}
			}, func(sd said) {
				switch {
				case sd.err != "":
					mg.Text(locales.ConnectFailed(sd.err)).Style(s.FontSize(fsSmall), s.TextColor(pal.red)).Role(mg.RoleStatus)
				case sd.line != "":
					mg.Text(sd.line).Style(secondary).Role(mg.RoleStatus)
					if sd.bundle != "" {
						a.showBundle(sd.bundle)
					}
				}
			})
			a.cardButtons(st, locales.ConnectConnectLabel(st.Name), locales.ConnectConnectLabel(st.Name))
		})
	case cardMany:
		sideCard(locales.ConnectTitle(), func() {
			cardHead(locales.ConnectTitle())
			mg.Text(func() string {
				found := foundAgents(ag.setup.Get().List)
				names := make([]string, len(found))
				for i, st := range found {
					names[i] = st.Name
				}
				return locales.ConnectCardFound(joinAnd(names))
			}).Style(secondary)
			choose(locales.ConnectCardChoose())
		})
	}
}

func cardHead(title string) {
	mg.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
		mg.Icon(icPlug).Style(s.FontSize(iconBody), s.TextColor(pal.accentInk))
		mg.Text(title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0))
	})
}

// cardButtons are the card's button that connects one agent, and Not now.
func (a *app) cardButtons(st agents.Status, text, label string) {
	ag := &a.agents
	mg.Row().Style(s10gap, s.Align(s.Center), s.Wrap(true)).Children(func() {
		mg.Show(func() bool { return ag.change(st.ID).busy }, func() {
			mg.Spinner().Style(s.FontSize(16)).Label(locales.ConnectWorking(st.Name))
		}, func() {
			button(text, btnOpt{kind: btnPrimary, small: true}).Label(label).Tooltip(connectTip(st)).
				OnClick(func() { a.changeAgent(st.ID, false) })
			quietButton(locales.ConnectCardLater()).OnClick(func() { ag.later.Set(true) })
		})
	})
}

// commandBlock shows a command under a title and a hint, with a button
// that copies it; label names the command and copyLabel the button. It is
// a row of a group, the last one when last is set.
func commandBlock(title, hint, cmd, label, copyLabel string, last bool) {
	c := mg.Current()
	commandRow(title, hint, cmd, label, last, func() {
		button("", btnOpt{small: true, icon: icCopy, label: copyLabel}).OnClick(func() { copyText(c, cmd, locales.RemoteCopiedCommand()) })
	})
}

// commandRow is a row of a group with a command: a title and a hint with
// buttons at the end, then the command as shown.
func commandRow[V mg.StringValue](title, hint string, shown V, label string, last bool, buttons func()) {
	groupRow(mg.Column().Style(s.Gap(sp2)), last).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				mg.Text(title).Style(s.FontWeight(fwMedium))
				mg.Text(hint).Style(secondary, s.LineHeight(1.4))
			})
			buttons()
		})
		mg.Text(shown).Style(commandText).Selectable().Label(label)
	})
}

var commandText = s.Of(s.Font("monospace"), s.FontSize(fsCaption), s.LineHeight(1.5), s.Padding(10, sp3), s.Radius(rControl),
	s.Background(pal.bg), s.BorderWidth(1), s.BorderColor(pal.line))
