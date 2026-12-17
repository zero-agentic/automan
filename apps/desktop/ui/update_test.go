package ui

import (
	"context"
	"crypto/sha256"
	hexenc "encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/update"
)

// fakeInstaller stands in for Automan.app's installer: it records what it
// staged and how the swap was asked to start the new version.
type fakeInstaller struct {
	mu     sync.Mutex
	staged [][]byte
	swaps  []update.StartOptions
}

func (f *fakeInstaller) Stage(_ context.Context, file string, r update.Release) (update.Staged, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.staged = append(f.staged, data)
	f.mu.Unlock()
	return fakeStaged{f}, nil
}

type fakeStaged struct{ f *fakeInstaller }

func (s fakeStaged) Swap(opt update.StartOptions) error {
	s.f.mu.Lock()
	s.f.swaps = append(s.f.swaps, opt)
	s.f.mu.Unlock()
	return nil
}
func (fakeStaged) Discard() {}

func (f *fakeInstaller) swapped() []update.StartOptions {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]update.StartOptions(nil), f.swaps...)
}

const (
	testNotes   = "- Faster mirroring\n- Automan updates itself"
	testNotesZh = "- 镜像更快了\n- Automan 会自己更新"
	// feedDate is when the feed's release came out: 7:30 on 7 November in
	// Asia/Shanghai, which is still 6 November by UTC and west of it.
	feedDate = "2026-11-06T23:30:00Z"
	// feedDay is the day its release notes give it, by every clock: the
	// day in Asia/Shanghai, as What's new gives the changelog's.
	feedDay = "November 7, 2026"
)

// feed serves latest.json for version and its zip.
func feed(t *testing.T, version string) (*httptest.Server, []byte) {
	t.Helper()
	asset := []byte("the zip of Automan.app " + version)
	h := sha256.Sum256(asset)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			fmt.Fprintf(w, `{"version": %q, "tag": "v%s", "date": %q, "notes": %q, "localized_notes": {"zh-Hans": %q}, "assets": {%q: {"url": %q, "sha256": %q, "size": %d}}}`,
				version, version, feedDate, testNotes, testNotesZh, update.Platform(), srv.URL+"/Automan.zip", hexenc.EncodeToString(h[:]), len(asset))
		case "/Automan.zip":
			w.Write(asset)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, asset
}

type updateTest struct {
	*testApp
	u     *update.Updater
	in    *fakeInstaller
	quits int
}

// newUpdateTest is a client of version 2026.1107.1 with a feed that offers
// 2026.1107.2, and an installation that can replace itself.
func newUpdateTest(t *testing.T, s fakeapi.Scenario) *updateTest {
	t.Helper()
	srv, _ := feed(t, "2026.1107.2")
	ut := &updateTest{testApp: newTestApp(t, s), in: &fakeInstaller{}}
	dir := t.TempDir()
	ut.u = &update.Updater{
		Version: "2026.1107.1", Feed: srv.URL + "/latest.json",
		Location:  update.Location{Method: update.MethodSelf, App: filepath.Join(dir, "Automan.app")},
		Installer: ut.in, Cache: filepath.Join(dir, "cache"), Downloads: filepath.Join(dir, "Downloads"),
		StatePath: filepath.Join(dir, "update.json"),
	}
	ut.opt.Updates, ut.opt.Version = ut.u, "2026.1107.1"
	ut.settings.Update(func(st *Settings) { st.AutoUpdate = true })
	ut.upd.quit = func() { ut.quits++ }
	ut.upd.idleTime = func() time.Duration { return time.Hour }
	return ut
}

func (ut *updateTest) check(t *testing.T) {
	t.Helper()
	ut.checkUpdate(false)
	ut.waitFor(t, "the update check", func() bool { return !ut.upd.checking.Peek() })
}

func TestUpdateCardThenUpdateNow(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.check(t)
	if rel := ut.upd.rel.Peek(); rel == nil || rel.Version != "2026.1107.2" {
		t.Fatalf("no release after the check: %+v", rel)
	}
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if !tt.HasText("New version available") || !tt.HasText("Automan 2026.1107.2") {
		t.Fatalf("no update card: %q", tt.Texts())
	}
	press(t, tt, "What's new in Automan 2026.1107.2")
	settle(tt)
	if !tt.HasText("Faster mirroring") || !tt.HasText(feedDay) {
		t.Errorf("the release notes: %q, want the day %q", tt.Texts(), feedDay)
	}
	press(t, tt, "Close")
	settle(tt)
	press(t, tt, "Update now Automan 2026.1107.2")
	ut.waitFor(t, "the restart", func() bool { return ut.quits > 0 })
	swaps := ut.in.swapped()
	if len(swaps) != 1 || swaps[0].Background || slices.Contains(swaps[0].Args, "--background") {
		t.Errorf("swaps %+v: Update now brings Automan back in front", swaps)
	}
	if len(ut.in.staged) != 1 || string(ut.in.staged[0]) != "the zip of Automan.app 2026.1107.2" {
		t.Errorf("staged %q", ut.in.staged)
	}
	settle(tt)
	if !tt.HasText("Restarting Automan") {
		t.Errorf("the card while restarting: %q", tt.Texts())
	}
}

