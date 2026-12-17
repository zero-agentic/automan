package ui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/operator"
	"github.com/zero-agentic/automan/internal/update"
)

// Updates. Automan looks for a new version at launch and every few hours
// (Options.Updates), quietly when that fails. A card above the sidebar's
// footer offers a newer version with its notes, Update now and Later.
// With Settings › Advanced › Update automatically on, Automan also installs
// it by itself once nobody has used Automan for a while and no agent works
// (update.Idle). After an update a card offers What's new: the changelog
// entries newer than the version that ran before, and the companion
// updates.

type updPhase int

const (
	updIdle        updPhase = iota
	updDownloading          // downloading and checking the release
	updReady                // staged; waiting for a quiet moment to restart
	updRestarting           // the helper waits for Automan to quit
	updFailed
)

// updProgress is how much of the release came down.
type updProgress struct{ done, total int64 }

// updateState is the client's side of updates: the sidebar's cards,
// Settings › Advanced and the dialogs read it.
type updateState struct {
	started bool
	// rel is a newer version, from the last check.
	rel      *mg.Signal[*update.Release]
	checking *mg.Signal[bool]
	asked    bool               // the person asked for the check under way
	checkErr *mg.Signal[string] // why the check the person asked for failed

	phase    *mg.Signal[updPhase]
	auto     bool // the install under way started by itself
	prog     *mg.Signal[updProgress]
	err      *mg.Signal[string]
	cancel   context.CancelFunc
	prepared *update.Prepared
	file     *mg.Signal[string] // a release downloaded for the person to install
	// state counts the changes made to the updater's state (changeUpdate),
	// which what reads update.Updater.State follows.
	state *mg.Signal[int]

	// notesOpen shows the release notes of rel, newsOpen What's new, this
	// version's notes with newsAll (from Settings); confirm asks before a
	// restart while something runs.
	notesOpen, newsOpen, newsAll, confirm *mg.Signal[bool]
	// notes is rel's changelog.json for its release notes; notesSeq counts
	// its fetches, notesGen the times the release notes closed.
	notes              *mg.Signal[relNotes]
	notesSeq, notesGen uint64

	lastInput time.Time // the person's last input in Automan's windows
	// An automatic install that failed (the network, a damaged download)
	// waits until retryAt, longer after each failure.
	retryAt  time.Time
	failures int

	// Tests replace these.
	quit     func()
	idleTime func() time.Duration
	first    time.Duration // the wait before the first check

	comp    map[string]*compAuto // automatic companion updates, by phone
	compVer *mg.Signal[int]      // counts comp state changes for bindings
}

func newUpdateState() *updateState {
	return &updateState{rel: mg.NewSignal[*update.Release](nil), checking: mg.NewSignal(false), checkErr: mg.NewSignal(""),
		phase: mg.NewSignal(updIdle), prog: mg.NewSignal(updProgress{}), err: mg.NewSignal(""), file: mg.NewSignal(""), state: mg.NewSignal(0),
		notesOpen: mg.NewSignal(false), newsOpen: mg.NewSignal(false), newsAll: mg.NewSignal(false), confirm: mg.NewSignal(false),
		notes: mg.NewSignalFunc(relNotes{}, nil), comp: map[string]*compAuto{}, compVer: mg.NewSignal(0)}
}

// retryDelays are the waits after automatic installs that failed in a row.
var retryDelays = []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour}

var icUpdate = mingcute("download_2_line")

// startUpdates begins checking for updates once the main window exists.
func (a *app) startUpdates() {
	st := a.upd
	if a.opt.Updates == nil || st.started {
		return
	}
	st.started = true
	if st.quit == nil {
		st.quit = func() { mygo.App.Quit() }
	}
	if st.idleTime == nil {
		st.idleTime = mygo.Power.IdleTime
	}
	if st.first == 0 {
		st.first = 10 * time.Second
	}
	if a.main != nil {
		// The person was using Automan until its window lost the keyboard,
		// and is again when it gets it back.
		a.main.OnBlur(func() { a.upd.lastInput = time.Now() })
		a.main.OnFocus(func() { a.upd.lastInput = time.Now() })
	}
	go a.updateLoop()
}

func (a *app) updateLoop() {
	first := time.NewTimer(a.upd.first)
	defer first.Stop()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	next := first.C
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-next:
			a.post(func() { a.checkUpdate(false) })
			next = time.After(update.CheckEvery)
		case <-tick.C:
			a.post(func() { a.updateTick(time.Now()) })
		}
	}
}

