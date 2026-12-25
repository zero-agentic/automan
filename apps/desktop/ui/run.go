package ui

import (
	"context"
	"errors"
	"log"
	"os"
	"reflect"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/ai"
	"github.com/zero-agentic/automan/harness/models"
	"github.com/zero-agentic/automan/internal/egress"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/secret"
	"github.com/zero-agentic/automan/internal/video"
)

type page int

const (
	pagePhones page = iota
	pageActivity
	pageSettings
	pageAddPhone
	pageTasks
	pageDatasets
	pageNeeds
)

// allPhones is the sidebar row that shows every phone.
const allPhones = "\x00all"

// gwView is what the gateway shows the client. watch reads it off the
// main thread and load puts it in app.gw on the main thread, keyed, so
// that the rows of what did not change wake nothing.
type gwView struct {
	// Loaded is false until the first read.
	Loaded  bool
	Devices []gateway.DeviceView
	Tasks   []gateway.TaskView
	Needs   []gateway.NeedView
}

func deviceKey(d gateway.DeviceView) string { return d.Info.ID }
func taskKey(t gateway.TaskView) string     { return t.ID }
func needKey(n gateway.NeedView) string     { return n.ID }

// app is the client. What its windows show is in signals and stores,
// written on the main thread only: in handlers, and in functions given to
// post, which goroutines use. A screen's own passing state (a field being
// typed, a menu open) is the screen's, made in its component; app keeps
// what several windows, the menus or the tray read.
type app struct {
	api gateway.API
	opt Options
	ctx context.Context
	end context.CancelFunc

	main *mygo.Window
	// mainCtx is the main window's context, once its view has run: for
	// toasts from what posts.
	mainCtx *mg.Context

	// gw is the gateway's view, and devices, tasks and needs its parts.
	// Views read the parts; code that acts reads them with Peek.
	gw      *mg.Store[gwView]
	devices *mg.Store[[]gateway.DeviceView]
	tasks   *mg.Store[[]gateway.TaskView]
	needs   *mg.Store[[]gateway.NeedView]

	// settings are the client's settings (Options.Settings), which
	// Settings changes, and providers the models they pick from.
	settings  *mg.Store[Settings]
	providers *models.Store

	// link is what adding and connecting phones keeps (addphone.go),
	// and phone what the Phone screen, mirrors and phone windows keep (phone.go).
	link  *linkState
	phone *phoneShared

	// jobs are the batch tasks (jobs.go), sched the scheduled tasks
	// (schedules.go), compose the Send task form (sendtask.go), history
	// the finished tasks as Activity last read them (activity.go),
	// recPlaying the recording currently playing in Activity, and media
	// the step screenshots loaded (stepshot.go).
	jobs       jobsShared
	rpa        *rpaShared
	sched      schedShared
	compose    *sendForm
	history    *mg.Signal[[]gateway.TaskView]
	recPlaying *recPlayer
	media      mediaCache

	// datasets are the runner's datasets as last read (readDatasets), and
	// datasetShown the one Datasets shows.
	datasets     *mg.Signal[datasetList]
	datasetShown *mg.Signal[string]

	// settingsSec is the section Settings shows, and agentTab the part of
	// its Agents section: other screens open Settings at one.
	settingsSec *mg.Signal[settingsSection]
	agentTab    *mg.Signal[int]
	// Settings › Phones (settingsphones.go): the phone shown, "" for All
	// phones, its tab, and the list's search and filter.
	phoneSel    *mg.Signal[string]
	phonePage   *mg.Signal[int]
	phoneQuery  *mg.Signal[string]
	phoneFilter *mg.Signal[int]
	// settingsSeq counts the changes of the settings (changeSettings), and
	// setq takes those the gateway keeps to it.
	settingsSeq int
	setq        settingsQueue
	// What parts of Settings keep for other screens too: the providers'
	// state, the gateway's agents and those on this computer, the skills
	// and agent definitions, and the rules.
	prov   provShared
	agents agentsShared
	kit    kitShared
	safety safetyShared

	// page is the main window's page, and sel the phone it shows, or
	// allPhones. needsShown is the task Needs you shows alone,
	// needsPhones for what phones ask outside tasks, "" for all.
	page       *mg.Signal[page]
	sel        *mg.Signal[string]
	needsShown *mg.Signal[string]

	// pilot counts the changes the runner of Automan's own agent told
	// (Options.BindRedraw): what reads Pilot in a binding reads it first.
	// right is the right panel's (panelstate.go), drafts what the person
	// writes to each conversation (drafts.go), and oneByOne One by one
	// while the person goes through it (queue.go).
	pilot    *mg.Signal[int]
	right    *panelState
	drafts   map[string]*draft
	oneByOne *mg.Signal[*needQueue]

	// shortcut is the Stop all shortcut registered, and keys the keys the
	// desktop bound to it where it binds them (Wayland), once keysTold.
	shortcut string
	keys     *mg.Signal[string]
	keysTold *mg.Signal[bool]

	seenNeed map[string]bool // needs the client has seen, to open and notify once
	// notices take back the notification that went out for a need, and
	// sendNotice sends one and returns what takes it back, nil where there
	// are none; tests replace it. floats says the floating panel stays over
	// the other windows (panelFloats).
	notices    map[string]func()
	sendNotice func(o mygo.NotificationOptions) func()
	floats     bool

	// panel is the floating approval panel, and float what it shows
	// (panel.go); tray is the menu bar icon, and flyout its window
	// (flyout.go).
	panel  *mygo.Window
	float  *floatState
	tray   *mygo.Tray
	flyout *mygo.Window
	// front says the main window is in front: shown, not minimized, with
	// the keyboard (frontChanged).
	front *mg.Signal[bool]
	// upd is Automan's updates (update.go), and fb Send Feedback
	// (feedback.go).
	upd *updateState
	fb  *feedbackForm

	quitting  bool
	focused   bool // the main window has the keyboard
	shownOnce bool // the main window has shown (Options.Hidden)
	docked    bool // a hidden-started app has its Dock icon (regularApp)

	callMu    sync.Mutex
	callQueue map[string]chan func()

	postMu   sync.Mutex
	postWin  *mygo.Window // the main window, once ready made it; post waits for it
	early    []func()     // posts made before that
	postHook func(func()) // tests run posted functions themselves
	async    goroutines   // work whose result comes back through post

	awake   func(on bool) // keeps the computer awake while agent tasks run; tests replace it
	awakeOn bool
	// exportTo is where exports go and reveal shows an exported file;
	// tests replace them.
	exportTo func() (string, error)
	reveal   func(path string)
	// checkRoute is egress.Check; tests replace it.
	checkRoute func(ctx context.Context, m egress.Mode, raw, target string) egress.Result
	// openDialog and saveDialog are the system's dialogs
	// (mygo.Dialog.Open and Save) when nil; tests replace them.
	openDialog func(mygo.OpenDialogOptions) ([]string, error)
	saveDialog func(mygo.SaveDialogOptions) (string, error)

	videoErr error
}