// TestUpdateReleaseDay: the release notes give a release the day its
// version says, at midnight UTC as the changelog's days are, whatever the
// clock says of the feed's time; a version that says no day keeps the
// feed's time by the local clock.
func TestUpdateReleaseDay(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		at   time.Time
		want time.Time
	}{
		{time.Date(2026, 11, 6, 23, 30, 0, 0, time.UTC), day(2026, 11, 7)}, // 7:30 on 7 November in Shanghai
		{time.Date(2026, 11, 7, 15, 59, 0, 0, time.UTC), day(2026, 11, 7)},
		{time.Date(2026, 11, 7, 16, 0, 0, 0, time.UTC), day(2026, 11, 8)},
		{time.Date(2026, 12, 31, 20, 0, 0, 0, time.FixedZone("PST", -8*60*60)), day(2027, 1, 1)},
	} {
		if got := releaseDay(c.at); !got.Equal(c.want) || got.Location() != time.UTC {
			t.Errorf("releaseDay(%v) = %v, want %v", c.at, got, c.want)
		}
	}
	if got := releaseDay(time.Time{}); !got.IsZero() {
		t.Errorf("releaseDay without a time = %v, want none", got)
	}
}

// TestReleaseNotesInTheAppsLanguage: the update card's release notes are
// the feed's in the language the app shows.
func TestReleaseNotesInTheAppsLanguage(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.check(t)
	inLanguage(t, "zh-Hans")
	tt := newTester(t, ut.view, 1280, 820)
	inLanguage(t, "zh-Hans", tt)
	settle(tt)
	press(t, tt, locales.UpdateWhatsNewIn("2026.1107.2"))
	settle(tt)
	if !tt.HasText("镜像更快了") || tt.HasText("Faster mirroring") {
		t.Errorf("the release notes in Chinese: %q", tt.Texts())
	}
}

func TestUpdateNowAsksWhileAnAgentWorks(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.OnePhone)
	ut.waitFor(t, "the agent's task", func() bool { return ut.anyRunning() })
	ut.check(t)
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	press(t, tt, "Update now Automan 2026.1107.2")
	settle(tt)
	if !tt.HasText("Update Automan now?") || !tt.HasText("The agent task that runs now stops.") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	press(t, tt, "Cancel")
	settle(tt)
	if ut.upd.phase.Peek() != updIdle || ut.quits != 0 {
		t.Errorf("Cancel went on: phase %v, quits %d", ut.upd.phase.Peek(), ut.quits)
	}
}

func TestAutomaticUpdateWaitsUntilIdle(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.OnePhone)
	ut.waitFor(t, "the agent's task", func() bool { return ut.anyRunning() })
	ut.check(t)
	ut.updateTick(time.Now())
	if ut.upd.phase.Peek() != updIdle {
		t.Fatalf("installed while an agent works (phase %v)", ut.upd.phase.Peek())
	}

	ut2 := newUpdateTest(t, fakeapi.Companion)
	ut2.check(t)
	ut2.upd.lastInput = time.Now().Add(-time.Minute)
	ut2.updateTick(time.Now())
	if ut2.upd.phase.Peek() != updIdle {
		t.Fatal("installed a minute after the person used Automan")
	}
	ut2.settings.Update(func(st *Settings) { st.AutoUpdate = false })
	ut2.upd.lastInput = time.Time{}
	ut2.updateTick(time.Now())
	if ut2.upd.phase.Peek() != updIdle {
		t.Fatal("installed with automatic updates off")
	}
	ut2.settings.Update(func(st *Settings) { st.AutoUpdate = true })
	ut2.updateTick(time.Now())
	ut2.waitFor(t, "the automatic update", func() bool { return ut2.quits > 0 })
	swaps := ut2.in.swapped()
	// No window was open: the new version starts in the menu bar, in the
	// background.
	if len(swaps) != 1 || !swaps[0].Background || !slices.Contains(swaps[0].Args, "--background") {
		t.Errorf("swaps %+v", swaps)
	}
}

