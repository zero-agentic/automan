package ui

import (
	"errors"
	"reflect"
	"strings"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/operator"
)

// What Automan's own agent remembers: the question after a task, whether
// to keep what it suggests, and Settings › Agents › Ask Automan › Memory.

// memAdd is the editor of a new memory.
const memAdd = "+"

// memoryError is why a memory was not kept, in the person's words.
func memoryError(err error) string {
	switch {
	case errors.Is(err, operator.ErrSensitive):
		return locales.MemoryErrSensitive()
	case errors.Is(err, operator.ErrMemoryLong):
		return locales.MemoryErrLong(operator.MaxMemoryChars)
	case errors.Is(err, operator.ErrMemoryFull):
		return locales.MemoryErrFull(operator.MaxMemories)
	}
	return locales.MemoryErrSave(err.Error())
}

// memorySource is where a memory came from: the person, or a task in an
// app.
func memorySource(kind operator.MemoryKind, app string) string {
	switch {
	case kind != operator.Learned:
		return locales.MemoryFromYou()
	case app != "":
		return locales.MemoryLearnedIn(app)
	}
	return locales.MemoryLearned()
}

// The answers to a suggestion: none yet, kept, dropped.
const (
	suggestOpen = iota
	suggestKept
	suggestDropped
)

// memoryCard asks whether to remember what the thread's conversation
// suggested.
func (a *app) memoryCard(th *mg.Memo[thread]) {
	if a.opt.Pilot == nil || a.opt.Pilot.Memories() == nil {
		return
	}
	conv := th.Peek().conv
	if conv == nil {
		return
	}
	id := conv.ID
	suggested := mg.NewMemoFunc(func() []operator.Suggestion {
		if c := th.Get().conv; c != nil {
			return c.Suggested
		}
		return nil
	}, func(x, y []operator.Suggestion) bool { return reflect.DeepEqual(x, y) })
	// failed is why the last Keep failed, and of which suggestion.
	type failure struct {
		i   int
		err string
	}
	failed := mg.NewSignal(failure{i: -1})
	mg.Column().Style(card, s.Padding(sp3), s.Gap(sp1)).Label(locales.AskMemoryTitle()).Children(func() {
		mg.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			mg.Icon(icBrain).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
			mg.Text(locales.AskMemoryTitle()).Style(s.FontSize(fsSmall), s.FontWeight(fwSemibold))
		})
		for i, sg := range suggested.Peek() {
			state := func() int {
				if l := suggested.Get(); i < len(l) {
					switch {
					case l[i].Kept != nil:
						return suggestKept
					case l[i].Dropped:
						return suggestDropped
					}
				}
				return suggestOpen
			}
			col := mg.Column().Style(s.Gap(2), s.Padding(sp2, 0, 2, 0))
			if i > 0 {
				col.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.line))
			}
			col.Children(func() {
				mg.Text(sg.Text).Style(s.FontSize(fsSmall), s.LineHeight(1.4)).Selectable()
				mg.Text(memorySource(sg.Kind, sg.App)).Style(caption, s.TextColor(pal.ink3))
				mg.Show(func() bool { return failed.Get().i == i }, func() {
					mg.Text(func() string { return failed.Get().err }).Style(caption, s.LineHeight(1.4), s.TextColor(pal.red)).Role(mg.RoleStatus)
				})
				mg.DynamicOn(state, func(st int) {
					switch st {
					case suggestKept:
						mg.Text(locales.AskMemoryKept()).Style(caption, s.TextColor(pal.green))
					case suggestDropped:
						mg.Text(locales.AskMemoryDropped()).Style(caption, s.TextColor(pal.ink3))
					default:
						mg.Row().Style(s.Gap(sp2), s.MarginTop(sp1)).Children(func() {
							button(locales.AskMemoryDrop(), btnOpt{small: true, kind: btnQuiet}).OnClick(func() {
								_ = a.opt.Pilot.Drop(id, i)
								a.pilotChanged()
							})
							button(locales.AskMemoryKeep(), btnOpt{small: true, kind: btnPrimary}).OnClick(func() {
								failed.Set(failure{i: -1})
								if err := a.opt.Pilot.Keep(id, i); err != nil {
									failed.Set(failure{i, memoryError(err)})
								}
								a.pilotChanged()
							})
						})
					}
				})
			})
		}
	})
}

