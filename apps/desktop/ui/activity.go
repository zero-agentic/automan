package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
)

// Activity: the finished tasks by day, newest first, searched as the person
// types; and the one chosen, with its steps and their screenshots, Watch
// recording or Watch replay, export and delete. The history it read last
// is the app's (history): the agents seen in it count as connected.

// activityBatch is how many tasks Activity reads at first, and how many
// more each time the end of its list comes near.
const activityBatch = 200

// activityView is Activity while it shows.
type activityView struct {
	a *app
	c *mg.Context
	// query is the search typed, loaded that the history was read once,
	// and seq counts the reads, to drop one a newer overtook.
	query  *mg.Signal[string]
	loaded *mg.Signal[bool]
	seq    int
	readAt time.Time
	// asked is the search of the last read and limit how many tasks it was
	// for; more is that it got as many, and the history goes on.
	asked string
	limit int
	more  bool
	// rows is the list, while there are tasks.
	rows *mg.ListElement[actItem, string]
	// sel is the task shown, mode how: its steps, its replay or its
	// recording, which rec plays.
	sel  *mg.Signal[string]
	mode *mg.Signal[actMode]
	rec  *mg.Signal[*recPlayer]
	// previews are the steps whose screenshot shows under them.
	previews *mg.Set[string]
	// asking is the Delete alert, about deleteOf; deleting the task being
	// deleted.
	asking   *mg.Signal[bool]
	deleteOf gateway.TaskView
	deleting *mg.Signal[string]
}

// actMode is what Activity shows of the task chosen.
type actMode int

const (
	actSteps actMode = iota
	actReplay
	actRecording
)

// actItem is a row of Activity's list: a day's heading, or a task.
type actItem struct {
	day  string
	task *gateway.TaskView
}

func actKey(it actItem) string {
	if it.task == nil {
		return "day:" + it.day
	}
	return it.task.ID
}

// activityPage is Activity: the tasks on the left, the one chosen on the
// right.
func (a *app) activityPage() {
	v := &activityView{a: a, c: mg.Current(), query: mg.NewSignal(""), loaded: mg.NewSignal(false),
		sel: mg.NewSignal(""), mode: mg.NewSignal(actSteps), rec: mg.NewSignal[*recPlayer](nil), previews: mg.NewSet[string](),
		asking: mg.NewSignal(false), deleting: mg.NewSignal("")}
	mg.OnCleanup(v.closeRecording)
	// Read now, and again as the person pauses typing.
	mg.Watch(v.query.Get, func(q, _ string) {
		if !v.loaded.Peek() {
			v.load()
			return
		}
		mg.OnCleanup(v.c.After(250*time.Millisecond, v.load))
	})
	// Another task shows its steps first.
	mg.Watch(v.sel.Get, func(string, string) {
		v.mode.Set(actSteps)
		v.closeRecording()
	})
	// Tasks that finish while Activity shows join it.
	mg.Watch(func() time.Time {
		var last time.Time
		for _, t := range a.tasks.Get() {
			if t.Ended.After(last) {
				last = t.Ended
			}
		}
		return last
	}, func(last, _ time.Time) {
		if v.loaded.Peek() && last.After(v.readAt) {
			v.load()
		}
	})
	pageHeader(func() {
		pageTitle(locales.ActivityTitle())
		mg.Spacer()
		button(locales.ExportAll(), btnOpt{icon: icExport, small: true}).Tooltip(locales.ExportAllTooltip()).
			OnClick(func() { a.exportHistory(nil, locales.ExportFolderAll()) })
		mg.Row().Style(searchBox, s.Width(280)).Children(func() {
			mg.Icon(icSearch).Style(s.FontSize(iconBody), s.TextColor(pal.ink3))
			mg.TextInputBase(v.query).Placeholder(locales.ActivitySearchPlaceholder()).Label(locales.ActivitySearchLabel()).
				Style(s.Grow(1), s.FontSize(fsBody))
		})
	})
	mg.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		mg.Column().Style(actList).Children(v.list)
		mg.ScrollView().Style(s.Basis(460), s.Grow(999), s.MinWidth(0), s.Padding(sp6, sp8), s.Gap(sp5)).Label(locales.ActivityDetailLabel()).
			Children(func() {
				shown := func() string {
					id := v.sel.Get()
					if slices.ContainsFunc(a.history.Get(), func(t gateway.TaskView) bool { return t.ID == id }) {
						return id
					}
					return ""
				}
				mg.DynamicOn(shown, func(id string) {
					if id == "" {
						mg.Show(v.loaded, func() {
							mg.Text(locales.ActivityChooseTask()).Style(s.FontSize(fsBody), s.TextColor(pal.ink3), s.AlignSelf(s.Center), s.MarginTop(sp8))
						})
						return
					}
					v.detail(id)
				})
			})
	})
	mg.AlertDialog(v.asking, func() string { return locales.ActivityDeleteTitle(v.deleteTitle()) }, locales.ActivityDeleteMessage(),
		mg.AlertButton{Label: locales.ActivityDeleteCancel()},
		mg.AlertButton{Label: locales.ActivityDelete(), Destructive: true, OnClick: func() { v.deleteTask(v.deleteOf) }})
}