// Run starts the client and returns when it quits. It owns the main
// thread, as MyGo's App.Run does.
func Run(api gateway.API, opt Options) error {
	a := newApp(api, opt)
	if opt.BindShow != nil {
		opt.BindShow(func() { a.post(a.showMain) })
	}
	if opt.BindRedraw != nil {
		opt.BindRedraw(func() { a.post(a.pilotChanged) })
	}
	if opt.BindSetAsk != nil {
		opt.BindSetAsk(func(ctx context.Context, model string, l ai.ThinkingLevel) error {
			if !a.onMain(ctx, func() { a.setAsk(model, l) }) {
				return errClosing
			}
			return nil
		})
	}
	if !mygo.App.IsPackaged() {
		// A packaged app keeps the name its bundle was built with.
		mygo.App.SetName("Automan")
	}
	if opt.Version != "" {
		mygo.App.SetVersion(opt.Version)
	}
	switch opt.Theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	}
	if opt.Hidden && runtime.GOOS == "darwin" {
		// No Dock icon until the window first shows.
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.takeNoticesBack(nil)
	})
	mygo.App.OnWindowAllClosed(func() {}) // closing the window keeps the gateway in the menu bar
	mygo.App.OnActivate(func(bool) { a.showMain() })
	mygo.App.OnNotificationClick(func(id string) { a.openNeed(id) })
	mygo.App.WhenReady(a.ready)
	err := mygo.App.Run()
	a.shutdown()
	return err
}