// changeUpdate edits the updater's state, which the cards follow.
func (a *app) changeUpdate(fn func(st *update.State)) {
	a.opt.Updates.Change(fn)
	a.upd.state.Set(a.upd.state.Peek() + 1)
}

// updaterState is the updater's state, followed.
func (a *app) updaterState() update.State {
	a.upd.state.Get()
	return a.opt.Updates.State()
}

// checkUpdate asks the feed for a newer version; manual is the person's
// Check now, which reports the answer.
func (a *app) checkUpdate(manual bool) {
	u, st := a.opt.Updates, a.upd
	if u == nil {
		return
	}
	if manual {
		st.asked = true
		st.checkErr.Set("")
	}
	if st.checking.Peek() {
		return
	}
	st.checking.Set(true)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
		defer cancel()
		r, err := u.Check(ctx)
		a.post(func() { a.checked(r, err) })
	})
}

func (a *app) checked(r *update.Release, err error) {
	st := a.upd
	st.checking.Set(false)
	asked := st.asked
	st.asked = false
	defer a.upd.state.Set(a.upd.state.Peek() + 1) // the check's time
	switch {
	case errors.Is(err, update.ErrDevelopment):
		if asked {
			st.checkErr.Set(locales.UpdateDevBuild())
		}
	case err != nil:
		a.logWarn("automan: update check failed", "err", err)
		if asked {
			st.checkErr.Set(locales.UpdateCheckFailed(updateError(err)))
		}
	default:
		if st.phase.Peek() == updReady && (r == nil || st.prepared == nil || r.Version != st.prepared.Release.Version) {
			// A newer release (or none) replaces the one waiting to restart.
			if st.prepared != nil && st.prepared.Staged != nil {
				st.prepared.Staged.Discard()
			}
			st.prepared = nil
			st.phase.Set(updIdle)
		}
		if ph := st.phase.Peek(); ph == updIdle || ph == updFailed {
			old := st.rel.Peek()
			if r == nil || old == nil || old.Version != r.Version || !sameAsset(old.Changelog, r.Changelog) {
				st.notesSeq++
				st.notes.Set(relNotes{})
			}
			if r != nil && (old == nil || old.Version != r.Version) {
				st.failures, st.retryAt = 0, time.Time{} // a new release starts afresh
			}
			st.rel.Set(r)
		}
		if r == nil && asked {
			a.toast(locales.UpdateUpToDateToast())
		}
	}
}

// updateTick runs every minute: it notes the person's input and, with
// automatic updates on, installs a release once everything is quiet.
func (a *app) updateTick(now time.Time) {
	st := a.upd
	if a.focused && st.idleTime != nil {
		if at := now.Add(-st.idleTime()); at.After(st.lastInput) {
			st.lastInput = at
		}
	}
	if !a.settings.Peek().AutoUpdate || a.opt.Updates == nil {
		return
	}
	a.companionTick(now)
	ok, why := update.Idle(now, a.activity(now))
	rel := st.rel.Peek()
	switch ph := st.phase.Peek(); {
	case ph == updReady && ok:
		a.restartForUpdate()
	case ph == updIdle && rel != nil && a.opt.Updates.Where().CanReplace():
		if u := a.opt.Updates.State(); update.Compare(u.Failed, rel.Version) == 0 {
			return // failed before: only the person's Update now tries again
		}
		if !ok {
			logf("automan: update %s waits: %s", rel.Version, why)
			return
		}
		if now.Before(st.retryAt) {
			return
		}
		a.installUpdate(true)
	}
}

// activity is what keeps Automan from restarting by itself.
func (a *app) activity(now time.Time) update.Activity {
	act := update.Activity{Needs: len(a.needs.Peek()), LastInput: a.upd.lastInput}
	for _, t := range a.tasks.Peek() {
		end := t.Ended
		if running(t.State) {
			act.Tasks++
			end = now
		}
		if end.After(act.LastTask) {
			act.LastTask = end
		}
	}
	if p := a.opt.Pilot; p != nil {
		for _, j := range p.Jobs() {
			if j.State == operator.JobRunning {
				act.Busy = append(act.Busy, locales.UpdateBusyJob(j.Spec.Heading()))
			}
		}
	}
	for _, d := range a.devices.Peek() {
		id := d.Info.ID
		if a.phone.pins.unlocking.PeekHas(id) {
			act.Busy = append(act.Busy, locales.UpdateBusyUnlocking(d.Info.Name))
		}
		if _, ok := a.phone.comp.installing.Peek()[id]; ok {
			act.Busy = append(act.Busy, locales.UpdateBusyInstalling(d.Info.Name))
		}
		if ca := a.upd.comp[id]; ca != nil && ca.running {
			act.Busy = append(act.Busy, locales.UpdateBusyUpdating(d.Info.Name))
		}
		if d.Status == gateway.DeviceInControl {
			act.Busy = append(act.Busy, locales.UpdateBusyControl(d.Info.Name))
		}
		// Unlock without asking ends when Automan quits: the person chose
		// how long it lasts, so an automatic update waits for its end.
		if d.UnlockUntil.After(now) {
			act.Busy = append(act.Busy, locales.UpdateBusyUnlockWindow(d.Info.Name))
		}
	}
	if a.link.pairing {
		act.Busy = append(act.Busy, locales.UpdateBusyPairing())
	}
	if pl := a.recPlaying; pl != nil && pl.running() {
		act.Busy = append(act.Busy, locales.UpdateBusyRecording())
	}
	return act
}