// memorySettings is Ask Automan's memory in Settings › Agents: whether tasks
// use it, and every memory, to change or delete.
func (a *app) memorySettings() {
	if a.opt.Pilot == nil || a.opt.Pilot.Memories() == nil {
		return
	}
	mem := a.opt.Pilot.Memories()
	list := mg.NewSignalFunc(mem.List(), func(x, y []operator.Memory) bool { return reflect.DeepEqual(x, y) })
	reread := func() { list.Set(mem.List()) }
	readWhileShown(reread)
	editing := mg.NewSignal("")
	confirm := mg.NewSignal(false)
	on := mg.NewSignal(!a.settings.Peek().PilotNoMemory)
	edited := func(err error) error {
		if err == nil {
			editing.Set("")
			reread()
		}
		return err
	}
	mg.Column().Style(s.Gap(10)).Label(locales.SettingsMemory()).Children(func() {
		settingsHeading(locales.SettingsMemory(), locales.SettingsMemoryIntro())
		group().Children(func() {
			toggleRow(locales.SettingsMemoryOn(), locales.SettingsMemoryOnDesc(), false, on, func() {
				a.changeSettings(func(st *Settings) { st.PilotNoMemory = !on.Peek() })
			})
			mg.Show(func() bool { return len(list.Get()) == 0 && editing.Get() != memAdd }, func() {
				groupRow(mg.Column(), false).Children(func() {
					mg.Text(locales.SettingsMemoryEmpty()).Style(secondary, s.LineHeight(1.4))
				})
			})
			mg.For(list, func(m operator.Memory) string { return m.ID }, func(m operator.Memory) {
				mg.Show(func() bool { return editing.Get() == m.ID }, func() {
					memoryEditor(m.Text, func(text string) error { return edited(mem.Edit(m.ID, text)) }, func() { editing.Set("") })
				}, func() {
					groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), false).Children(func() {
						mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							mg.Text(m.Text).Style(s.LineHeight(1.4)).Selectable()
							mg.Text(memorySource(m.Kind, m.App)).Style(caption, s.TextColor(pal.ink3))
						})
						button(locales.SettingsMemoryEdit(), btnOpt{small: true}).Label(locales.SettingsMemoryEdit() + ": " + m.Text).
							OnClick(func() { editing.Set(m.ID) })
						button(locales.SettingsMemoryDelete(), btnOpt{small: true}).Label(locales.SettingsMemoryDelete() + ": " + m.Text).
							OnClick(func() { _ = mem.Delete(m.ID); reread() })
					})
				})
			})
			mg.Show(func() bool { return editing.Get() == memAdd }, func() {
				memoryEditor("", func(text string) error {
					_, err := mem.Add(operator.Said, text, "")
					return edited(err)
				}, func() { editing.Set("") })
			})
			groupRow(mg.Row().Style(s.Gap(sp2), s.Align(s.Center)), true).Children(func() {
				button(locales.SettingsMemoryAdd(), btnOpt{small: true}).Disabled(func() bool { return len(list.Get()) >= operator.MaxMemories }).
					OnClick(func() { editing.Set(memAdd) })
				mg.Spacer()
				mg.Show(func() bool { return len(list.Get()) > 0 }, func() {
					button(locales.SettingsMemoryDeleteAll(), btnOpt{small: true, kind: btnRed}).OnClick(func() { confirm.Set(true) })
				})
			})
		})
	})
	mg.AlertDialog(confirm, locales.SettingsMemoryDeleteAllTitle(), locales.SettingsMemoryDeleteAllMessage(),
		mg.AlertButton{Label: locales.SettingsCancel()},
		mg.AlertButton{Label: locales.SettingsMemoryDeleteAll(), Destructive: true, OnClick: func() {
			_ = mem.DeleteAll()
			editing.Set("")
			reread()
		}})
}

// memoryEditor is a memory being written, from text: a field with Save,
// which keeps it with save, and Cancel, which runs done.
func memoryEditor(text string, save func(string) error, done func()) {
	value := mg.NewSignal(text)
	why := mg.NewSignal("")
	empty := func() bool { return strings.TrimSpace(value.Get()) == "" }
	ok := func() {
		if mg.Untrack(empty) {
			return
		}
		if err := save(value.Peek()); err != nil {
			why.Set(memoryError(err))
		}
	}
	groupRow(mg.Column().Style(s.Gap(sp3)), false).Children(func() {
		mg.TextInput(value).Placeholder(locales.SettingsMemoryPlaceholder()).OnSubmit(ok).Label(locales.SettingsMemory()).AutoFocus()
		mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
			button(locales.SettingsSave(), btnOpt{small: true, kind: btnPrimary}).Disabled(empty).OnClick(ok)
			button(locales.SettingsCancel(), btnOpt{small: true}).OnClick(done)
		})
		redText(why)
	})
}