func newApp(api gateway.API, opt Options) *app {
	if opt.PINs == nil {
		opt.PINs = &secret.Memory{}
	}
	if opt.Auth == nil {
		opt.Auth = &secret.Memory{}
	}
	ctx, end := context.WithCancel(context.Background())
	start := pagePhones
	switch opt.StartPage {
	case "activity":
		start = pageActivity
	case "settings":
		start = pageSettings
	case "add-phone":
		start = pageAddPhone
	}
	s := DefaultSettings()
	if opt.Settings != nil {
		s = opt.Settings.clone()
	}
	providers := opt.Providers
	if providers == nil {
		providers, _ = models.Open("", nil)
	}
	a := &app{
		api: api, opt: opt, ctx: ctx, end: end,
		pilot: mg.NewSignal(0), right: newPanelState(), drafts: map[string]*draft{},
		oneByOne: mg.NewSignal[*needQueue](nil),
		gw:       mg.NewStore(gwView{}),
		settings: mg.NewStore(s), providers: providers,
		datasets: mg.NewSignalFunc(datasetList{}, datasetList.equal), datasetShown: mg.NewSignal(""),
		page: mg.NewSignal(start), sel: mg.NewSignal(""), needsShown: mg.NewSignal(""),
		keys: mg.NewSignal(""), keysTold: mg.NewSignal(false),
		settingsSec: mg.NewSignal(secSafety), agentTab: mg.NewSignal(tabConnected), phoneSel: mg.NewSignal(""), phonePage: mg.NewSignal(0), phoneQuery: mg.NewSignal(""), phoneFilter: mg.NewSignal(0),
		seenNeed: map[string]bool{}, notices: map[string]func(){}, floats: true,
		callQueue: map[string]chan func(){},
		awake:     keepAwake, exportTo: exportFolder, reveal: revealFile, checkRoute: egress.Check,
		link:  newLinkState(api),
		float: newFloatState(), front: mg.NewSignal(false), upd: newUpdateState(), fb: newFeedbackForm(),
	}
	a.sendNotice = a.systemNotice
	a.phone = newPhoneShared(a)
	a.devices = a.gw.Field(func(v *gwView) *[]gateway.DeviceView { return &v.Devices })
	a.tasks = a.gw.Field(func(v *gwView) *[]gateway.TaskView { return &v.Tasks })
	a.needs = a.gw.Field(func(v *gwView) *[]gateway.NeedView { return &v.Needs })
	a.jobs.init(a)
	a.rpa = newRPAShared()
	a.sched.init()
	a.compose = newSendForm()
	a.history = mg.NewSignalFunc([]gateway.TaskView(nil), func(x, y []gateway.TaskView) bool { return reflect.DeepEqual(x, y) })
	a.prov.init(a)
	a.agents.init(a)
	a.kit.init(a)
	a.safety.init(a)
	return a
}

func (a *app) ready() {
	keepRunning()
	// Load FFmpeg now, so a missing one is reported at start rather than
	// as the first mirror opens.
	if err := video.Load(); err != nil {
		a.videoErr = err
		a.logWarn("automan: could not load FFmpeg", "err", err)
	}
	// Read the views before the window shows, so its first frame has the
	// phones rather than an empty sidebar; watch keeps them current.
	devs := a.api.Devices()
	a.setBackgrounds(a.readBackground(devs))
	if prefs, ok := a.readPhonePrefs(devs); ok {
		a.phone.prefs.Set(prefs)
	}
	a.load(devs, a.api.Tasks(), a.api.Needs(), true, true, true)
	a.applySettings()
	a.startSchedules()

	a.main = mygo.NewWindow(mygo.WindowOptions{
		Title: "Automan", Width: 1280, Height: 820, MinWidth: 1040, MinHeight: 620,
		StateKey: "main", TitleBarStyle: mygo.TitleBarHidden, Hidden: a.opt.Hidden,
		TrafficLightPosition: &mygo.Point{X: 18, Y: 19},
		BackgroundColor:      "light-dark(#f7f7f8, #212125)",
		// The sidebar shows the desktop through, blurred, on macOS and
		// Windows 11 (Mica); elsewhere it is the wings' gray.
		Vibrancy: mygo.VibrancySidebar,
		Content:  mg.View(a.view),
	})
	a.postMu.Lock()
	a.postWin = a.main
	early := a.early
	a.early = nil
	a.postMu.Unlock()
	for _, fn := range early {
		a.post(fn)
	}
	if runtime.GOOS != "darwin" {
		a.main.SetIcon(iconPNG())
	}
	a.main.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.main.Hide()
		}
	})
	a.main.OnFocus(func() { a.focused = true; a.regularApp(); a.frontChanged() })
	a.main.OnBlur(func() { a.focused = false; a.frontChanged() })
	a.main.OnShow(a.frontChanged)
	a.main.OnHide(a.frontChanged)
	a.main.OnMinimize(a.frontChanged)
	a.main.OnRestore(a.frontChanged)
	a.focused = a.main.IsFocused()
	a.frontChanged()

	a.newPanel()
	if !a.opt.NoTray {
		a.newTray()
	}
	a.registerShortcut()
	a.setMenu()
	// The menus and the tray's tooltip keep the labels they were given
	// until set again.
	mygo.App.OnLocaleChanged(func(string) {
		a.setMenu()
		a.updateTray()
		if a.panel != nil {
			a.panel.SetTitle(locales.PanelWindowTitle())
		}
		if a.float.viewer != nil {
			if n, ok := a.needOf(a.float.viewing.Peek()); ok {
				a.float.viewer.SetTitle(locales.ShotLabel(n.DeviceName))
			}
		}
	})
	// Started hidden while something already waits (an agent's first
	// connection, say): open for it now.
	if n := a.needs.Peek(); len(n) > 0 {
		a.openForNeed(n[0])
	}
	if a.opt.OnReady != nil {
		a.opt.OnReady(a.main)
	}
	go a.watch()
	a.startUpdates()
}