// installUpdate downloads and checks the release; auto is an update Automan
// started by itself, which restarts only while things stay quiet.
func (a *app) installUpdate(auto bool) {
	u, st := a.opt.Updates, a.upd
	rel := st.rel.Peek()
	if u == nil || rel == nil || st.phase.Peek() == updDownloading || st.phase.Peek() == updRestarting {
		return
	}
	if st.phase.Peek() == updReady && st.prepared != nil {
		st.auto = auto
		a.restartForUpdate()
		return
	}
	r := *rel
	ctx, cancel := context.WithCancel(a.ctx)
	st.auto, st.cancel = auto, cancel
	st.phase.Set(updDownloading)
	st.prog.Set(updProgress{total: r.Asset.Size})
	st.err.Set("")
	st.file.Set("")
	a.logInfo("automan: updating", "version", r.Version, "automatic", auto)
	a.async.Go(func() {
		p, err := u.Prepare(ctx, r, func(done, total int64) {
			a.post(func() { st.prog.Set(updProgress{done, total}) })
		})
		a.post(func() { a.prepared(p, err) })
	})
}

func (a *app) prepared(p *update.Prepared, err error) {
	st := a.upd
	st.cancel = nil
	if err != nil {
		if errors.Is(err, context.Canceled) {
			st.phase.Set(updIdle)
			return
		}
		a.logWarn("automan: update failed", "automatic", st.auto, "err", err)
		if st.auto {
			// Quietly, and again later: an hour, four, then once a day.
			st.failures++
			st.retryAt = time.Now().Add(retryDelays[min(st.failures, len(retryDelays))-1])
			st.phase.Set(updIdle)
			return
		}
		st.err.Set(updateError(err))
		st.phase.Set(updFailed)
		return
	}
	st.failures, st.retryAt = 0, time.Time{}
	switch p.Method {
	case update.MethodSelf:
		st.prepared = p
		st.phase.Set(updReady)
		if !st.auto {
			a.restartForUpdate()
			return
		}
		// Downloading took a while: restart only if it is still quiet,
		// else at a later tick, or when the person clicks Restart.
		if ok, _ := update.Idle(time.Now(), a.activity(time.Now())); ok {
			a.restartForUpdate()
		}
	case update.MethodInstaller:
		// The installer replaces Automan; it must not be running then.
		if err := mygo.Shell.OpenPath(p.File); err != nil {
			a.logWarn("automan: could not open the update's installer", "version", p.Release.Version, "err", err)
			st.err.Set(locales.UpdateOpenInstallerFailed(err.Error()))
			st.phase.Set(updFailed)
			return
		}
		a.opt.Updates.MarkRestart()
		st.phase.Set(updRestarting)
		a.logInfo("automan: quitting for the update's installer", "version", p.Release.Version)
		st.quit()
	default:
		st.file.Set(p.File)
		st.phase.Set(updIdle)
		a.reveal(p.File)
		a.toast(locales.UpdateDownloadedToast(p.Release.Version))
	}
}

// restartForUpdate swaps the staged version in once Automan quits, and
// quits. An automatic update brings the window back only if it was open.
func (a *app) restartForUpdate() {
	st := a.upd
	if st.prepared == nil || st.prepared.Staged == nil {
		return
	}
	hidden := a.main == nil || !a.main.IsVisible()
	opt := update.StartOptions{
		Background: st.auto,
		Args:       relaunchArgs(os.Args[1:], st.auto && hidden),
		Env:        relaunchEnv(os.Environ()),
	}
	if err := st.prepared.Staged.Swap(opt); err != nil {
		a.logWarn("automan: could not restart for the update", "version", st.prepared.Release.Version, "err", err)
		st.prepared.Staged.Discard()
		st.prepared = nil
		st.err.Set(updateError(err))
		st.phase.Set(updFailed)
		return
	}
	// Agents connected through `automan mcp` wait for the new version.
	a.opt.Updates.MarkRestart()
	st.phase.Set(updRestarting)
	a.logInfo("automan: restarting for the update", "version", st.prepared.Release.Version, "automatic", st.auto)
	st.quit()
}

