package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/telemetry"
)

// Feedback goes to GitHub: Send Feedback writes it here, then opens a new
// issue with it filled in, which the person reads and submits with their
// GitHub account (telemetry.IssueURL). The issue is public.

// feedbackForm is the Send Feedback dialog's. It is the app's, as the menus
// open it, and a draft not sent stays until Automan quits.
type feedbackForm struct {
	open           *mg.Signal[bool]
	title, message *mg.Signal[string]
	// attach attaches the diagnostics, which review shows.
	attach, review *mg.Signal[bool]
	diag           *mg.Signal[telemetry.Diagnostics]
	reading        *mg.Signal[bool]
	err            *mg.Signal[string]
	seq            int
}

func newFeedbackForm() *feedbackForm {
	return &feedbackForm{open: mg.NewSignal(false), title: mg.NewSignal(""), message: mg.NewSignal(""),
		attach: mg.NewSignal(false), review: mg.NewSignal(false),
		diag: mg.NewSignalFunc(telemetry.Diagnostics{}, nil), reading: mg.NewSignal(false), err: mg.NewSignal("")}
}

// openFeedback opens Send Feedback, from the Help menu, the menu bar
// icon's menu and Settings.
func (a *app) openFeedback() {
	tel := a.opt.Telemetry
	if tel == nil {
		return
	}
	fb := a.fb
	if !fb.open.Peek() && fb.message.Peek() == "" && fb.title.Peek() == "" {
		fb.attach.Set(true)
	}
	fb.open.Set(true)
	fb.err.Set("")
	a.showMain()
	// The diagnostics are read again each time: the phones and the logs
	// change.
	fb.seq++
	seq := fb.seq
	fb.reading.Set(true)
	var phones []driver.Info
	for _, d := range a.devices.Peek() {
		phones = append(phones, d.Info)
	}
	extra := a.diagnosticLines()
	tn, _ := a.api.(tailnetter)
	a.async.Go(func() {
		if tn != nil {
			ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
			extra = append(extra, tailnetDiagnostics(ctx, tn, phones)...)
			cancel()
		}
		d := tel.Diagnostics(phones, extra...)
		a.post(func() {
			if seq == fb.seq {
				fb.diag.Set(d)
				fb.reading.Set(false)
			}
		})
	})
}

// recordingSize names the recording size setting for the diagnostics.
func recordingSize(smaller bool) string {
	if smaller {
		return "smaller"
	}
	return "original"
}

// diagnosticLines are what the client adds to the diagnostics: settings
// that change how Automan behaves, and the modes that are not the default.
func (a *app) diagnosticLines() []string {
	st := a.settings.Peek()
	onOff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	lines := []string{fmt.Sprintf("Settings: default mode %s · unlock from computer %s · hide codes %s · record %s · recordings %s · keep %s · remote agents %s · developer mode %s",
		st.Mode, onOff(st.UnlockFromComputer), onOff(st.HideCodes), onOff(st.Record), recordingSize(st.SmallerRecordings), keepLabelIn(locales.In("en"), st.KeepDays),
		onOff(st.RemoteAgents), onOff(st.DeveloperMode))}
	if v := videoLineIn(locales.In("en"), a); v != "" {
		lines = append(lines, "Video: "+v)
	}
	lines = append(lines, a.modeDiagnostics()...)
	// Why the companion's service did not come on, as the phone showed it
	// (issue #56), for the phones connected now: telemetry puts their
	// tags in place of their ids.
	for _, id := range slices.Sorted(maps.Keys(a.phone.comp.failure)) {
		if a.device(id) != nil {
			lines = append(lines, fmt.Sprintf("Companion on %s: %s", id, a.phone.comp.failure[id]))
		}
	}
	return lines
}

// modeDiagnostics say which modes are not the default (GitHub issue
// #156): the agents with a mode of their own, and the running tasks' modes
// with where each comes from. Telemetry puts the phones' tags in place of
// their ids.
func (a *app) modeDiagnostics() []string {
	var lines, names []string
	if gw := a.agents.gw.Peek(); gw.Loaded {
		for _, ag := range gw.List {
			if ag.Approved && ag.Mode != "" {
				names = append(names, ag.Name+" "+string(ag.Mode))
			}
		}
	}
	if len(names) > 0 {
		lines = append(lines, "Agents with a mode of their own (Settings › Agents): "+strings.Join(names, ", "))
	}
	from := map[policy.ModeFrom]string{policy.ModeFromDefault: "the default", policy.ModeFromAgent: "the agent's",
		policy.ModeFromSession: "the conversation's", policy.ModeFromTask: "the agent asked for read-only"}
	for _, t := range a.tasks.Peek() {
		if running(t.State) && t.Mode != "" {
			lines = append(lines, fmt.Sprintf("Task on %s: %s, %s", t.DeviceID, t.Mode, from[t.ModeFrom]))
		}
	}
	return lines
}