// frontChanged notes whether the main window is in front, which decides
// where approvals show: in its right panel, or in the floating panel.
func (a *app) frontChanged() {
	a.front.Set(a.main.IsVisible() && !a.main.IsMinimized() && a.main.IsFocused())
}

func (a *app) shutdown() {
	a.end()
	a.stopSchedules()
	a.setAwake(false)
	a.setAwayAwake(false)
	if a.recPlaying != nil {
		a.recPlaying.closed = true
		a.recPlaying.stop()
		a.recPlaying = nil
	}
	for _, m := range a.phone.mirrors {
		m.close()
	}
	mygo.GlobalShortcut.UnregisterAll()
}

// post runs fn on the main thread, where it may write the signals the
// windows show. Prefer Context.Post once the main view is mounted so a
// callback that changes no signal wakes no frame.
func (a *app) post(fn func()) {
	if a.postHook != nil {
		a.postHook(fn) // tests, which have no window
		return
	}
	// A goroutine may finish before the main window exists (a stream that
	// fails at once): keep its update until ready has the window.
	a.postMu.Lock()
	ctx, w := a.mainCtx, a.postWin
	if ctx == nil && w == nil {
		a.early = append(a.early, fn)
		a.postMu.Unlock()
		return
	}
	a.postMu.Unlock()
	if ctx != nil {
		ctx.Post(fn)
		return
	}
	w.Update(fn)
}

// goroutines runs work off the main thread and counts what is in flight,
// so tests can wait until every result has been posted.
type goroutines struct{ n atomic.Int64 }

// Go runs work on a goroutine of its own.
func (g *goroutines) Go(work func()) {
	done := g.hold()
	go func() {
		defer done()
		work()
	}()
}

// hold counts work handed to another goroutine until done is called.
func (g *goroutines) hold() (done func()) {
	g.n.Add(1)
	return func() { g.n.Add(-1) }
}

func (g *goroutines) running() int64 { return g.n.Load() }

// toast shows a message at the foot of the main window.
func (a *app) toast(msg string) {
	if a.mainCtx != nil {
		a.mainCtx.Toast(msg)
	}
}

// watch reads the gateway's views and follows its events, a few at a
// time, until the client quits.
func (a *app) watch() {
	events := a.api.Subscribe(a.ctx)
	a.refresh(true, true, true)
	for {
		var ev gateway.Event
		var ok bool
		select {
		case ev, ok = <-events:
		case <-a.ctx.Done():
			return
		}
		if !ok {
			return
		}
		devs, tasks, needs := ev.Kind == gateway.EventDevices, ev.Kind == gateway.EventTasks, ev.Kind == gateway.EventNeeds
		// Events come in bursts: take what else arrives within a frame.
		timeout := time.After(16 * time.Millisecond)
	drain:
		for {
			select {
			case ev, ok = <-events:
				if !ok {
					break drain
				}
				switch ev.Kind {
				case gateway.EventDevices:
					devs = true
				case gateway.EventTasks:
					tasks = true
				case gateway.EventNeeds:
					needs = true
				}
			case <-timeout:
				break drain
			}
		}
		a.refresh(devs, tasks, needs)
	}
}

// refresh reads the views an event changed, off the main thread, and
// posts them.
func (a *app) refresh(devs, tasks, needs bool) {
	var d []gateway.DeviceView
	var t []gateway.TaskView
	var n []gateway.NeedView
	var bg map[string]bool
	var prefs phonePrefs
	var hasPrefs bool
	if devs {
		d = a.api.Devices()
		bg = a.readBackground(d)
		prefs, hasPrefs = a.readPhonePrefs(d)
	}
	if tasks {
		t = a.api.Tasks()
	}
	if needs {
		n = a.api.Needs()
	}
	a.post(func() {
		if devs {
			a.setBackgrounds(bg)
			if hasPrefs {
				a.phone.prefs.Set(prefs)
			}
		}
		a.load(d, t, n, devs, tasks, needs)
	})
}