// TestAutomaticUpdateWaitsForUnlockWindow: a restart ends unlock without
// asking, which the person turned on for as long as they chose, so an
// automatic update waits while a phone has it on, and Update now asks
// first and says it stops. Once it ends, the update installs by itself
// (zero-agentic/automan#251).
func TestAutomaticUpdateWaitsForUnlockWindow(t *testing.T) {
	const phone, name = "pixel-9", "Pixel 9"
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.check(t)
	if err := ut.api.OpenUnlockWindow(phone, time.Hour); err != nil {
		t.Fatal(err)
	}
	ut.waitFor(t, "the open window", func() bool {
		d := ut.device(phone)
		return d != nil && d.UnlockUntil.After(time.Now())
	})
	ut.updateTick(time.Now())
	if ut.upd.phase.Peek() != updIdle || ut.quits != 0 {
		t.Fatalf("installed while unlock without asking was on (phase %v, quits %d)", ut.upd.phase.Peek(), ut.quits)
	}

	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	press(t, tt, "Update now Automan 2026.1107.2")
	settle(tt)
	want := locales.SentencePair(locales.UpdateConfirmMessage(), locales.UpdateConfirmBusy(locales.UpdateBusyUnlockWindow(name)))
	if !tt.HasText("Update Automan now?") || !tt.HasText(want) {
		t.Fatalf("no confirmation that says %q: %q", want, tt.Texts())
	}
	press(t, tt, "Cancel")
	settle(tt)
	if ut.upd.phase.Peek() != updIdle || ut.quits != 0 {
		t.Fatalf("Cancel went on: phase %v, quits %d", ut.upd.phase.Peek(), ut.quits)
	}

	if err := ut.api.EndUnlockWindow(phone); err != nil {
		t.Fatal(err)
	}
	ut.waitFor(t, "the ended window", func() bool {
		d := ut.device(phone)
		return d != nil && !d.UnlockUntil.After(time.Now())
	})
	ut.upd.lastInput = time.Time{} // the clicks above were the test's, not the person's
	ut.updateTick(time.Now())
	ut.waitFor(t, "the automatic update", func() bool { return ut.quits > 0 })
}

// TestUpdateOnWindows: an Automan that its installer installed on Windows
// updates itself with the release's installer, which runs quietly: the card
// offers Update now, and Automan installs it by itself while idle.
func TestUpdateOnWindows(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	setup := []byte("MZ the installer of Automan 2026.1107.2")
	h := sha256.Sum256(setup)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			fmt.Fprintf(w, `{"version": "2026.1107.2", "tag": "v2026.1107.2", "date": "2026-11-07T10:00:00Z", "notes": %q, "assets": {%q: {"url": %q, "sha256": %q, "size": %d}}}`,
				testNotes, update.Platform(), srv.URL+"/automan-setup-2026.1107.2-amd64.exe", hexenc.EncodeToString(h[:]), len(setup))
		case "/automan-setup-2026.1107.2-amd64.exe":
			w.Write(setup)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ut.u.Feed = srv.URL + "/latest.json"
	ut.u.Location = update.Location{Method: update.MethodSelf, Setup: true,
		App: `C:\Users\x\AppData\Local\Programs\Automan`, Exe: `C:\Users\x\AppData\Local\Programs\Automan\Automan.exe`}
	ut.check(t)
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if !tt.HasText("Update now") || tt.HasText("Download and install") {
		t.Errorf("the card: %q", tt.Texts())
	}
	ut.updateTick(time.Now())
	ut.waitFor(t, "the automatic update", func() bool { return ut.quits > 0 })
	if len(ut.in.staged) != 1 || string(ut.in.staged[0]) != string(setup) {
		t.Errorf("staged %q", ut.in.staged)
	}
	if swaps := ut.in.swapped(); len(swaps) != 1 || !slices.Contains(swaps[0].Args, "--background") {
		t.Errorf("swaps %+v", swaps)
	}
}

func TestAutomaticUpdateDoesNotRetryAFailure(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.check(t)
	ut.u.Failed("2026.1107.2", fmt.Errorf("the new version did not start"))
	ut.updateTick(time.Now())
	if ut.upd.phase.Peek() != updIdle {
		t.Fatal("tried a failed version again by itself")
	}
	ut.openSettings(secAdvanced)
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if !tt.HasText("The last try failed: the new version did not start") {
		t.Errorf("Settings does not say why: %q", tt.Texts())
	}
}