var actList = s.Of(s.Basis(400), s.Grow(1), s.MinWidth(320), s.MaxWidth(520), s.BorderWidth(0, 1, 0, 0), s.BorderColor(pal.line))

// deleteTitle is the title of the task the Delete alert asks about.
func (v *activityView) deleteTitle() string {
	v.asking.Get()
	return v.deleteOf.Title
}

// load reads the history again, with the search: from its newest tasks for
// another search, else as many as before.
func (v *activityView) load() {
	a := v.a
	v.seq++
	seq, q := v.seq, v.query.Peek()
	searched := q != v.asked || v.limit == 0
	if searched {
		v.asked, v.limit = q, activityBatch
	}
	limit := v.limit
	v.readAt = time.Now()
	a.async.Go(func() {
		tasks, err := a.api.History(a.ctx, gateway.HistoryQuery{Search: q, Limit: limit})
		a.post(func() {
			if seq != v.seq {
				return
			}
			if err != nil {
				if v.more {
					v.limit = len(a.history.Peek()) // for older to try again
				}
				v.c.Toast(locales.ActivityReadFailed(err.Error()))
				return
			}
			a.history.Set(tasks)
			v.loaded.Set(true)
			v.more = len(tasks) == limit
			if searched && v.rows != nil {
				v.rows.ScrollTo(0, s.Start)
			}
			if sel := v.sel.Peek(); !slices.ContainsFunc(tasks, func(t gateway.TaskView) bool { return t.ID == sel }) {
				v.sel.Set("")
				if len(tasks) > 0 {
					v.sel.Set(tasks[0].ID)
				}
			}
		})
	})
}

// older reads the next batch of older tasks, where there are any and it is
// not being read.
func (v *activityView) older(int) {
	if n := len(v.a.history.Peek()); v.more && v.limit <= n {
		v.limit = n + activityBatch
		v.load()
	}
}

// list is the finished tasks by day, under the day's heading: one stop of
// Tab, where the arrows choose.
func (v *activityView) list() {
	a := v.a
	items := mg.NewMemoFunc(func() []actItem {
		now := v.c.Now()
		var out []actItem
		group := ""
		for i := range a.history.Get() {
			t := &a.history.Get()[i]
			if g := dayLabel(t.Started, now); g != group {
				group = g
				out = append(out, actItem{day: g})
			}
			out = append(out, actItem{task: t})
		}
		return out
	}, func(x, y []actItem) bool { return reflect.DeepEqual(x, y) })
	mg.Show(func() bool { return !v.loaded.Get() }, func() {
		mg.Box().Style(s.Padding(sp5), s.Align(s.Center), s.Justify(s.Center)).Children(func() { spinner() })
	}, func() {
		mg.Show(func() bool { return len(items.Get()) == 0 }, func() {
			mg.Column().Style(s.Padding(sp3)).Children(func() {
				mg.Dynamic(func() {
					q := v.query.Get()
					msg, ic := locales.ActivityEmpty(), icHistory
					if q != "" {
						msg, ic = locales.ActivityNoMatch(q), icSearch
					}
					emptyWell(ic, msg, nil)
				})
			})
		}, func() {
			v.rows = mg.List(items, actKey, func(it actItem, r mg.ListRow) {
				if it.task == nil {
					pad := float32(sp4)
					if mg.Untrack(r.Index) == 0 {
						pad = sp1
					}
					mg.Text(it.day).Style(eyebrow, s.Padding(pad, rowInset, 6, rowInset), s.Background(pal.bg), s.Width(s.Fill))
					return
				}
				v.row(*it.task)
			}).Header(func(it actItem) bool { return it.task == nil }).Select(v.sel).RowLabel(func(it actItem) string {
				if it.task == nil {
					return it.day
				}
				return it.task.Title
			}).SelectionColor(pal.bg3).RowStyle(s.Of(s.Padding(0), s.Radius(rControl))).
				KeepOffset(true).NearEnd(20).EndReached(v.older).
				Label(locales.ActivityTasksLabel()).Style(s.Grow(1), s.Padding(sp3, sp3))
		})
	})
}