// load puts what refresh read in gw, on the main thread, and keeps what
// follows from it: the selection, the needs seen, the computer awake.
func (a *app) load(d []gateway.DeviceView, t []gateway.TaskView, n []gateway.NeedView, devs, tasks, needs bool) {
	var oldNeeds []gateway.NeedView
	if needs {
		oldNeeds = a.needs.Peek()
		a.noteUnlocks(n)
		n = shownNeeds(n)
	}
	first := !a.gw.Peek().Loaded
	a.gw.Update(func(v *gwView) {
		if devs {
			mg.Reconcile(&v.Devices, d, deviceKey)
		}
		if tasks {
			mg.Reconcile(&v.Tasks, t, taskKey)
		}
		if needs {
			mg.Reconcile(&v.Needs, n, needKey)
		}
		v.Loaded = true
	})
	if needs {
		a.agents.cardsChanged(oldNeeds, n)
		a.seeNeeds(n)
	}
	a.afterLoad(first)
}

// afterLoad keeps the selection valid and opens Add phone on a first run
// without phones.
func (a *app) afterLoad(first bool) {
	devs := a.devices.Peek()
	if first && len(devs) == 0 && a.page.Peek() == pagePhones {
		a.page.Set(pageAddPhone)
	}
	switch sel := a.sel.Peek(); {
	case sel == allPhones:
		if len(devs) == 0 {
			a.sel.Set("")
		}
	case a.device(sel) == nil:
		a.sel.Set("")
		if len(devs) > 0 {
			a.sel.Set(devs[0].Info.ID)
		}
	}
	a.loadPINs()
	a.noteRefusedPINs()
	a.dropMirrors()
	a.setAwake(a.anyRunning())
}

// shownNeeds sorts the needs oldest first and leaves out what another
// card shows: a handoff on a locked phone shows as one card, with the
// unlock button in it, rather than as a handoff and an unlock card. So
// does a handoff on a phone that waits for the person to do a step on it
// (the passcode before the helper starts): the agent asked for that step
// in its own words.
func shownNeeds(n []gateway.NeedView) []gateway.NeedView {
	sort.SliceStable(n, func(i, j int) bool { return n[i].Created.Before(n[j].Created) })
	handoff := map[string]bool{}
	for _, x := range n {
		if x.Kind == gateway.NeedHandoff {
			handoff[x.DeviceID] = true
		}
	}
	shown := n[:0:0]
	for _, x := range n {
		if (x.Kind != gateway.NeedUnlock && x.Kind != gateway.NeedSetup) || !handoff[x.DeviceID] {
			shown = append(shown, x)
		}
	}
	return shown
}

// seeNeeds opens the window of an app started hidden for the first need,
// and notifies each new one once.
func (a *app) seeNeeds(n []gateway.NeedView) {
	for _, x := range n {
		if !a.seenNeed[x.ID] {
			a.seenNeed[x.ID] = true
			a.notify(x)
			a.openForNeed(x)
		}
	}
	live := make(map[string]bool, len(n))
	for _, x := range n {
		live[x.ID] = true
	}
	a.takeNoticesBack(live)
	for id := range a.seenNeed {
		if !live[id] {
			delete(a.seenNeed, id) // a phone's unlock card has the same id each time
		}
	}
}

// anyRunning reports whether an agent task runs on any phone.
func (a *app) anyRunning() bool {
	for _, t := range a.tasks.Peek() {
		if running(t.State) {
			return true
		}
	}
	return false
}

// setAwake keeps the computer from sleeping while agent tasks run, and
// lets it sleep again once they end.
func (a *app) setAwake(on bool) {
	if on == a.awakeOn || a.awake == nil {
		return
	}
	a.awakeOn = on
	a.awake(on)
}

// device returns the phone of that id as the gateway last showed it, or
// nil. It does not follow it: a view reads devices.
func (a *app) device(id string) *gateway.DeviceView {
	for _, d := range a.devices.Peek() {
		if d.Info.ID == id {
			return &d
		}
	}
	return nil
}

// taskOf returns a phone's running task, or the one that ended last.
func taskOf(tasks []gateway.TaskView, deviceID string) *gateway.TaskView {
	var best *gateway.TaskView
	for i := range tasks {
		t := &tasks[i]
		if t.DeviceID != deviceID {
			continue
		}
		if running(t.State) {
			return t
		}
		if best == nil || t.Started.After(best.Started) {
			best = t
		}
	}
	return best
}

// panelNeeds are the needs the floating panel shows: approvals and
// handoffs, everything but unlocks and steps on the phone.
func panelNeeds(needs []gateway.NeedView) []gateway.NeedView {
	var out []gateway.NeedView
	for _, n := range needs {
		if inPanel(n) {
			out = append(out, n)
		}
	}
	return out
}

// needsOf are the needs about one phone.
func needsOf(needs []gateway.NeedView, deviceID string) []gateway.NeedView {
	var out []gateway.NeedView
	for _, n := range needs {
		if n.DeviceID == deviceID {
			out = append(out, n)
		}
	}
	return out
}