// relaunchArgs are the arguments the new version starts with: those this
// one had, with --background when its window should stay closed.
func relaunchArgs(args []string, background bool) []string {
	var out []string
	for _, arg := range args {
		switch strings.TrimLeft(arg, "-") {
		case "background", "background=true", "background=false":
			continue
		}
		out = append(out, arg)
	}
	if len(out) > 0 && out[0] == "app" {
		out = out[1:]
	}
	if background {
		out = append(out, "--background")
	}
	return out
}

// relaunchEnv passes Automan's own variables to the new version (AUTOMAN_HOME,
// a test feed), which macOS's open would drop.
func relaunchEnv(environ []string) []string {
	var out []string
	for _, kv := range environ {
		if strings.HasPrefix(kv, "AUTOMAN_") || strings.HasPrefix(kv, "MYGO_AUTOMATION=") {
			out = append(out, kv)
		}
	}
	return out
}

// updateError words an update failure for the card.
func updateError(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, update.ErrChecksum):
		return locales.UpdateErrChecksum()
	case errors.Is(err, update.ErrSignature):
		return locales.UpdateErrSignature()
	case errors.Is(err, update.ErrNotarized):
		return locales.UpdateErrNotarized()
	case errors.Is(err, update.ErrNoAsset):
		return locales.UpdateErrNoAsset()
	case errors.Is(err, update.ErrStalled):
		return locales.UpdateErrStalled()
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne):
		return locales.UpdateErrNetwork()
	}
	msg := err.Error()
	if len(msg) > 200 {
		msg = strings.ToValidUTF8(msg[:200], "") + "…"
	}
	return msg
}

func (a *app) laterUpdate() {
	st := a.upd
	rel := st.rel.Peek()
	if rel == nil {
		return
	}
	v := rel.Version
	a.changeUpdate(func(u *update.State) {
		u.Later, u.LaterUntil = v, time.Now().Add(24*time.Hour)
	})
	if st.phase.Peek() == updFailed {
		st.err.Set("")
		st.phase.Set(updIdle)
	}
}

// updateNow is the card's Update now: with an agent at work, it asks first.
func (a *app) updateNow() {
	if act := a.activity(time.Now()); act.Tasks > 0 || len(act.Busy) > 0 {
		a.upd.confirm.Set(true)
		return
	}
	a.installUpdate(false)
}

// --- the sidebar cards ---

// updateCards are the update and What's new cards above the sidebar's
// footer.
func (a *app) updateCards() {
	if a.opt.Updates == nil {
		return
	}
	a.newsCard()
	a.companionByHandCards()
	a.updateCard()
}

// cardKey is what the update card shows: its phase, of which release.
type cardKey struct {
	phase updPhase
	rel   *update.Release
}

