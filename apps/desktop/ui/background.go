package ui

import (
	"errors"
	"maps"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Work in the background: on phones that offer it (Android), agents use a
// second, hidden display while the phone's own screen stays the person's,
// or stays off and locked. While such a task runs the mirror shows the
// agent's display, and a switch shows the phone's own screen instead.

// bgState is the background displays' part of the client.
type bgState struct {
	// on is Background(id), read with the devices, or what a change on
	// its way sets; busy the phones whose change is on its way.
	on   *mg.Signal[map[string]bool]
	busy map[string]bool
	// phone is the task during which the person chose the phone's own
	// screen, by phone.
	phone *mg.Signal[map[string]string]
}

func newBgState() bgState {
	return bgState{on: mg.NewSignalFunc(map[string]bool{}, nil), busy: map[string]bool{}, phone: mg.NewSignalFunc(map[string]string{}, nil)}
}

// readBackground asks the gateway which phones work in the background, off
// the main thread, as Devices is read.
func (a *app) readBackground(devs []gateway.DeviceView) map[string]bool {
	bs, ok := a.api.(backgroundSetter)
	if !ok {
		return nil
	}
	out := map[string]bool{}
	for _, d := range devs {
		if d.Features.Background {
			out[d.Info.ID] = bs.Background(d.Info.ID)
		}
	}
	return out
}

// setBackgrounds takes what readBackground read, but for the phones whose
// change is on its way.
func (a *app) setBackgrounds(read map[string]bool) {
	if read == nil {
		return
	}
	bg := &a.phone.bg
	all := maps.Clone(read)
	for id := range bg.busy {
		all[id] = bg.on.Peek()[id]
	}
	if !maps.Equal(all, bg.on.Peek()) {
		bg.on.Set(all)
	}
}

// setBackground turns background work on or off for a phone; it applies
// from the next task.
func (a *app) setBackground(d gateway.DeviceView, on bool) {
	bs, ok := a.api.(backgroundSetter)
	bg := &a.phone.bg
	id, name := d.Info.ID, d.Info.Name
	if !ok || bg.busy[id] {
		return
	}
	set := func(v bool) {
		all := maps.Clone(bg.on.Peek())
		all[id] = v
		bg.on.Set(all)
	}
	set(on)
	bg.busy[id] = true
	a.async.Go(func() {
		err := bs.SetBackground(id, on)
		now := bs.Background(id) // what the gateway kept, after an error too
		a.post(func() {
			delete(bg.busy, id)
			set(now)
			if err != nil {
				msg := locales.BackgroundChangeFailed(name, err.Error())
				if errors.Is(err, driver.ErrUnsupported) {
					msg = locales.BackgroundUnsupported(name)
				}
				a.toast(msg)
			}
		})
	})
}

// backgroundSwitch is a phone's Work in the background, as a switch's
// signal: on as the gateway says, and a flip of it sets it.
func (a *app) backgroundSwitch(dev *mg.Memo[gateway.DeviceView]) (on *mg.Signal[bool], flipped func()) {
	id := dev.Peek().Info.ID
	gw := func() bool { return a.phone.bg.on.Get()[id] && dev.Get().Features.Background }
	on = mg.NewSignal(mg.Untrack(gw))
	mg.Watch(gw, func(v, _ bool) { on.Set(v) })
	return on, func() {
		if d := dev.Peek(); d.Features.Background {
			a.setBackground(d, on.Peek())
		}
	}
}

// backgroundRow is a phone's "Work in the background" in Settings ›
// Phones: the default, or its own on or off. It returns whether it shows,
// followed.
func (a *app) backgroundRow(dev *mg.Memo[gateway.DeviceView]) (shown func() bool) {
	id := dev.Peek().Info.ID
	shown = func() bool { return dev.Get().Features.Background }
	mg.Show(shown, func() {
		ownChoiceRow(locales.BackgroundTitle(), locales.BackgroundDesc(), false,
			func() string {
				def := a.phone.prefs.Get().defaults.Background
				switch {
				case def == gateway.BackgroundByPhone && a.ownsSetting(id, gateway.SettingBackground):
					return locales.SettingsPhoneByVersion()
				case def == gateway.BackgroundByPhone:
					return onOffWord(a.phone.bg.on.Get()[id]) // what the phone's version gives
				}
				return backgroundDefaultName(def)
			},
			func() ownChoice {
				return ownChoiceOf(a.ownsSetting(id, gateway.SettingBackground), a.phone.bg.on.Get()[id])
			},
			func(c ownChoice) {
				if c == choiceDefault {
					a.followDefault(dev.Peek(), gateway.SettingBackground)
					return
				}
				a.setBackground(dev.Peek(), c == choiceOn)
			})
	})
	return shown
}

// backgroundTask reports whether an agent works on the phone's background
// display now: a task runs, the phone works in the background, and the
// gateway can show that display; followed.
func (a *app) backgroundTask(d gateway.DeviceView, t *gateway.TaskView) bool {
	_, ok := a.api.(agentStreamer)
	return ok && d.Features.Background && a.phone.bg.on.Get()[d.Info.ID] && t != nil && running(t.State)
}

// phoneChosen reports whether the person chose the phone's own screen
// during this task; followed.
func (a *app) phoneChosen(id string, t *gateway.TaskView) bool {
	return t != nil && a.phone.bg.phone.Get()[id] == t.ID
}

// choosePhone shows the phone's own screen during task, or the agent's
// display for "".
func (a *app) choosePhone(id, task string) {
	all := maps.Clone(a.phone.bg.phone.Peek())
	if task == "" {
		delete(all, id)
	} else {
		all[id] = task
	}
	a.phone.bg.phone.Set(all)
}

// agentMirror returns the mirror of the display an agent works on during
// the task. Until the display opens it asks again every few seconds, but
// not while the task works on the phone's own screen: none opens for it
// then (retryDue).
func (a *app) agentMirror(id, task string) *mirror {
	m := a.mirrorOf(id, true)
	m.task = task
	return m
}

// screenShown is which screen a phone's page or tile shows: the agent's
// display while it works in the background (agent, during task), unless
// the person chose the phone's own screen for this task (but on a tile),
// or holds the phone (took over, or the agent handed it to them, which the
// person does on the phone's screen). bg says an agent works in the
// background either way. The page shows the phone's own screen while the
// gateway has no such display open (agentMirror's missing).
type screenShown struct {
	agent bool
	task  string
	bg    bool
}

// screenFor is the screen a phone's page or tile shows; followed.
func (a *app) screenFor(d gateway.DeviceView, t *gateway.TaskView, tile bool) screenShown {
	if !a.backgroundTask(d, t) {
		return screenShown{}
	}
	_, handoff := a.handoffFor(d.Info.ID)
	holds := d.Status == gateway.DeviceInControl || handoff || t.State == gateway.TaskPaused
	if !holds && (!a.phoneChosen(d.Info.ID, t) || tile) {
		return screenShown{agent: true, task: t.ID, bg: true}
	}
	return screenShown{bg: true}
}