// inPanel reports whether the floating panel shows a need: a card to
// answer. An unlock card or a step on the phone (NeedSetup) is done at the
// phone, so a click on its row or notification opens that phone instead.
func inPanel(n gateway.NeedView) bool {
	return n.Kind != gateway.NeedUnlock && n.Kind != gateway.NeedSetup
}

// call runs a gateway call off the main thread, one at a time per
// device so the person's input keeps its order, and shows its error. The
// toast is the report: the error goes to stderr only with AUTOMAN_UI_DEBUG,
// not to the app's log, since the action is named in the person's
// language, a phone that drops fails every touch of a drag, and a
// driver's error may quote what the person typed.
func (a *app) call(deviceID, what string, fn func() error) {
	a.callMu.Lock()
	q, ok := a.callQueue[deviceID]
	if !ok {
		q = make(chan func(), 256)
		a.callQueue[deviceID] = q
		go func() {
			for f := range q {
				f()
			}
		}()
	}
	a.callMu.Unlock()
	done := a.async.hold()
	job := func() {
		defer done()
		if err := fn(); err != nil && !errors.Is(err, context.Canceled) {
			logf("automan: %s: %v", what, err)
			msg := locales.ToastCouldNot(what, err.Error())
			a.post(func() { a.toast(msg) })
		}
	}
	select {
	case q <- job:
	default:
		// The gateway stopped answering; drop rather than block the UI.
		done()
	}
}

// --- actions ---

// selectPhone shows a phone, or the Phones page as it was for a need
// about no phone (an agent's first connection).
func (a *app) selectPhone(id string) {
	a.page.Set(pagePhones)
	a.compose.page.Set(false)
	if id != "" {
		a.sel.Set(id)
	}
}

// showNeed shows the page a need is about, with the right panel its card
// is in: its phone's, or for the question of a conversation without a phone
// All phones with its conversation.
func (a *app) showNeed(n gateway.NeedView) {
	a.hideRightPanel(false)
	if confirmNeed(n) && n.DeviceID == "" {
		a.selectPhone(allPhones)
		a.pickThread(allPhones, threadRef{Conv: n.TaskID})
		return
	}
	a.selectPhone(n.DeviceID)
}

// decide answers a need. The thread of its task keeps the answer.
func (a *app) decide(n gateway.NeedView, d gateway.Decision, note string) {
	a.agents.cardAnswered(n)
	a.remember(n, d, note)
	a.keepReceipt(n, d, note)
	a.call(n.DeviceID, locales.CallAnswer(), func() error { return a.api.Decide(n.ID, d, note) })
	if d == gateway.TakeOver {
		a.selectPhone(n.DeviceID)
		a.showMain()
	}
}

// openNeeds shows Needs you: a task's needs alone, or every one for "".
func (a *app) openNeeds(job string) {
	a.needsShown.Set(job)
	a.page.Set(pageNeeds)
}

// pilotChanged follows a change the runner told.
func (a *app) pilotChanged() { a.pilot.Set(a.pilot.Peek() + 1) }

// pilotOn says Ask Automan is there and on, followed.
func (a *app) pilotOn() bool { return a.opt.Pilot != nil && a.settings.Get().AskAutoman }

// isLocked reports whether a phone shows its lock screen, or has an open
// unlock card. Followed.
func (a *app) isLocked(d gateway.DeviceView) bool {
	return d.Status == gateway.DeviceLocked || a.phone.unlocks.Get()[d.Info.ID]
}

func (a *app) takeOver(id string) {
	a.call(id, locales.CallTakeOver(), func() error { return a.api.TakeOver(id) })
	a.selectPhone(id)
}

// stop stops the task on a phone. Automan's own agent stops after the
// gateway's task: a task whose agent just goes away counts as done.
func (a *app) stop(id string) {
	a.call(id, locales.CallStop(), func() error {
		err := a.api.Stop(id)
		if a.opt.Pilot != nil {
			if st, ok := a.opt.Pilot.Active(id); ok {
				a.opt.Pilot.Stop(st.ID)
			}
		}
		return err
	})
}

// stopAll is the emergency stop, from the sidebar, the flyout and the
// global shortcut.
func (a *app) stopAll() {
	a.call("", locales.CallStopAll(), func() error {
		err := a.api.StopAll()
		if a.opt.Pilot != nil {
			a.opt.Pilot.StopAll()
		}
		return err
	})
}

func (a *app) showMain() {
	if a.main == nil {
		return
	}
	a.regularApp()
	if a.main.IsMinimized() {
		a.main.Restore()
	}
	a.main.Show()
	a.main.Focus()
}