func (a *app) updateCard() {
	st := a.upd
	key := func() cardKey {
		k := cardKey{st.phase.Get(), st.rel.Get()}
		switch {
		case k.rel == nil && k.phase != updRestarting:
			return cardKey{}
		case k.phase == updIdle && a.updaterState().Snoozed(k.rel.Version, time.Now()):
			return cardKey{}
		}
		return k
	}
	mg.DynamicOn(key, func(k cardKey) {
		if k == (cardKey{}) {
			return
		}
		v := ""
		if k.rel != nil {
			v = k.rel.Version
		}
		sideCard(locales.UpdateCardLabel(), func() {
			head := func(title string) {
				mg.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
					mg.Icon(icUpdate).Style(s.FontSize(iconBody), s.TextColor(pal.accentInk))
					mg.Text(title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0))
				})
			}
			switch k.phase {
			case updDownloading:
				head(locales.UpdateDownloading(v))
				mg.ProgressBar(func() float64 {
					if p := st.prog.Get(); p.total > 0 {
						return float64(p.done) / float64(p.total)
					}
					return 0
				}).Style(s.Width(s.Fill)).Label(locales.UpdateDownloadLabel())
				mg.Row().Style(s.Align(s.Center)).Children(func() {
					mg.Text(func() string { p := st.prog.Get(); return locales.UpdateProgress(mb(p.done), mb(p.total)) }).
						Style(caption, s.Grow(1))
					quietButton(locales.UpdateCancel()).OnClick(func() {
						if st.cancel != nil {
							st.cancel()
						}
					})
				})
			case updReady:
				head(locales.UpdateReady(v))
				mg.Text(locales.UpdateReadyDetail()).Style(secondary)
				mg.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					button(locales.UpdateRestartNow(), btnOpt{kind: btnPrimary, small: true}).OnClick(func() {
						st.auto = false
						a.updateNow()
					})
				})
			case updRestarting:
				head(locales.UpdateRestarting())
				mg.ProgressBar(-1).Style(s.Width(s.Fill)).Label(locales.UpdateRestartingLabel())
			case updFailed:
				head(locales.UpdateFailedTitle())
				mg.Text(st.err).Style(s.FontSize(fsSmall), s.TextColor(pal.red)).Role(mg.RoleStatus)
				mg.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					button(locales.UpdateTryAgain(), btnOpt{small: true}).OnClick(func() {
						st.err.Set("")
						st.phase.Set(updIdle)
						a.updateNow()
					})
					quietButton(locales.UpdateLater()).OnClick(a.laterUpdate)
				})
			default:
				head(locales.UpdateAvailableTitle())
				// The version on a line of its own, under the title, which
				// would otherwise break inside it in the narrow sidebar.
				mg.Text(locales.UpdateAvailableVersion(v)).Style(secondary, s.Margin(-2, 0, 0, 22))
				if k.rel.NotesIn(i18n.Locale()) != "" || k.rel.Changelog != nil {
					linkButton(locales.UpdateWhatsNew()).Label(locales.UpdateWhatsNewIn(v)).Style(s.AlignSelf(s.Start)).
						OnClick(func() { st.notesOpen.Set(true) })
				}
				a.updateActions(*k.rel)
			}
		})
	})
}

// updateActions are the card's buttons for the way this installation
// updates.
func (a *app) updateActions(rel update.Release) {
	st := a.upd
	loc := a.opt.Updates.Where()
	m := a.opt.Updates.MethodFor(rel)
	if m == update.MethodManager {
		mg.Text(locales.UpdateManagerInstalled()).Style(secondary)
		quietButton(locales.UpdateLater()).Style(s.AlignSelf(s.Start)).OnClick(a.laterUpdate)
		return
	}
	downloaded := func() bool { return m == update.MethodDownload && st.file.Get() != "" }
	if m == update.MethodDownload && loc.Problem != "" {
		mg.Text(whereProblem(loc.Problem)).Style(caption)
	}
	mg.Show(downloaded, func() {
		mg.Text(locales.UpdateDownloadedHint()).Style(caption)
	})
	label := func() string {
		switch {
		case m == update.MethodInstaller:
			return locales.UpdateDownloadInstall()
		case downloaded():
			return locales.UpdateShowDownload()
		case m == update.MethodDownload:
			return locales.UpdateDownload()
		}
		return locales.UpdateNowButton()
	}
	mg.Row().Style(s.Gap(10), s.Align(s.Center), s.MarginTop(2)).Children(func() {
		mg.DynamicOn(label, func(text string) {
			button(text, btnOpt{kind: btnPrimary, small: true, label: locales.UpdateActionLabel(text, rel.Version)}).OnClick(func() {
				if downloaded() {
					a.reveal(st.file.Peek())
					return
				}
				a.updateNow()
			})
		})
		quietButton(locales.UpdateLater()).OnClick(a.laterUpdate)
	})
	if page := update.ReleasePage(rel.Tag); m == update.MethodDownload && page != "" {
		linkButton(locales.UpdateReleasePage()).Label(locales.UpdateReleasePageLabel(rel.Version)).Style(s.AlignSelf(s.Start)).OnClick(func() {
			a.async.Go(func() {
				if err := mygo.Shell.OpenExternal(page); err != nil {
					a.post(func() { a.toast(locales.UpdateReleasePageFailed(err.Error())) })
				}
			})
		})
	}
}

// newsShown is what What's new shows: a title, a line for the card, the
// Markdown of the dialog, and whether it shows at all.
type newsShown struct {
	title, line, md string
	show            bool
}