// feedback is what the dialog holds, as telemetry.Feedback, followed.
func (a *app) feedback() telemetry.Feedback {
	fb := a.fb
	f := telemetry.Feedback{Title: fb.title.Get(), Message: fb.message.Get(), Version: a.opt.Telemetry.VersionLine()}
	if fb.attach.Get() && !fb.reading.Get() {
		d := fb.diag.Get()
		f.Diagnostics = &d
	}
	return f
}

// feedbackDialog is Send Feedback over the main window: a title, a message
// and the diagnostics, which the person can read, then GitHub.
func (a *app) feedbackDialog() {
	if a.opt.Telemetry == nil {
		return
	}
	fb := a.fb
	c := mg.Current()
	sheet(fb.open, func() {
		mg.Column().Style(s.Width(560), s.Gap(12)).Label(locales.FeedbackTitle()).Children(func() {
			mg.Text(locales.FeedbackTitle()).Style(titleText).Role(mg.RoleHeading)
			mg.Text(locales.FeedbackIntro()).Style(secondary)
			mg.TextInput(fb.title).Placeholder(locales.FeedbackTitlePlaceholder()).Label(locales.FeedbackTitleField())
			mg.TextArea(fb.message).Placeholder(locales.FeedbackMessagePlaceholder()).Lines(5, 10).Label(locales.FeedbackMessageField()).AutoFocus()
			mg.Column().Style(s.Gap(4)).Children(func() {
				mg.Checkbox(fb.attach, locales.FeedbackAttach())
				mg.Show(fb.attach, func() {
					mg.Row().Style(s.Gap(8), s.PaddingLeft(26), s.Align(s.Center)).Children(func() {
						mg.Text(locales.FeedbackRedacted()).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3), s.Grow(1), s.MinWidth(0))
						mg.DynamicOn(fb.review.Get, func(on bool) {
							label, aria := locales.FeedbackReview(), locales.FeedbackReviewLabel()
							if on {
								label, aria = locales.FeedbackHide(), locales.FeedbackHideLabel()
							}
							button(label, btnOpt{small: true, label: aria}).OnClick(func() { fb.review.Set(!on) })
						})
					})
					mg.Show(func() bool { return fb.review.Get() && !fb.reading.Get() }, func() {
						mg.ScrollView().Style(codeScroll, s.MaxHeight(240)).Children(func() {
							mg.Text(func() string { return fb.diag.Get().String() }).Style(s.Font("monospace"), s.FontSize(11.5)).Selectable()
						})
					})
				})
			})
			mg.Text(func() string {
				note := locales.FeedbackNote()
				if fb.attach.Get() && !fb.reading.Get() {
					if _, cut := telemetry.IssueURL(a.feedback()); cut {
						note = locales.SentencePair(note, locales.FeedbackCut())
					}
				}
				return note
			}).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
			redText(fb.err)
			mg.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				button(locales.FeedbackCopy(), btnOpt{icon: icCopy, label: locales.FeedbackCopyLabel()}).Tooltip(locales.FeedbackCopyTooltip()).
					OnClick(func() { copyText(c, a.feedback().Text(), locales.FeedbackCopied()) })
				button(locales.FeedbackCancel(), btnOpt{}).OnClick(func() { fb.open.Set(false) })
				cannot := func() bool { return strings.TrimSpace(fb.message.Get()) == "" || fb.attach.Get() && fb.reading.Get() }
				button(locales.FeedbackOpen(), btnOpt{kind: btnPrimary}).Disabled(cannot).OnClick(func() { a.openIssue(c) })
			})
		})
	})
}

// openIssue opens the new issue in the browser and closes the dialog.
func (a *app) openIssue(c *mg.Context) {
	fb := a.fb
	u, _ := telemetry.IssueURL(a.feedback())
	fb.err.Set("")
	openURL(c, u, func(err error) {
		if err != nil {
			fb.err.Set(locales.FeedbackBrowserFailed(err.Error()))
			return
		}
		fb.open.Set(false)
		fb.title.Set("")
		fb.message.Set("")
		fb.attach.Set(false)
		fb.review.Set(false)
		c.Toast(locales.FeedbackThanks())
	})
}