// row is a task in the list: its app, title, agent, phone and time, and
// how it ended.
func (v *activityView) row(t gateway.TaskView) {
	a := v.a
	app := appOf(t)
	on := func() bool { return v.sel.Get() == t.ID }
	mg.Row().Style(actRow, s.When(on, s.Hover(s.Background(pal.bg3)))).Children(func() {
		appIcon(nonEmpty(app, t.Title), 32, rControl, 14, "")
		mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			mg.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				mg.Text(t.Title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				job := func() string { return a.jobs.byTask.Get()[t.ID] }
				mg.Show(func() bool { return job() != "" }, func() {
					chipShrinking(job, icTasks, false, 8)
				})
			})
			mg.Text(strings.Join(nonBlank(t.Agent, t.DeviceName, t.Started.Format("15:04")), " · ")).Style(caption, s.SingleLine(true))
		})
		mg.Column().Style(s.Align(s.End), s.Gap(2), s.NoShrink(true)).Children(func() {
			word, _ := outcome(t)
			mg.Text(word).Style(s.FontSize(fsSmall))
			if n := approvals(t); n > 0 {
				mg.Text(locales.ActivityApprovals(n)).Style(caption, s.TextColor(pal.ink3))
			}
		})
	})
}

var actRow = s.Of(s.Padding(10, sp3, 10, rowInset), s.Radius(rControl), s.Gap(sp3), s.Align(s.Center), s.Width(s.Fill),
	fade, s.Hover(s.Background(pal.bg2)))