// news is what What's new shows, of this version alone with all (from
// Settings), followed.
func (a *app) news(all bool) newsShown {
	st := a.updaterState()
	from := st.NotesFrom
	if all && !update.IsRelease(from) {
		from = ""
	}
	var parts []string
	if update.IsRelease(from) || all {
		entries := update.Since(update.ParseChangelog(a.opt.Changelog), from, a.opt.Version)
		if tr := update.InLanguage(a.opt.ChangelogTranslations, i18n.Locale()); tr != "" {
			entries = update.Translate(entries, update.ParseChangelog(tr))
		}
		if md := update.Markdown(entries, locales.DayOtherYear); md != "" {
			parts = append(parts, md)
		}
	}
	appUpdated := update.IsRelease(st.NotesFrom)
	if len(st.Changes) > 0 && (!all || appUpdated) {
		var b strings.Builder
		b.WriteString("### " + locales.UpdateNewsCompanionHeading() + "\n")
		for _, ch := range st.Changes {
			b.WriteString("\n- " + locales.UpdateNewsCompanionLine(ch.Device, ch.To))
			if !ch.At.IsZero() {
				b.WriteString(locales.UpdateNewsAt(ch.At.Local()))
			}
		}
		parts = append(parts, b.String())
	}
	md := strings.Join(parts, "\n\n")
	switch {
	case all:
		if md == "" {
			md = locales.UpdateNewsNoNotes()
		}
		return newsShown{locales.UpdateWhatsNewIn(a.opt.Version), "", md, true}
	case appUpdated:
		if md == "" {
			md = locales.UpdateNewsUpdatedTo(a.opt.Version)
		}
		return newsShown{locales.UpdateWhatsNewIn(a.opt.Version), locales.UpdateNewsNow(a.opt.Version), md, true}
	case len(st.Changes) > 0:
		last := st.Changes[len(st.Changes)-1]
		line := locales.UpdateNewsOnPhone(last.Device)
		if n := len(st.Changes); n > 1 {
			line = locales.UpdateNewsOnPhones(n)
		}
		return newsShown{locales.UpdateNewsCompanionUpdated(), line, md, true}
	}
	return newsShown{}
}

// newsCard is What's new after an update, until the person dismisses it.
func (a *app) newsCard() {
	news := mg.NewMemo(func() newsShown { return a.news(false) })
	mg.Show(func() bool { return news.Get().show }, func() {
		title := func() string {
			if update.IsRelease(a.updaterState().NotesFrom) {
				return locales.UpdateNewsCardTitle()
			}
			return news.Get().title
		}
		sideCard(locales.UpdateWhatsNew(), func() {
			mg.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				mg.Icon(icSparkle).Style(s.FontSize(iconBody), s.TextColor(pal.accentInk))
				mg.Text(title).Style(s.FontSize(fsBody), s.FontWeight(fwSemibold), s.Grow(1), s.MinWidth(0))
				mg.ButtonBase().Label(locales.UpdateNewsDismissLabel()).Tooltip(locales.UpdateNewsDismiss()).Style(cardX).OnClick(a.dismissNews).
					Children(func() { mg.Icon(icX).Style(s.FontSize(iconMicro)) })
			})
			mg.Show(func() bool { return news.Get().line != "" }, func() {
				mg.Text(func() string { return news.Get().line }).Style(secondary)
			})
			linkButton(locales.UpdateNewsSee()).Style(s.AlignSelf(s.Start)).OnClick(func() {
				a.upd.newsAll.Set(false)
				a.upd.newsOpen.Set(true)
			})
		})
	})
}

func (a *app) dismissNews() {
	a.changeUpdate(func(st *update.State) { st.NotesFrom, st.Changes = "", nil })
}

// updateDialogs are the release notes, What's new and the question before
// a restart, over the main window.
func (a *app) updateDialogs() {
	st := a.upd
	if a.opt.Updates == nil {
		return
	}
	mg.Watch(st.notesOpen.Get, func(open, was bool) {
		if was && !open {
			st.notesGen++
			n := st.notes.Peek()
			n.failed = ""
			st.notes.Set(n)
		}
	})
	mg.Watch(func() *update.Release {
		if st.notesOpen.Get() {
			return st.rel.Get()
		}
		return nil
	}, func(r, _ *update.Release) {
		if r != nil {
			a.loadReleaseNotes()
		}
	})
	sheet(st.notesOpen, func() {
		mg.DynamicOn(func() notesShown {
			r := st.rel.Get()
			if r == nil {
				return notesShown{}
			}
			return a.releaseNotes(*r, st.notes.Get())
		}, func(n notesShown) {
			if n.title == "" {
				return
			}
			a.notesDialog(n.title, n.day, n.md, n.loading, func() {
				if ph := st.phase.Peek(); ph == updIdle || ph == updFailed {
					button(locales.UpdateNowButton(), btnOpt{kind: btnPrimary}).OnClick(func() {
						st.notesOpen.Set(false)
						a.updateNow()
					})
				}
			}, func() { st.notesOpen.Set(false) })
		})
	})
	// Closing What's new after an update, however it closes, dismisses
	// its card.
	mg.Watch(st.newsOpen.Get, func(open, was bool) {
		if was && !open && !st.newsAll.Peek() {
			a.dismissNews()
		}
	})
	sheet(st.newsOpen, func() {
		n := mg.NewMemo(func() newsShown { return a.news(st.newsAll.Get()) })
		mg.DynamicOn(n.Get, func(n newsShown) {
			a.notesDialog(n.title, time.Time{}, n.md, false, nil, func() { st.newsOpen.Set(false) })
		})
	})
	mg.AlertDialog(st.confirm, locales.UpdateConfirmTitle(), func() string {
		msg := locales.UpdateConfirmMessage()
		if act := a.activity(time.Now()); act.Tasks > 0 {
			msg = locales.SentencePair(msg, locales.UpdateConfirmTask())
		} else if len(act.Busy) > 0 {
			msg = locales.SentencePair(msg, locales.UpdateConfirmBusy(strings.Join(act.Busy, locales.ListSeparator())))
		}
		return msg
	},
		mg.AlertButton{Label: locales.UpdateCancel()},
		mg.AlertButton{Label: locales.UpdateNowButton(), OnClick: func() { a.installUpdate(false) }})
}