func TestUpdateLater(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.check(t)
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	press(t, tt, "Later")
	settle(tt)
	if tt.HasText("New version available") {
		t.Errorf("the card shows after Later: %q", tt.Texts())
	}
	if st := ut.u.State(); st.Later != "2026.1107.2" || !st.LaterUntil.After(time.Now().Add(23*time.Hour)) {
		t.Errorf("state %+v", st)
	}
}

func TestUpdateWhereItCannotReplaceItself(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.u.Location = update.Location{Method: update.MethodManager}
	ut.check(t)
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if !tt.HasText("Your package manager installed Automan; update it there.") {
		t.Errorf("a package: %q", tt.Texts())
	}
	if tt.HasText("Update now") {
		t.Error("a package's Automan offers to replace itself")
	}

	ut2 := newUpdateTest(t, fakeapi.Companion)
	ut2.u.Location = update.Location{Method: update.MethodDownload, Problem: "Automan runs from its disk image. Drag it to Applications and open it from there to get updates automatically."}
	var revealed string
	ut2.reveal = func(p string) { revealed = p }
	ut2.check(t)
	ut2.updateTick(time.Now())
	if ut2.upd.phase.Peek() != updIdle {
		t.Fatal("an automatic update where Automan cannot replace itself")
	}
	tt = newTester(t, ut2.view, 1280, 820)
	settle(tt)
	if !tt.HasText("Automan runs from its disk image") {
		t.Errorf("the problem: %q", tt.Texts())
	}
	press(t, tt, "Download Automan 2026.1107.2")
	ut2.waitFor(t, "the download", func() bool { return revealed != "" })
	if filepath.Dir(revealed) != ut2.u.Downloads || filepath.Base(revealed) != "Automan.zip" {
		t.Errorf("revealed %s", revealed)
	}
	if ut2.quits != 0 {
		t.Error("quit after a download for the person")
	}

	// Windows with a release whose asset is a zip, not an installer:
	// download it rather than run it.
	ut3 := newUpdateTest(t, fakeapi.Companion)
	ut3.u.Location = update.Location{Method: update.MethodInstaller, App: `C:\Users\x\AppData\Local\Programs\Automan\Automan.exe`}
	ut3.check(t)
	tt = newTester(t, ut3.view, 1280, 820)
	settle(tt)
	if tt.HasText("Download and install") || !tt.HasText("Download") {
		t.Errorf("a zip on Windows: %q", tt.Texts())
	}
	if m := ut3.u.MethodFor(*ut3.upd.rel.Peek()); m != update.MethodDownload {
		t.Errorf("MethodFor = %v", m)
	}
}

const testChangelog = `# Changelog

## 2026.1107.2 (2026-11-07)

- Faster mirroring
- Automan updates itself

## 2026.1107.1 (2026-11-06)

- First release
`

func TestWhatsNewAfterAnUpdate(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.u.Version, ut.opt.Version, ut.opt.Changelog = "2026.1107.2", "2026.1107.2", testChangelog
	ut.changeUpdate(func(s *update.State) { s.Launched("2026.1107.1") })
	ut.changeUpdate(func(s *update.State) { s.Launched("2026.1107.2") }) // the update ran
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	if !tt.HasText("Automan was updated") || !tt.HasText("Now 2026.1107.2") {
		t.Fatalf("no What's new card: %q", tt.Texts())
	}
	press(t, tt, "See what's new")
	settle(tt)
	if !tt.HasText("What's new in Automan 2026.1107.2") || !tt.HasText("Automan updates itself") {
		t.Errorf("the dialog: %q", tt.Texts())
	}
	if tt.HasText("First release") {
		t.Errorf("the dialog shows the version that ran before: %q", tt.Texts())
	}
	press(t, tt, "Close")
	settle(tt)
	if tt.HasText("Automan was updated") {
		t.Errorf("the card stays after Close: %q", tt.Texts())
	}
	if st := ut.u.State(); st.NotesFrom != "" {
		t.Errorf("state %+v", st)
	}
	// Settings › Advanced shows this version's notes again, in Updates at
	// the foot of the page.
	ut.openSettings(secAdvanced)
	settle(tt)
	r, ok := tt.Find("Show what's new")
	if !ok {
		t.Fatalf("no Show what's new: %q", tt.Texts())
	}
	tt.Scroll(mg.Point{X: r.X, Y: 400}, 0, 1e5)
	settle(tt)
	press(t, tt, "Show what's new")
	settle(tt)
	if !tt.HasText("Automan updates itself") {
		t.Errorf("Settings' What's new: %q", tt.Texts())
	}
}