func nonBlank(s ...string) []string {
	var out []string
	for _, v := range s {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// outcome is how a task ended, in a word, and the color of its dot (none
// for a ring).
func outcome(t gateway.TaskView) (string, s.Color) {
	switch {
	case t.Outcome == gateway.OutcomeInterrupted:
		// Its State is TaskFailed, which it is not.
		return locales.ActivityOutcomeInterrupted(), pal.amberDot
	case t.State == gateway.TaskStopped:
		return locales.ActivityOutcomeStopped(), pal.ink3
	case t.State == gateway.TaskFailed:
		return locales.ActivityOutcomeFailed(), pal.red
	case denied(t) && !strings.HasPrefix(lastText(t), "You allowed"):
		if allowedLater(t) {
			return locales.ActivityOutcomeDone(), pal.green
		}
		return locales.ActivityOutcomeDenied(), s.Color{}
	}
	return locales.ActivityOutcomeDone(), pal.green
}

// taskRunning reports whether a task still runs, or its conversation
// does, which Delete waits for.
func (a *app) taskRunning(id string) bool {
	for _, x := range a.tasks.Peek() {
		if x.ID == id && x.Ended.IsZero() {
			return true
		}
	}
	if conv := a.convOf(id); conv != "" {
		st, ok := a.opt.Pilot.Conversation(conv)
		return ok && st.Running()
	}
	return false
}

// openConversation shows a task of History in its phone's thread: its
// conversation when Automan ran it, else the task.
func (a *app) openConversation(t gateway.TaskView) {
	ref := threadRef{Task: t.ID}
	if conv := a.convOf(t.ID); conv != "" {
		ref = threadRef{Conv: conv}
	}
	a.selectPhone(t.DeviceID)
	a.pickThread(t.DeviceID, ref)
}

// answered reports whether a step is the person's answer to an approval,
// as the gateway and the fake word it.
func answered(s gateway.StepView) bool {
	return strings.HasPrefix(s.Text, "You allowed") || strings.HasPrefix(s.Text, "You denied") ||
		s.Status == "approval_denied" && strings.HasPrefix(s.Text, "Waiting for you: ")
}

// summaryOf is the summary the agent gave phone_release, if any.
func summaryOf(t gateway.TaskView) string {
	sum := ""
	for _, s := range t.Steps {
		if s.Args == "" {
			continue
		}
		var a struct {
			Summary string `json:"summary"`
		}
		if json.Unmarshal([]byte(s.Args), &a) == nil && a.Summary != "" {
			sum = a.Summary
		}
	}
	return sum
}

// detail is the task chosen: its head, what the agent said it did, and its
// steps, replay or recording.
func (v *activityView) detail(id string) {
	a := v.a
	task := mg.NewMemoFunc(func() gateway.TaskView {
		for _, t := range a.history.Get() {
			if t.ID == id {
				return t
			}
		}
		return gateway.TaskView{ID: id}
	}, func(x, y gateway.TaskView) bool { return reflect.DeepEqual(x, y) })
	t := task.Peek()
	recs := mg.NewSignalFunc([]gateway.RecordingView(nil), nil)
	read := mg.NewSignal(false)
	if rf, ok := a.api.(recordingFinder); ok {
		a.async.Go(func() {
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
			defer cancel()
			list, _ := rf.Recordings(ctx, id) // an error: no recording to watch
			a.post(func() {
				recs.Set(list)
				read.Set(true)
			})
		})
	} else {
		read.Set(true)
	}
	app := appOf(t)
	col := appColor(nonEmpty(app, t.Title))
	mg.Row().Style(s.Gap(14), s.Align(s.Start), s.Wrap(true)).Children(func() {
		appIcon(nonEmpty(app, t.Title), 44, 10, 19, col)
		mg.Column().Style(s.Basis(220), s.Grow(1), s.MinWidth(0), s.Gap(sp1)).Children(func() {
			mg.Text(t.Title).Style(s.FontSize(fsTitle2), s.FontWeight(fwSemibold), s.LineHeight(1.3)).Role(mg.RoleHeading)
			now := v.c.Now()
			when := dayLabel(t.Started, now) + " " + t.Started.Format("15:04")
			mg.Text(strings.Join(nonBlank(t.Agent, t.DeviceName, when, elapsed(taskDuration(t, now))), " · ")).Style(secondary)
		})
		mg.Row().Style(s.Gap(sp2)).Children(func() {
			mg.Show(func() bool {
				return slices.ContainsFunc(a.devices.Get(), func(d gateway.DeviceView) bool { return d.Info.ID == t.DeviceID })
			}, func() {
				button(locales.ActivityOpenConversation(), btnOpt{}).OnClick(func() { a.openConversation(t) })
			})
			mg.Show(read.Get, func() {
				mg.Dynamic(func() { v.watchButton(t, recs.Get()) })
			})
			v.moreButton(t, func() bool { return len(recs.Get()) > 0 })
		})
	})
	if sum := summaryOf(t); sum != "" {
		mg.Text(sum).Style(s.FontSize(fsHeadline), s.LineHeight(1.55), s.MaxWidth(560))
	}
	mg.DynamicOn(v.mode.Get, func(m actMode) {
		switch m {
		case actReplay:
			v.replayView(task)
		case actRecording:
			mg.Dynamic(func() {
				if pl := v.rec.Get(); pl != nil && pl.task == id {
					v.recordingPanel(t, pl)
				}
			})
		default:
			v.steps(t, col)
		}
	})
}

// watchButton is Watch recording, a menu of them for a continued task (a
// recording for each stretch), or Watch replay for a task without one.
func (v *activityView) watchButton(t gateway.TaskView, recs []gateway.RecordingView) {
	watch := func(r gateway.RecordingView) {
		v.openRecording(t.ID, r)
		v.mode.Set(actRecording)
	}
	switch {
	case len(recs) == 1:
		button(locales.RecordingWatch(), btnOpt{icon: icPlay}).OnClick(func() { watch(recs[0]) })
	case len(recs) > 1:
		button(locales.RecordingWatch(), btnOpt{icon: icPlay}).PopoverMenuButton(func(m *mg.Menu) {
			for i, r := range recs {
				when := dayLabel(r.Stretch, v.c.Now()) + " " + r.Stretch.Format("15:04")
				m.Item(locales.RecordingStretch(i+1, when)).OnClick(func() { watch(r) })
			}
		})
	default:
		button(locales.ReplayWatch(), btnOpt{icon: icPlay}).Tooltip(locales.ReplayWatchTooltip()).OnClick(v.replay)
	}
}

// replay shows the task's replay.
func (v *activityView) replay() {
	v.closeRecording()
	v.mode.Set(actStepsReplay())
}

func actStepsReplay() actMode { return actReplay }

// moreButton is ⋯: Export, Watch replay of a task with a recording, and
// Delete, which asks first.
func (v *activityView) moreButton(t gateway.TaskView, recorded func() bool) {
	a := v.a
	button("", btnOpt{icon: icMore, label: locales.ActivityMoreActions()}).Style(s.Width(34), s.Padding(0)).PopoverMenuButton(func(m *mg.Menu) {
		m.Item(locales.ExportTask()).OnClick(func() { a.exportHistory([]string{t.ID}, t.Title) })
		if mg.Untrack(recorded) {
			m.Item(locales.ReplayMenuItem()).OnClick(v.replay)
		}
		m.Separator()
		del := m.Item(locales.ActivityDelete()).Danger()
		_, can := a.api.(taskDeleter)
		switch {
		case !can:
			del.Disabled(true).Tooltip(locales.ActivityDeleteUnsupported())
		case a.taskRunning(t.ID):
			del.Disabled(true).Tooltip(locales.ActivityDeleteRunning())
		case v.deleting.Peek() != "":
			del.Disabled(true)
		default:
			del.OnClick(func() {
				v.deleteOf = t
				v.asking.Set(true)
			})
		}
	})
}

// A step's picture on Activity's rail is stepThumbH high, and the rail
// stepRail wide.
const (
	stepThumbH = 48
	stepRail   = 28
)

// steps are the task's steps on a rail: each one's picture, or the
// person's mark, on a line that joins them; a click on a picture shows it
// large under its step.
func (v *activityView) steps(t gateway.TaskView, col string) {
	a := v.a
	n := len(t.Steps)
	mg.Column().Children(func() {
		sectionLabel(locales.ActivitySteps())
		mg.Column().Role(mg.RoleList).Children(func() {
			for i, st := range t.Steps {
				text, sub, kind := stepDisplay(t, i)
				you := kind == stepYou
				if sub == "" && you && st.Elapsed >= time.Second && answered(st) {
					sub = locales.ActivityAnsweredIn(elapsed(st.Elapsed))
				}
				key := fmt.Sprintf("%s/%d", t.ID, st.Index)
				shot := a.hasShots() && (st.Before != "" || st.After != "")
				open := func() bool { return shot && v.previews.Has(key) }
				mg.Row().Style(s.Gap(sp4), s.Align(s.Stretch)).Role(mg.RoleListItem).Children(func() {
					rail := mg.Column().Style(s.Width(stepRail), s.NoShrink(true), s.Align(s.Center), s.Padding(sp1, 0))
					rail.Draw(func(pt *mg.Painter, r mg.Rect) {
						top, bot, mid := r.Y, r.Y+r.H, r.Y+sp1+stepThumbH/2
						if i == 0 {
							top = mid
						}
						if i == n-1 {
							bot = mid
						}
						if bot > top {
							pt.Fill(mg.Rect{X: r.X + r.W/2 - 1, Y: top, W: 2, H: bot - top}, pal.line, 1)
						}
					})
					rail.Children(func() {
						switch {
						case you:
							mg.Box().Style(s.Width(stepRail), s.Height(stepThumbH), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								mg.Box().Style(s.Size(26), s.Radius(13), s.Background(pal.bg3), s.BorderWidth(2), s.BorderColor(pal.bg),
									s.Align(s.Center), s.Justify(s.Center)).Children(func() {
									mg.Icon(icPerson).Style(s.FontSize(iconSmall), s.TextColor(pal.ink2))
								})
							})
						case shot:
							mg.ButtonBase().Style(s.Radius(rSmall), s.NoShrink(true)).Label(locales.ActivityStepShotLabel(text)).Expanded(open).
								Tooltip(locales.ActivityShowShot()).OnClick(func() { v.previews.Toggle(key) }).Children(func() {
								a.shotView(t.DeviceID, st, stepThumbH, locales.ShotLabel(t.DeviceName), col)
							})
						default:
							stepThumb(col, stepThumbH)
						}
					})
					mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(sp1, 0), s.Gap(sp2)).Children(func() {
						mg.Column().Style(s.MinHeight(stepThumbH), s.Justify(s.Center), s.Gap(2)).Children(func() {
							// The passages of Automan's reply the person's message
							// quoted, above it.
							for _, q := range st.Quotes {
								quoteText(q, fsSmall, 0).Style(s.MarginBottom(2))
							}
							mg.Text(text).Style(s.FontSize(fsBody), s.LineHeight(1.4), s.When(you, s.FontWeight(fwSemibold)))
							if sub != "" {
								mg.Text(sub).Style(secondary)
							}
						})
						mg.Show(open, func() {
							a.shotView(t.DeviceID, st, 420, locales.ShotLabel(t.DeviceName), col).Style(s.MarginBottom(sp2))
						})
					})
				})
			}
		})
	})
}