// releaseDay is the day a release came out: the day of its feed time in
// Asia/Shanghai, which its changelog heading gives it too (docs/RELEASING.md)
// and What's new shows. It is that day's midnight in UTC, as the
// changelog's dates are, so it reads the same by every clock; by the local
// clock, a release made early in the Shanghai day would read the day before
// west of Shanghai. No time gives no day.
func releaseDay(date time.Time) time.Time {
	if date.IsZero() {
		return date
	}
	y, m, d := date.In(shanghai).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// shanghai is Asia/Shanghai's time, the zone releases are dated in: UTC+8
// without daylight saving time, so no time zone database is needed.
var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

// relNotes is the changelog.json of version ver, or the fetch of rel's
// under way, or the version whose fetch failed while the notes were open.
type relNotes struct {
	ver     string
	entries []update.ChangelogEntry
	loading bool
	failed  string
}

// loadReleaseNotes fetches rel's changelog.json once per version, for the
// release notes to show every release since the running version.
func (a *app) loadReleaseNotes() {
	u, st := a.opt.Updates, a.upd
	rel, n := st.rel.Peek(), st.notes.Peek()
	if u == nil || rel == nil || rel.Changelog == nil || n.ver == rel.Version || n.loading || n.failed == rel.Version {
		return
	}
	r := *rel
	st.notesSeq++
	seq, gen := st.notesSeq, st.notesGen
	n.loading = true
	st.notes.Set(n)
	a.async.Go(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		defer cancel()
		entries, err := u.Changelog(ctx, r)
		a.post(func() {
			if st.notesSeq != seq {
				return
			}
			if err == nil {
				st.notes.Set(relNotes{ver: r.Version, entries: entries})
				return
			}
			a.logWarn("automan: release notes changelog failed", "version", r.Version, "err", err)
			n := st.notes.Peek()
			n.loading = false
			if st.notesOpen.Peek() && st.notesGen == gen {
				n.failed = r.Version
			}
			st.notes.Set(n)
			if st.notesOpen.Peek() && st.notesGen != gen {
				a.loadReleaseNotes() // closed and opened again while it ran
			}
		})
	})
}

func sameAsset(a, b *update.Asset) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// notesShown is what the release notes show.
type notesShown struct {
	title, md string
	day       time.Time
	loading   bool
}

// releaseNotes is what the release notes of r show: every release since
// the running version when n has more than one, else r's own notes.
func (a *app) releaseNotes(r update.Release, n relNotes) notesShown {
	title := "Automan " + r.Version
	if n.loading && n.ver != r.Version {
		return notesShown{title: title, day: releaseDay(r.Date), loading: true}
	}
	if n.ver == r.Version && len(n.entries) > 0 {
		from := nonEmpty(a.opt.Version, a.opt.Updates.Version)
		entries := update.Since(update.ChangelogEntriesIn(n.entries, i18n.Locale()), from, r.Version)
		if len(entries) > 1 {
			return notesShown{title: locales.UpdateWhatsNewIn(r.Version), md: update.Markdown(entries, locales.DayOtherYear)}
		}
		if len(entries) == 1 && entries[0].Body != "" {
			day := entries[0].Date
			if day.IsZero() {
				day = releaseDay(r.Date)
			}
			return notesShown{title: title, md: entries[0].Body, day: day}
		}
	}
	return notesShown{title: title, md: r.NotesIn(i18n.Locale()), day: releaseDay(r.Date)}
}