// TestWhatsNewInTheAppsLanguage: What's new shows the changelog's
// translation into the app's language, with the dates in it, and the
// English notes of a version the translation lacks.
func TestWhatsNewInTheAppsLanguage(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.u.Version, ut.opt.Version = "2026.1107.3", "2026.1107.3"
	ut.opt.Changelog = strings.Replace(testChangelog, "## 2026.1107.2", "## 2026.1107.3 (2026-11-07)\n\n- Typing works\n\n## 2026.1107.2", 1)
	ut.opt.ChangelogTranslations = map[string]string{"zh-Hans": "# 更新日志\n\n## 2026.1107.3 (2026-11-07)\n\n- 打字正常了\n\n## 2026.1107.1 (2026-11-06)\n\n- 第一个版本\n"}
	ut.changeUpdate(func(s *update.State) { s.Launched("2026.1107.1") })
	ut.changeUpdate(func(s *update.State) { s.Launched("2026.1107.3") })
	inLanguage(t, "zh-Hans")
	tt := newTester(t, ut.view, 1280, 820)
	inLanguage(t, "zh-Hans", tt)
	settle(tt)
	press(t, tt, locales.UpdateNewsSee())
	settle(tt)
	day := locales.DayOtherYear(time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC))
	if !tt.HasText("打字正常了") || !tt.HasText("2026.1107.3 · "+day) || tt.HasText("Typing works") {
		t.Errorf("What's new in Chinese: %q", tt.Texts())
	}
	if !tt.HasText("Automan updates itself") {
		t.Errorf("What's new leaves out the version without Chinese notes: %q", tt.Texts())
	}
	if tt.HasText("第一个版本") {
		t.Errorf("What's new shows the version that ran before: %q", tt.Texts())
	}
	// In English, the English notes.
	inLanguage(t, "en", tt)
	ut.upd.newsOpen.Set(false)
	settle(tt)
	ut.changeUpdate(func(s *update.State) { s.Launched("2026.1107.1"); s.Launched("2026.1107.3") })
	ut.upd.newsOpen.Set(true)
	settle(tt)
	if !tt.HasText("Typing works") || !tt.HasText("2026.1107.3 · November 7, 2026") || tt.HasText("打字正常了") {
		t.Errorf("What's new in English: %q", tt.Texts())
	}
	// In Japanese, which the changelog has no translation into, the
	// English notes with Japanese dates, not the Chinese notes.
	inLanguage(t, "ja", tt)
	ut.upd.newsOpen.Set(false)
	settle(tt)
	ut.changeUpdate(func(s *update.State) { s.Launched("2026.1107.1"); s.Launched("2026.1107.3") })
	ut.upd.newsOpen.Set(true)
	settle(tt)
	day = locales.DayOtherYear(time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC))
	if !tt.HasText("Typing works") || !tt.HasText("2026.1107.3 · "+day) || tt.HasText("打字正常了") {
		t.Errorf("What's new in Japanese: %q", tt.Texts())
	}
}

func TestSettingsCheckNow(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	var saved []Settings
	ut.opt.OnSettings = func(_, s Settings) { saved = append(saved, s) }
	ut.openSettings(secAdvanced)
	tt := newTester(t, ut.view, 1280, 1200)
	settle(tt)
	if !tt.HasText("Update automatically") || !tt.HasText("Automan 2026.1107.1") {
		t.Fatalf("Settings › Advanced: %q", tt.Texts())
	}
	press(t, tt, "Check now")
	ut.waitFor(t, "the check", func() bool { return !ut.upd.checking.Peek() })
	settle(tt)
	if !tt.HasText("Automan 2026.1107.2 is available.") {
		t.Errorf("after Check now: %q", tt.Texts())
	}
	press(t, tt, "Update automatically")
	if len(saved) != 1 || saved[0].AutoUpdate {
		t.Errorf("turning automatic updates off saved %+v", saved)
	}

	// The same version: up to date, said once.
	ut.u.Version = "2026.1107.2"
	ut.upd.rel.Set(nil)
	ut.checkUpdate(true)
	ut.waitFor(t, "the check", func() bool { return !ut.upd.checking.Peek() })
	settle(tt)
	if !tt.HasText("Automan is up to date") || !tt.HasText("Up to date. Checked just now.") {
		t.Errorf("up to date: %q", tt.Texts())
	}
	// A development build.
	ut.u.Version, ut.opt.Version = update.DevVersion, update.DevVersion
	ut.upd.state.Set(ut.upd.state.Peek() + 1)
	settle(tt)
	if !tt.HasText("Development builds don't update themselves.") {
		t.Errorf("a development build: %q", tt.Texts())
	}
}