// recordingPanel is Watch recording: the task's screen recording with its
// step marks, in the replay's panel.
func (v *activityView) recordingPanel(t gateway.TaskView, pl *recPlayer) {
	mg.Column().Style(replayPanel).Role(mg.RoleDialog).Label(locales.RecordingPanelLabel()).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Text(locales.RecordingPanelTitle(t.Title)).Style(headline, s.Grow(1))
			button(locales.ActivityPanelClose(), btnOpt{}).OnClick(func() {
				v.mode.Set(actSteps)
				v.closeRecording()
			})
		})
		v.a.recordingView(t, pl)
	})
}

var replayPanel = s.Of(s.Gap(sp4), s.Padding(sp5), s.Radius(rCard), s.BorderWidth(1), s.BorderColor(pal.line), s.Background(pal.bg2))

// replayStep is how long Play shows each step of a replay.
const replayStep = 1500 * time.Millisecond

// replayView is Watch replay: the task's steps one at a time, with the
// screenshot of each, on a timeline. Tasks with a screen recording play it
// instead (recordingPanel); this is the replay of those without.
func (v *activityView) replayView(task *mg.Memo[gateway.TaskView]) {
	a := v.a
	t := task.Peek()
	n := len(t.Steps)
	at := mg.NewSignal(0)
	playing := mg.NewSignal(false)
	mg.Watch(func() int {
		if !playing.Get() {
			return -1
		}
		return at.Get()
	}, func(i, _ int) {
		if i < 0 {
			return
		}
		mg.OnCleanup(v.c.After(replayStep, func() {
			if at.Peek() >= n-1 {
				playing.Set(false)
				return
			}
			at.Set(at.Peek() + 1)
		}))
	})
	mg.Column().Style(replayPanel).Role(mg.RoleDialog).Label(locales.ReplayPanelLabel()).Children(func() {
		mg.Row().Style(s.Gap(sp3), s.Align(s.Center)).Children(func() {
			mg.Text(locales.ReplayPanelTitle(t.Title)).Style(headline, s.Grow(1))
			button(locales.ActivityPanelClose(), btnOpt{}).OnClick(func() { v.mode.Set(actSteps) })
		})
		if n == 0 {
			mg.Text(locales.ReplayNoSteps()).Style(s.FontSize(fsBody), s.TextColor(pal.ink2))
			return
		}
		mg.Row().Style(s.Gap(sp5), s.Align(s.Start), s.Wrap(true)).Children(func() {
			mg.DynamicOn(at.Get, func(i int) {
				a.shotView(t.DeviceID, t.Steps[i], 420, locales.ShotLabel(t.DeviceName), appColor(nonEmpty(appOf(t), t.Title)))
			})
			mg.Column().Style(s.Basis(200), s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				mg.DynamicOn(at.Get, func(i int) {
					st := t.Steps[i]
					text, sub, _ := stepDisplay(t, i)
					mg.Text(locales.ReplayStepOf(i+1, n)).Style(caption, s.FontWeight(fwSemibold), s.TextColor(pal.ink3))
					for _, q := range st.Quotes {
						quoteText(q, fsBody, 0)
					}
					mg.Text(text).Style(s.FontSize(fsTitle3), s.FontWeight(fwSemibold), s.LineHeight(1.35))
					if sub != "" {
						mg.Text(sub).Style(s.FontSize(fsBody), s.TextColor(pal.ink2))
					}
					if !st.At.IsZero() {
						mg.Text(st.At.Format("15:04:05")).Style(secondary, s.TextColor(pal.ink3))
					}
				})
				mg.Row().Style(s.Gap(sp2), s.MarginTop(sp3)).Children(func() {
					button("", btnOpt{icon: icChevL, label: locales.ReplayPrevious()}).Style(s.Width(34), s.Padding(0)).
						Disabled(func() bool { return at.Get() == 0 }).
						OnClick(func() {
							playing.Set(false)
							if i := at.Peek(); i > 0 {
								at.Set(i - 1)
							}
						})
					play := func() string { return pickWord(playing.Get(), locales.ReplayPause(), locales.ReplayPlay()) }
					mg.ButtonBase().Style(buttonStyles[btnPrimary][0][0]).Label(play).OnClick(func() {
						if playing.Peek() {
							playing.Set(false)
							return
						}
						if at.Peek() >= n-1 {
							at.Set(0)
						}
						playing.Set(true)
					}).Children(func() {
						mg.Icon(func() *mg.SVG { return pick(playing.Get(), icPause, icPlay) }).Style(s.FontSize(iconBody))
						mg.Text(play).Style(s.NoWrap(true))
					})
					button("", btnOpt{icon: icChevR, label: locales.ReplayNext()}).Style(s.Width(34), s.Padding(0)).
						Disabled(func() bool { return at.Get() >= n-1 }).
						OnClick(func() {
							playing.Set(false)
							if i := at.Peek(); i < n-1 {
								at.Set(i + 1)
							}
						})
				})
			})
		})
		timeline := mg.Box().Style(s.Height(30), s.Width(s.Fill))
		timeline.Draw(func(pt *mg.Painter, r mg.Rect) {
			cur := at.Peek()
			pt.Fill(mg.Rect{X: r.X, Y: r.Y + 13, W: r.W, H: 4}, pal.bg3, 2)
			for i := range t.Steps {
				size, col := float32(10), pal.ink3
				if kindOf(t, i) == stepYou {
					size, col = 14, pal.ink
				}
				if i == cur {
					col = pal.accent
				}
				x := r.X + r.W*(float32(i)+0.5)/float32(max(n, 1))
				var ring, d mg.Path
				ring.Circle(x, r.Y+15, size/2+2)
				pt.FillPath(&ring, pal.bg2)
				d.Circle(x, r.Y+15, size/2)
				pt.FillPath(&d, col)
			}
		})
		mg.Effect(func() {
			at.Get()
			timeline.Repaint()
		})
		mg.Row().Children(func() {
			mg.Text(locales.ReplayTimelineHint()).Style(caption, s.Grow(1))
			mg.Text(clock(taskDuration(t, v.c.Now()))).Style(caption)
		})
	})
}