// openForNeed opens the window of an app started hidden when something
// first needs the person, without taking the keyboard from the app in use.
func (a *app) openForNeed(n gateway.NeedView) {
	if !a.opt.Hidden || a.main == nil || a.main.IsVisible() || a.shownOnce {
		return
	}
	a.showNeed(n)
	a.shownOnce = true
	a.main.ShowInactive()
}

// regularApp gives a hidden-started app its Dock icon when the person
// opens or focuses its window. On macOS that also makes it the active app,
// whose front window takes the keyboard, so a window that opened by itself
// (openForNeed) waits for the person to come to it.
func (a *app) regularApp() {
	if a.opt.Hidden && !a.docked && runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	}
	a.docked = true
	a.shownOnce = true
}

// openNeed brings up what a need is answered in: the floating panel, or the
// main window at its phone.
func (a *app) openNeed(id string) {
	for i, n := range panelNeeds(a.needs.Peek()) {
		if n.ID == id {
			a.float.at.Set(i)
			a.showPanel(true)
			return
		}
	}
	for _, n := range a.needs.Peek() {
		if n.ID == id {
			a.showNeed(n)
		}
	}
	a.showMain()
}

// notify sends a system notification for a new need while the main
// window is not in front. A need the floating panel shows gets none where
// the panel floats: it already shows it over every app, at the top right
// where banners appear, and a banner for the same need would cover it.
// Elsewhere another window can cover the panel, and the notification stays.
func (a *app) notify(n gateway.NeedView) {
	if a.notices[n.ID] != nil || a.focused || a.quitting || a.floats && inPanel(n) {
		return
	}
	sub := n.DeviceName
	if n.App != "" {
		sub += " · " + n.App
	}
	takeBack := a.sendNotice(mygo.NotificationOptions{ID: n.ID, Group: "needs", Title: needTitle(n), Subtitle: sub, Body: needDetail(n)})
	if takeBack != nil {
		a.notices[n.ID] = takeBack
	}
}

// takeNoticesBack takes back the notifications of the needs that are gone:
// all but those in live.
func (a *app) takeNoticesBack(live map[string]bool) {
	for id, takeBack := range a.notices {
		if !live[id] {
			takeBack()
			delete(a.notices, id)
		}
	}
}

// systemNotice is sendNotice on the desktop. A click opens the need
// (App.OnNotificationClick) and takes the notification back.
func (a *app) systemNotice(o mygo.NotificationOptions) func() {
	if a.main == nil || !mygo.NotificationsSupported() {
		return nil
	}
	nt := mygo.NewNotification(o)
	nt.OnClick(nt.Close)
	go func() {
		if err := nt.Show(); err != nil && !errors.Is(err, mygo.ErrNotificationsDenied) {
			a.logWarn("automan: could not show a notification", "err", err)
		}
	}()
	return nt.Close
}

func (a *app) registerShortcut() {
	acc := a.opt.Shortcut
	if acc == "-" {
		return
	}
	if acc == "" {
		acc = "CmdOrCtrl+Alt+."
	}
	opts := mygo.GlobalShortcutOptions{
		// What the desktop calls the shortcut where it asks about it and
		// in its settings.
		Description: locales.SidebarStopAll(),
		OnKeys: func(keys string) {
			a.post(func() {
				a.keys.Set(keys)
				a.keysTold.Set(true)
			})
		},
	}
	if err := mygo.GlobalShortcut.RegisterWith(acc, opts, a.stopAll); err != nil {
		a.logWarn("automan: could not register the Stop all shortcut", "shortcut", acc, "err", err)
		return
	}
	a.shortcut = acc
}

// shortcutLabel is how the sidebar and the flyout write the shortcut:
// nothing when there is none, or when the desktop bound no keys to it.
// Read in a binding, it follows the keys the desktop tells.
func (a *app) shortcutLabel() string {
	if a.shortcut == "" {
		return ""
	}
	if a.keysTold.Get() {
		return a.keys.Get()
	}
	if runtime.GOOS == "darwin" {
		return "⌥⌘."
	}
	return "Ctrl+Alt+."
}

func (a *app) setMenu() {
	items := []*mygo.MenuItem{}
	switch runtime.GOOS {
	case "darwin":
		items = append(items, &mygo.MenuItem{Role: mygo.RoleAppMenu})
	case "linux":
		// Quit, Ctrl+Q: GNOME shows no tray icon, whose menu has it too,
		// without an extension.
		items = append(items, &mygo.MenuItem{Role: mygo.RoleFileMenu})
	}
	items = append(items,
		&mygo.MenuItem{Role: mygo.RoleEditMenu},
		&mygo.MenuItem{Label: locales.MenuPhones(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuActivity(), Accelerator: "CmdOrCtrl+1", Click: func(*mygo.MenuItem, *mygo.Window) { a.goPage(pageActivity) }},
			{Label: locales.MenuSettings(), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.goPage(pageSettings) }},
			{Label: locales.MenuAddPhone(), Accelerator: "CmdOrCtrl+N", Click: func(*mygo.MenuItem, *mygo.Window) { a.goPage(pageAddPhone) }},
			mygo.Separator(),
			{Label: locales.MenuStopAll(), Click: func(*mygo.MenuItem, *mygo.Window) { a.stopAll() }},
		}},
	)
	items = append(items, a.opt.Menus...)
	if debugMenu != nil {
		items = append(items, debugMenu(a))
	}
	items = append(items, &mygo.MenuItem{Role: mygo.RoleWindowMenu})
	if help := a.helpMenu(); help != nil {
		items = append(items, help)
	}
	mygo.App.SetMenu(mygo.NewMenu(items))
}