func TestRelaunchArgs(t *testing.T) {
	for _, c := range []struct {
		in   []string
		bg   bool
		want []string
	}{
		{nil, false, nil},
		{nil, true, []string{"--background"}},
		{[]string{"app", "--background", "--fake"}, false, []string{"--fake"}},
		{[]string{"--theme", "dark", "-background=true"}, true, []string{"--theme", "dark", "--background"}},
	} {
		if got := relaunchArgs(c.in, c.bg); !slices.Equal(got, c.want) {
			t.Errorf("relaunchArgs(%q, %v) = %q, want %q", c.in, c.bg, got, c.want)
		}
	}
	env := relaunchEnv([]string{"HOME=/Users/x", "AUTOMAN_HOME=/tmp/h", "AUTOMAN_UPDATE_FEED=http://127.0.0.1:1/latest.json", "MYGO_AUTOMATION=/tmp/s", "PATH=/bin"})
	if !slices.Equal(env, []string{"AUTOMAN_HOME=/tmp/h", "AUTOMAN_UPDATE_FEED=http://127.0.0.1:1/latest.json", "MYGO_AUTOMATION=/tmp/s"}) {
		t.Errorf("relaunchEnv = %q", env)
	}
}

// TestUpdateScreenshots renders the update card, its notes and What's new
// in light and dark into $AUTOMAN_SCREENSHOTS, for the notes.
func TestUpdateScreenshots(t *testing.T) {
	write := shotWriter(t)
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.check(t)
	shot := func(name string, dark bool) {
		t.Helper()
		tt := newTester(t, ut.view, 1280, 820)
		tt.SetScale(2)
		tt.SetDark(dark)
		settle(tt)
		if dark {
			name += "-dark"
		}
		write(tt, name+".png")
	}
	for _, dark := range []bool{false, true} {
		shot("update-card", dark)
		ut.upd.notesOpen.Set(true)
		shot("update-notes", dark)
		ut.upd.notesOpen.Set(false)
	}
	ut.upd.phase.Set(updDownloading)
	ut.upd.prog.Set(updProgress{18 << 20, 41 << 20})
	shot("update-downloading", false)
	ut.upd.phase.Set(updIdle)
	ut.upd.rel.Set(nil)
	ut.u.Version, ut.opt.Version, ut.opt.Changelog = "2026.1107.2", "2026.1107.2", testChangelog
	ut.changeUpdate(func(s *update.State) { s.Launched("2026.1107.1"); s.Launched("2026.1107.2") })
	ut.changeUpdate(func(s *update.State) {
		s.Changes = []update.Change{{Kind: "companion", Device: "Pixel 9", From: "0.1.0 (75)", To: "0.1.0 (130)", At: time.Now()}}
	})
	for _, dark := range []bool{false, true} {
		shot("whats-new-card", dark)
		ut.upd.newsOpen.Set(true)
		shot("whats-new", dark)
		ut.upd.newsOpen.Set(false)
	}
}

func TestAutomaticUpdateBacksOffAfterAFailure(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.check(t)
	rel := *ut.upd.rel.Peek()
	good := rel.Asset
	rel.Asset.SHA256 = hexenc.EncodeToString(make([]byte, 32)) // the download will not match
	ut.upd.rel.Set(&rel)
	now := time.Now()
	ut.updateTick(now)
	ut.waitFor(t, "the failed download", func() bool { return ut.upd.phase.Peek() == updIdle && ut.upd.failures == 1 })
	if ut.quits != 0 || ut.u.State().Failed != "" {
		t.Fatalf("a damaged download: quits %d, state %+v", ut.quits, ut.u.State())
	}
	if d := ut.upd.retryAt.Sub(now); d < 59*time.Minute || d > 61*time.Minute {
		t.Errorf("retry in %v, want an hour", d)
	}
	ut.updateTick(now.Add(30 * time.Minute))
	if ut.upd.phase.Peek() != updIdle {
		t.Fatal("tried again before the hour")
	}
	rel.Asset = good
	ut.upd.rel.Set(&rel)
	ut.updateTick(now.Add(61 * time.Minute))
	ut.waitFor(t, "the second try", func() bool { return ut.quits > 0 })
	if ut.upd.failures != 0 {
		t.Errorf("failures %d after a good install", ut.upd.failures)
	}
}

// Windows can word its errors in the computer's language, so an update error
// cut short for the card ends on a character.
func TestAnUpdateErrorKeepsWholeCharacters(t *testing.T) {
	for _, pad := range []string{"", "a", "ab"} {
		if s := updateError(errors.New(pad + strings.Repeat("中", 100))); !utf8.ValidString(s) {
			t.Errorf("the error ends in half a character: %q", s)
		}
	}
}