// pickWord is a where on, else b.
func pickWord(on bool, a, b string) string {
	if on {
		return a
	}
	return b
}

// openRecording starts playing a task's recording from its start.
func (v *activityView) openRecording(taskID string, rec gateway.RecordingView) {
	v.closeRecording()
	pl := newRecPlayer(v.a, taskID, rec)
	v.rec.Set(pl)
	v.a.recPlaying = pl
	pl.open(0, true)
}

// closeRecording stops the recording that plays.
func (v *activityView) closeRecording() {
	if pl := v.rec.Peek(); pl != nil {
		pl.stop()
		pl.closed = true
		if v.a.recPlaying == pl {
			v.a.recPlaying = nil
		}
		v.rec.Set(nil)
	}
}

// deleteTask deletes one task, from Delete in its ⋯ menu, once the person
// confirmed: its replay or recording closes, Activity leaves its detail
// and reads the history again.
func (v *activityView) deleteTask(t gateway.TaskView) {
	a := v.a
	d, ok := a.api.(taskDeleter)
	if !ok || v.deleting.Peek() != "" {
		return
	}
	if v.sel.Peek() == t.ID {
		v.mode.Set(actSteps)
		v.closeRecording() // before its file goes
	}
	v.deleting.Set(t.ID)
	conv := a.convOf(t.ID)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		err := d.DeleteTasks(ctx, []string{t.ID})
		a.post(func() {
			v.deleting.Set("")
			if err != nil {
				v.c.Toast(locales.ActivityDeleteFailed(err.Error()))
				return
			}
			a.forgetConversation(t.ID, conv)
			for _, st := range t.Steps {
				a.forgetMedia(st.Before, st.After)
			}
			// The task after it in the list shows instead, or the one
			// before at the end.
			tasks := slices.Clone(a.history.Peek())
			if i := slices.IndexFunc(tasks, func(x gateway.TaskView) bool { return x.ID == t.ID }); i >= 0 {
				tasks = slices.Delete(tasks, i, i+1)
				if v.sel.Peek() == t.ID {
					v.sel.Set("")
					if len(tasks) > 0 {
						v.sel.Set(tasks[min(i, len(tasks)-1)].ID)
					}
				}
				a.history.Set(tasks)
			}
			v.load()
			v.c.Toast(locales.ActivityDeleted(t.Title))
		})
	})
}