// notesDialog shows release notes: a title, the day (none when date is
// zero), the Markdown or a progress bar while loading, and Close with
// extra's buttons beside it.
func (a *app) notesDialog(title string, date time.Time, md string, loading bool, extra func(), done func()) {
	mg.Column().Style(s.Width(520), s.MaxWidth(640), s.Gap(sp4)).Children(func() {
		mg.Column().Style(s.Gap(2)).Children(func() {
			mg.Text(title).Style(titleText).Role(mg.RoleHeading)
			if !date.IsZero() {
				mg.Text(locales.DayOtherYear(date)).Style(secondary)
			}
		})
		if loading {
			mg.ProgressBar(-1).Style(s.Width(s.Fill)).Label(locales.UpdateWhatsNew())
		} else {
			mg.ScrollView().Style(s.MaxHeight(420)).Children(func() { markdown.View(md, nil) })
		}
		mg.Row().Style(s.Gap(sp2), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			button(locales.UpdateClose(), btnOpt{}).OnClick(done)
			if extra != nil {
				extra()
			}
		})
	})
}

func mb(n int64) string {
	switch {
	case n >= 10<<20:
		return fmt.Sprintf("%d MB", n>>20)
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	if kb := (n + 1023) >> 10; kb < 1024 {
		return fmt.Sprintf("%d KB", kb)
	}
	return "1.0 MB"
}

// --- Settings › Advanced ---

// settingsUpdates is Settings › Advanced's part about updates: Update
// automatically, Check now and What's new; Automan's version alone where
// it has no updater.
func (a *app) settingsUpdates() {
	if a.opt.Updates == nil {
		if a.opt.Version != "" {
			mg.Text("Automan "+a.opt.Version).Style(s.FontSize(fsCaption), s.TextColor(pal.ink3))
		}
		return
	}
	st := a.upd
	mg.Column().Style(s.Gap(10)).Label(locales.UpdateSettingsTitle()).Children(func() {
		settingsHeading(locales.UpdateSettingsTitle(), "")
		group().Children(func() {
			a.settingToggle(locales.UpdateSettingsAuto(), locales.UpdateSettingsAutoDesc(), false, func(s *Settings) *bool { return &s.AutoUpdate }, nil)
			title := "Automan " + nonEmpty(a.opt.Version, update.DevVersion)
			groupRow(mg.Row().Style(s.Gap(sp4), s.Align(s.Center)), false).Children(func() {
				mg.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					mg.Text(title).Style(s.FontWeight(fwMedium))
					mg.Text(a.updateLine).Style(secondary, s.LineHeight(1.4))
				})
				button(locales.UpdateCheckNow(), btnOpt{}).Disabled(st.checking).OnClick(func() { a.checkUpdate(true) })
			})
			settingRow(locales.UpdateWhatsNew(), locales.UpdateSettingsNewsDesc(), true, func() {
				button(locales.UpdateShow(), btnOpt{label: locales.UpdateShowLabel()}).OnClick(func() {
					st.newsAll.Set(true)
					st.newsOpen.Set(true)
				})
			})
		})
	})
}

// updateLine says where updates stand, for Settings, followed.
func (a *app) updateLine() string {
	st := a.upd
	u := a.opt.Updates
	us := a.updaterState()
	rel := st.rel.Get()
	var line string
	switch {
	case !update.IsRelease(a.opt.Version):
		return locales.UpdateLineDev()
	case st.checking.Get():
		line = locales.UpdateLineChecking()
	case st.checkErr.Get() != "":
		line = st.checkErr.Get()
	case rel != nil:
		line = locales.UpdateLineAvailable(rel.Version)
	case !us.Checked.IsZero():
		line = locales.UpdateLineUpToDate(agoLine(us.Checked, time.Now()))
	default:
		line = locales.UpdateLineEvery()
	}
	if loc := u.Where(); !loc.CanReplace() {
		switch {
		case loc.Method == update.MethodManager:
			line = locales.SentencePair(line, locales.UpdateLineManager())
		case loc.Problem != "":
			line = locales.SentencePair(line, whereProblem(loc.Problem))
		}
	}
	if us.Failed != "" && rel != nil && update.Compare(us.Failed, rel.Version) == 0 && us.FailedWhy != "" {
		line = locales.SentencePair(line, locales.UpdateLineLastFailed(us.FailedWhy))
	}
	return line
}

func agoLine(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return locales.UpdateAgoNow()
	case d < time.Hour:
		return locales.UpdateAgoMinutes(max(1, int(d/time.Minute)))
	case d < 24*time.Hour:
		return locales.UpdateAgoHours(max(1, int(d/time.Hour)))
	}
	return locales.UpdateAgoDay(t.Local())
}