const testChangelogFeed = `{"entries": [
	{"version": "0.1.3", "date": "2026-11-07", "notes": "- Third release", "localized_notes": {"zh-Hans": "- 第三版"}},
	{"version": "0.1.2", "date": "2026-11-06", "notes": "- Second release"},
	{"version": "0.1.1", "date": "2026-11-05", "notes": "- First release"},
	{"version": "0.1.0", "date": "2026-11-04", "notes": "- Older release"}]}`

// latestWith is latest.json offering version with notes and, with path,
// its changelog.json there holding cl.
func latestWith(srv, version, notes, path, cl string) string {
	asset := sha256.Sum256([]byte("the zip of Automan.app"))
	changelog := ""
	if path != "" {
		h := sha256.Sum256([]byte(cl))
		changelog = fmt.Sprintf(`"changelog": {"url": %q, "sha256": %q, "size": %d}, `, srv+path, hexenc.EncodeToString(h[:]), len(cl))
	}
	return fmt.Sprintf(`{"version": %q, "tag": "v%s", "date": %q, "notes": %q, %s"assets": {%q: {"url": %q, "sha256": %q, "size": 22}}}`,
		version, version, feedDate, notes, changelog, update.Platform(), srv+"/Automan.zip", hexenc.EncodeToString(asset[:]))
}

// notesTest is a client of version running with a feed serve answers.
func notesTest(t *testing.T, running string, serve func(w http.ResponseWriter, r *http.Request, srv string)) *updateTest {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serve(w, r, srv.URL) }))
	t.Cleanup(srv.Close)
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.u.Feed = srv.URL + "/latest.json"
	ut.u.Version, ut.opt.Version = running, running
	return ut
}

func notesLoaded(ut *updateTest, version string) func() bool {
	return func() bool { n := ut.upd.notes.Peek(); return !n.loading && n.ver == version }
}

// TestUpdateNotesSinceTheRunningVersion: the update card's release notes
// show every release since the running version from changelog.json, fetched
// once, in the app's language; with one release ahead, its own notes.
func TestUpdateNotesSinceTheRunningVersion(t *testing.T) {
	var hits atomic.Int32
	serve := func(w http.ResponseWriter, r *http.Request, srv string) {
		switch r.URL.Path {
		case "/latest.json":
			io.WriteString(w, latestWith(srv, "0.1.3", "- Third release", "/changelog.json", testChangelogFeed))
		case "/changelog.json":
			hits.Add(1)
			io.WriteString(w, testChangelogFeed)
		default:
			http.NotFound(w, r)
		}
	}
	ut := notesTest(t, "0.1.1", serve)
	ut.check(t)
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	press(t, tt, "What's new in Automan 0.1.3")
	ut.waitFor(t, "the changelog", notesLoaded(ut, "0.1.3"))
	settle(tt)
	if !tt.HasText("What's new in Automan 0.1.3") || !tt.HasText("Third release") || !tt.HasText("Second release") || !tt.HasText("Update now") {
		t.Errorf("the release notes since 0.1.1: %q", tt.Texts())
	}
	if tt.HasText("First release") || tt.HasText("Older release") {
		t.Errorf("the release notes show the running version or older: %q", tt.Texts())
	}
	inLanguage(t, "zh-Hans", tt)
	settle(tt)
	if !tt.HasText("第三版") || !tt.HasText("Second release") || tt.HasText("Third release") {
		t.Errorf("the release notes in Chinese: %q", tt.Texts())
	}
	inLanguage(t, "en", tt)
	settle(tt)
	if n := hits.Load(); n != 1 {
		t.Errorf("changelog.json fetched %d times, want 1", n)
	}

	ut = notesTest(t, "0.1.2", serve)
	ut.check(t)
	tt = newTester(t, ut.view, 1280, 820)
	settle(tt)
	press(t, tt, "What's new in Automan 0.1.3")
	ut.waitFor(t, "the changelog", notesLoaded(ut, "0.1.3"))
	settle(tt)
	if !tt.HasText("Automan 0.1.3") || !tt.HasText(feedDay) || !tt.HasText("Third release") || tt.HasText("Second release") {
		t.Errorf("the release notes of one release ahead: %q", tt.Texts())
	}
}

