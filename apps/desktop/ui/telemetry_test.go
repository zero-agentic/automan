package ui

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/telemetry"
)

// reports is a telemetry backend that keeps what it is sent.
type reports struct {
	mu      sync.Mutex
	usage   []telemetry.Usage
	crashes []telemetry.CrashReport
}

func (r *reports) Usage(_ context.Context, u telemetry.Usage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.usage = append(r.usage, u)
	return nil
}

func (r *reports) Crash(_ context.Context, c telemetry.CrashReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.crashes = append(r.crashes, c)
	return nil
}

type telApp struct {
	*testApp
	tel     *telemetry.Client
	dir     string
	mu      sync.Mutex
	changes []Settings
}

// newTelApp is the client on the fake with a telemetry client that sends
// to b (nil: a build with nowhere to send).
func newTelApp(t *testing.T, b telemetry.Backend) *telApp {
	t.Helper()
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv(telemetry.EndpointEnv, "")
	dir := t.TempDir()
	cr := telemetry.CaptureCrashes(telemetry.CrashOptions{Dir: dir, Process: "app"})
	t.Cleanup(cr.Stop)
	opt := telemetry.Options{Dir: dir, Version: "1.2.3", Backend: b, Crashes: cr, Usage: true}
	if b == nil {
		opt.Version = telemetry.DevVersion
	}
	tel := telemetry.Open(opt)
	ta := &telApp{testApp: newTestApp(t, fakeapi.OnePhone), tel: tel, dir: dir}
	ta.app.opt.Telemetry = tel
	ta.app.settings.Update(func(st *Settings) { st.UsageStats = true })
	ta.app.opt.OnSettings = func(_, s Settings) {
		ta.mu.Lock()
		ta.changes = append(ta.changes, s)
		ta.mu.Unlock()
	}
	ta.sync()
	return ta
}

func (ta *telApp) lastChange() (Settings, bool) {
	ta.mu.Lock()
	defer ta.mu.Unlock()
	if len(ta.changes) == 0 {
		return Settings{}, false
	}
	return ta.changes[len(ta.changes)-1], true
}