// debugMenu adds a Debug menu in test builds (tag e2e).
var debugMenu func(a *app) *mygo.MenuItem

// goPage shows a page of the main window, from the menu bar.
func (a *app) goPage(p page) {
	a.post(func() { a.page.Set(p) })
	a.showMain()
}

// logf is for errors nobody needs to act on.
func logf(format string, args ...any) {
	if os.Getenv("AUTOMAN_UI_DEBUG") != "" {
		log.Printf(format, args...)
	}
}

// logInfo writes one line to the app's log, when it has one: the log the
// person's feedback carries, and the one whoever fixes a broken live
// picture goes on. The chatty traces stay in logf, behind AUTOMAN_UI_DEBUG.
// Feedback puts the log in public issues through telemetry.Redactor,
// which takes out the home folder, phone ids in device= and the values of
// fields such as app=, but not words it cannot recognize: so a line holds
// no task's words nor what the person typed, and names an app only in
// app=.
func (a *app) logInfo(msg string, args ...any) {
	if a.opt.Log == nil {
		return
	}
	a.opt.Log.Info(msg, args...)
}

// logWarn is logInfo for what went wrong: an update, a notification, the
// tray or the Stop all shortcut that failed. It may be called from any
// goroutine.
func (a *app) logWarn(msg string, args ...any) {
	if a.opt.Log == nil {
		return
	}
	a.opt.Log.Warn(msg, args...)
}

// exportFolder is where exports go: the Desktop, else the home folder.
func exportFolder() (string, error) {
	dir, err := mygo.App.Path(mygo.PathDesktop)
	if err != nil || dir == "" {
		return os.UserHomeDir()
	}
	return dir, nil
}

func revealFile(path string) { mygo.Shell.ShowItemInFolder(path) }

// phoneName is a phone's name, or its id when the gateway lists no such
// phone.
func (a *app) phoneName(id string) string {
	if d := a.device(id); d != nil {
		return d.Info.Name
	}
	return id
}

// listRefresh is how long lists read from files are trusted (skills,
// definitions, datasets): one changed by hand shows within it.
const listRefresh = 2 * time.Second

// readWhileShown runs read now and every listRefresh while the component
// making it shows.
func readWhileShown(read func()) { everyWhileShown(listRefresh, read) }

// everyWhileShown runs fn now and every d while the component making it
// shows and its window is visible.
func everyWhileShown(d time.Duration, fn func()) {
	c := mg.Current()
	n := mg.NewSignal(0)
	mg.Watch(func() int {
		if c.WindowHidden().Get() {
			return -1
		}
		return n.Get()
	}, func(i, _ int) {
		if i < 0 {
			return
		}
		fn()
		mg.OnCleanup(c.After(d, func() { n.Set(i + 1) }))
	})
}

// poll reads off the main thread while the component making it shows and
// its window is visible: now, and again every after each answer, which got
// takes on the main thread. again reads at once, dropping an answer still
// on its way.
func poll[T any](a *app, every time.Duration, read func(ctx context.Context) T, got func(T)) (again func()) {
	c := mg.Current()
	ctx, end := context.WithCancel(a.ctx)
	seq := 0
	next := func() {}
	again = func() {
		next()
		seq++
		mine := seq
		a.async.Go(func() {
			v := read(ctx)
			a.post(func() {
				if seq != mine || ctx.Err() != nil {
					return
				}
				got(v)
				if !c.WindowHidden().Peek() {
					next = c.After(every, again)
				}
			})
		})
	}
	mg.Watch(c.WindowHidden().Get, func(hidden, _ bool) {
		if hidden {
			next()
			next = func() {}
			return
		}
		again()
	})
	mg.OnCleanup(func() {
		end()
		next()
	})
	return again
}

// pilotConfig is the operator.Config of the settings, with the model they
// pick of the providers.
func (a *app) pilotConfig() operator.Config {
	return a.settings.Peek().PilotConfig(a.prov.list.Peek())
}