// TestUpdateNotesFallBackToTheFeed: without changelog.json the release
// notes are the feed's, and open again they try it anew.
func TestUpdateNotesFallBackToTheFeed(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	ut := notesTest(t, "0.1.1", func(w http.ResponseWriter, r *http.Request, srv string) {
		switch {
		case r.URL.Path == "/latest.json":
			io.WriteString(w, latestWith(srv, "0.1.3", "- Third release", "/changelog.json", testChangelogFeed))
		case r.URL.Path == "/changelog.json" && !fail.Load():
			io.WriteString(w, testChangelogFeed)
		case r.URL.Path == "/changelog.json":
			http.Error(w, "unavailable", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	})
	ut.check(t)
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)
	press(t, tt, "What's new in Automan 0.1.3")
	ut.waitFor(t, "the failed changelog", func() bool { n := ut.upd.notes.Peek(); return !n.loading && n.failed == "0.1.3" })
	settle(tt)
	if !tt.HasText("Third release") || tt.HasText("Second release") {
		t.Errorf("the feed's notes: %q", tt.Texts())
	}
	press(t, tt, "Close")
	settle(tt)
	fail.Store(false)
	press(t, tt, "What's new in Automan 0.1.3")
	ut.waitFor(t, "the changelog", notesLoaded(ut, "0.1.3"))
	settle(tt)
	if !tt.HasText("Third release") || !tt.HasText("Second release") {
		t.Errorf("the release notes tried again: %q", tt.Texts())
	}
}

// TestUpdateNotesCloseWhileLoadingAndStaleRefresh: a fetch that fails after
// the notes closed and opened again fetches anew, and a fetch outlived by
// a new check does not replace the newer release's notes.
func TestUpdateNotesCloseWhileLoadingAndStaleRefresh(t *testing.T) {
	clOld := strings.NewReplacer("Third", "Old third", "Second", "Old second").Replace(testChangelogFeed)
	clNew := strings.NewReplacer("Third", "Fresh third", "Second", "Fresh second").Replace(testChangelogFeed)
	var mode atomic.Value // "old", "none", "new"
	mode.Store("old")
	var hits atomic.Int32
	var served atomic.Bool
	holdFirst, holdSecond := make(chan struct{}), make(chan struct{})
	started := make(chan struct{}, 2)
	var ut *updateTest
	ut = notesTest(t, "0.1.1", func(w http.ResponseWriter, r *http.Request, srv string) {
		switch r.URL.Path {
		case "/latest.json":
			switch mode.Load() {
			case "none":
				io.WriteString(w, latestWith(srv, "0.1.1", "- Current", "", ""))
			case "new":
				io.WriteString(w, latestWith(srv, "0.1.3", "- Fresh third release", "/changelog-new.json", clNew))
			default:
				io.WriteString(w, latestWith(srv, "0.1.3", "- Old third release", "/changelog-old.json", clOld))
			}
		case "/changelog-old.json":
			n := hits.Add(1)
			started <- struct{}{}
			if n == 1 {
				ut.async.held(func() { <-holdFirst })
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			ut.async.held(func() { <-holdSecond })
			served.Store(true)
			io.WriteString(w, clOld)
		case "/changelog-new.json":
			io.WriteString(w, clNew)
		default:
			http.NotFound(w, r)
		}
	})
	var once1, once2 sync.Once
	release1 := func() { once1.Do(func() { close(holdFirst) }) }
	release2 := func() { once2.Do(func() { close(holdSecond) }) }
	t.Cleanup(func() { release1(); release2() })
	ut.check(t)
	tt := newTester(t, ut.view, 1280, 820)
	settle(tt)

	press(t, tt, "What's new in Automan 0.1.3")
	<-started
	settle(tt)
	press(t, tt, "Close")
	settle(tt)
	press(t, tt, "What's new in Automan 0.1.3")
	settle(tt)
	release1()
	ut.waitFor(t, "the second fetch", func() bool { return hits.Load() == 2 })
	<-started
	settle(tt)
	press(t, tt, "Close")
	settle(tt)
	mode.Store("none")
	ut.check(t)
	mode.Store("new")
	ut.check(t)
	release2()
	ut.waitFor(t, "the stale fetch", served.Load)
	ut.sync()

	settle(tt)
	press(t, tt, "What's new in Automan 0.1.3")
	ut.waitFor(t, "the fresh changelog", notesLoaded(ut, "0.1.3"))
	settle(tt)
	if !tt.HasText("Fresh third release") || !tt.HasText("Fresh second release") || tt.HasText("Old third release") || tt.HasText("Old second release") {
		t.Errorf("the release notes after a new check: %q", tt.Texts())
	}
}

// Dummy reference to keep mg used when screenshot helper is skipped.
var _ *mg.Tester