// eventually syncs until cond holds.
func (ta *telApp) eventually(t *testing.T, tt *mg.Tester, what string, cond func() bool) {
	t.Helper()
	for range 250 {
		ta.sync()
		if tt != nil {
			tt.Frame()
		}
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestNoNoteAboutUsageStatistics(t *testing.T) {
	ta := newTelApp(t, &reports{})
	tt := newTester(t, ta.view, 1280, 820)
	if tt.HasText("usage statistics") || !ta.settings.Peek().UsageStats || !ta.tel.Usage() || !DefaultSettings().UsageStats {
		t.Fatalf("a note, or statistics off by default: %q", tt.Texts())
	}
}

func TestPrivacySettings(t *testing.T) {
	ta := newTelApp(t, &reports{})
	ta.tel.Count("runs.started")
	ta.openSettings(secPrivacy)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	for _, want := range []string{"Share anonymous usage statistics and crash reports", "What's shared", "Send feedback…"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, "Show what's shared")
	settle(tt)
	for _, want := range []string{"What Automan shares", `"install_id"`, `"runs.started": 1`, "never include what is on your phones' screens"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	press(t, tt, "Close")
	settle(tt)
	if tt.HasText("What Automan shares") {
		t.Fatal("the dialog stayed open")
	}

	press(t, tt, "Share anonymous usage statistics and crash reports")
	ta.eventually(t, tt, "usage statistics off", func() bool { return !ta.tel.Usage() })
	if s, _ := ta.lastChange(); s.UsageStats {
		t.Fatal("the switch did not save")
	}
	if n := len(ta.tel.Report().Counts); n != 0 {
		t.Fatalf("counts kept after turning off: %v", ta.tel.Report().Counts)
	}

	t.Setenv("DO_NOT_TRACK", "1")
	tt2 := newTester(t, ta.view, 1280, 820)
	settle(tt2)
	if !tt2.HasText("Off: DO_NOT_TRACK is set on this computer.") {
		t.Fatalf("DO_NOT_TRACK not shown: %q", tt2.Texts())
	}
}

// openedIssue returns the query of the GitHub issue the view opened.
func openedIssue(t *testing.T, tt *mg.Tester) url.Values {
	t.Helper()
	opened := tt.OpenedURLs()
	if len(opened) != 1 {
		t.Fatalf("opened %q", opened)
	}
	u, err := url.Parse(opened[0])
	if err != nil || u.Host != "github.com" || u.Path != "/"+telemetry.IssueRepo+"/issues/new" {
		t.Fatalf("opened %q", opened[0])
	}
	return u.Query()
}

func TestFeedbackOpensAGitHubIssue(t *testing.T) {
	ta := newTelApp(t, &reports{})
	ta.openSettings(secAdvanced)
	tt := newTester(t, ta.view, 1280, 820)
	settle(tt)
	press(t, tt, "Send feedback…")
	ta.eventually(t, tt, "the diagnostics", func() bool { return !ta.fb.reading.Peek() })
	settle(tt)
	for _, want := range []string{"What happened, or what would make Automan better?", "Issues are public."} {
		if !tt.HasText(want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	tt.Type("The mirror froze after I unlocked the phone.")
	press(t, tt, "Review diagnostics")
	settle(tt)
	if !tt.HasText("Phones (1):") || !tt.HasText("Automan 1.2.3") {
		t.Fatalf("diagnostics: %q", tt.Texts())
	}
	press(t, tt, "Open on GitHub")
	settle(tt)
	q := openedIssue(t, tt)
	if q.Get("template") != telemetry.IssueTemplate || q.Get("title") != "The mirror froze after I unlocked the phone." ||
		q.Get("message") != "The mirror froze after I unlocked the phone." || !strings.HasPrefix(q.Get("version"), "Automan 1.2.3 · ") ||
		!strings.Contains(q.Get("diagnostics"), "Phones (1):") {
		t.Fatalf("issue %v", q)
	}
	for _, d := range ta.devices.Peek() {
		if strings.Contains(q.Get("diagnostics"), d.Info.ID) {
			t.Fatalf("the diagnostics name the phone %q", d.Info.ID)
		}
	}
	if ta.fb.open.Peek() || ta.fb.message.Peek() != "" {
		t.Fatalf("the dialog stayed open with its draft: open=%v message=%q", ta.fb.open.Peek(), ta.fb.message.Peek())
	}
}

func TestFeedbackWithoutDiagnostics(t *testing.T) {
	ta := newTelApp(t, nil) // a development build: feedback needs no backend
	tt := newTester(t, ta.view, 1280, 820)
	ta.openFeedback()
	ta.eventually(t, tt, "the diagnostics", func() bool { return !ta.fb.reading.Peek() })
	settle(tt)
	typeIn(t, tt, "Title", "Dark icon")
	typeIn(t, tt, "Message", "Please add one.")
	press(t, tt, "Attach diagnostics: versions, settings, phone models and Automan's recent logs")
	press(t, tt, "Copy feedback")
	if got := tt.Clipboard(); !strings.HasPrefix(got, "Dark icon\n\nPlease add one.") || strings.Contains(got, "Phones (") {
		t.Fatalf("clipboard %q", got)
	}
	press(t, tt, "Open on GitHub")
	settle(tt)
	q := openedIssue(t, tt)
	if q.Get("title") != "Dark icon" || q.Get("message") != "Please add one." || q.Has("diagnostics") || q.Get("version") == "" {
		t.Fatalf("issue %v", q)
	}
}

func TestFeedbackWhenTheBrowserFails(t *testing.T) {
	ta := newTelApp(t, &reports{})
	tt := newTester(t, ta.view, 1280, 820)
	tt.FailOpenURL(errors.New("no browser"))
	ta.openFeedback()
	ta.eventually(t, tt, "the diagnostics", func() bool { return !ta.fb.reading.Peek() })
	settle(tt)
	tt.Type("Hi")
	press(t, tt, "Open on GitHub")
	settle(tt)
	if !tt.HasText("Couldn't open the browser") || !ta.fb.open.Peek() || ta.fb.message.Peek() != "Hi" {
		t.Fatalf("after a failed open: %q, open=%v message=%q", tt.Texts(), ta.fb.open.Peek(), ta.fb.message.Peek())
	}
}

func TestMenusOfferFeedback(t *testing.T) {
	ta := newTelApp(t, &reports{})
	help := ta.helpMenu()
	if help == nil || len(help.Submenu) != 1 || help.Submenu[0].Label != "Send Feedback…" {
		t.Fatalf("help menu %+v", help)
	}
	help.Submenu[0].Click(help.Submenu[0], (*mygo.Window)(nil))
	if !ta.fb.open.Peek() {
		t.Fatal("Send Feedback… did not open the dialog")
	}
	plain := newTestApp(t, fakeapi.OnePhone)
	if plain.helpMenu() != nil {
		t.Fatal("a Help menu without telemetry")
	}
	tt := newTester(t, plain.view, 1280, 820)
	plain.page.Set(pageSettings)
	settle(tt)
	if tt.HasText("Send feedback…") {
		t.Fatal("Send feedback without telemetry")
	}
}

// TestTelemetryScreenshots renders Send Feedback, What Automan shares and
// Settings › Privacy in light and dark into $AUTOMAN_SCREENSHOTS.
func TestTelemetryScreenshots(t *testing.T) {
	write := shotWriter(t)
	shoot := func(ta *telApp, name string, setup func(*mg.Tester)) {
		t.Helper()
		for _, dark := range []bool{false, true} {
			tt := newTester(t, ta.view, 1280, 820)
			tt.SetScale(2)
			tt.SetDark(dark)
			if setup != nil {
				setup(tt)
			}
			ta.eventually(t, tt, "posted work", func() bool { return !ta.fb.reading.Peek() })
			settle(tt)
			suffix := "-light.png"
			if dark {
				suffix = "-dark.png"
			}
			write(tt, name+suffix)
		}
	}
	ta := newTelApp(t, &reports{})
	ta.tel.Count("runs.started")
	ta.tel.Count("tools.phone_tap")
	shoot(ta, "feedback", func(*mg.Tester) {
		if !ta.fb.open.Peek() {
			ta.openFeedback()
			ta.fb.title.Set("Mirror froze")
			ta.fb.message.Set("The mirror froze after I unlocked the phone from the computer.")
			ta.fb.review.Set(true)
		}
	})
	ta.fb.open.Set(false)
	ta.openSettings(secPrivacy)
	shoot(ta, "settings-privacy", nil)
	shoot(ta, "whats-shared", func(tt *mg.Tester) {
		settle(tt)
		press(t, tt, "Show what's shared")
	})
}

// TestFeedbackDiagnosticsStayEnglish: the diagnostics in a feedback issue
// are for whoever reads the issue, in English, whatever language the app
// shows.
func TestFeedbackDiagnosticsStayEnglish(t *testing.T) {
	inLanguage(t, "zh-Hans")
	ta := newTestApp(t, fakeapi.OnePhone)
	lines := strings.Join(ta.diagnosticLines(), "\n")
	if !strings.Contains(lines, "keep 30 days") {
		t.Errorf("the diagnostics do not say the retention in English: %q", lines)
	}
	for _, r := range lines {
		if unicode.Is(unicode.Han, r) {
			t.Errorf("Chinese in the diagnostics: %q", lines)
			break
		}
	}
}