// reportHTML is a small, self-contained report of tasks, for a gateway
// that cannot export its own.
func reportHTML(tasks []gateway.TaskView) string {
	var b strings.Builder
	esc := html.EscapeString
	title := "Automan activity"
	if len(tasks) == 1 {
		title = tasks[0].Title
	}
	fmt.Fprintf(&b, "<!doctype html><meta charset=utf-8><title>%s</title>", esc(title))
	b.WriteString(`<style>body{font:15px/1.5 -apple-system,system-ui,sans-serif;max-width:680px;margin:40px auto;padding:0 20px;color:#1d1d22}small{color:#5b5b64}li{margin:6px 0}section{margin:0 0 40px}</style>`)
	if len(tasks) != 1 {
		fmt.Fprintf(&b, "<h1>%s</h1><p><small>%d tasks</small></p>", esc(title), len(tasks))
	}
	for _, t := range tasks {
		b.WriteString("<section>")
		fmt.Fprintf(&b, "<h2>%s</h2><p><small>%s · %s · %s · %s</small></p>", esc(t.Title), esc(t.Agent), esc(t.DeviceName),
			t.Started.Format("2006-01-02 15:04"), esc(elapsedIn(locales.In("en"), t.Ended.Sub(t.Started))))
		if s := summaryOf(t); s != "" {
			fmt.Fprintf(&b, "<p>%s</p>", esc(s))
		}
		b.WriteString("<ol>")
		for _, s := range t.Steps {
			text, sub := splitStep(s.Text)
			fmt.Fprintf(&b, "<li>%s", esc(text))
			if sub != "" {
				fmt.Fprintf(&b, "<br><small>%s</small>", esc(sub))
			}
			b.WriteString("</li>")
		}
		b.WriteString("</ol></section>")
	}
	b.WriteString("<p><small>Exported from Automan.</small></p>")
	return b.String()
}
