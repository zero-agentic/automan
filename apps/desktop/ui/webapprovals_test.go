package ui

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/webapproval"
	"github.com/zero-agentic/automan/internal/webmirror"
)

// fakeMirror is a web mirror that Tailscale serves.
type fakeMirror struct{}

func (fakeMirror) Token() string                 { return "VIEWTOKEN" }
func (fakeMirror) ControlToken() string          { return "" }
func (fakeMirror) NewToken()                     {}
func (fakeMirror) Watchers() []webmirror.Watcher { return nil }
func (fakeMirror) Err() error                    { return nil }
func (fakeMirror) Tailnet(context.Context) RemoteTailnet {
	return RemoteTailnet{Name: "macbook.tail1234.ts.net", URL: "https://macbook.tail1234.ts.net:8443/"}
}

// fakeApprovals is the approvals page as Settings sees it: a phone's
// request comes once a link is made.
type fakeApprovals struct {
	mu      sync.Mutex
	links   int
	reqs    []webapproval.Request
	phones  []webapproval.Phone
	allowed []string
	devices []string
	denied  []string
}

func (f *fakeApprovals) NewLink() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.links++
	return "PAIRTOKEN"
}

func (f *fakeApprovals) Requests() []webapproval.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]webapproval.Request(nil), f.reqs...)
}

func (f *fakeApprovals) Allow(id, device string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allowed = append(f.allowed, id)
	f.devices = append(f.devices, device)
	for i, r := range f.reqs {
		if r.ID == id {
			f.phones = append(f.phones, webapproval.Phone{ID: r.ID, Login: r.Login, Browser: r.Browser, Device: device, Added: time.Now()})
			f.reqs = append(f.reqs[:i], f.reqs[i+1:]...)
			return nil
		}
	}
	return webapproval.ErrGone
}

func (f *fakeApprovals) Deny(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.denied = append(f.denied, id)
}

func (f *fakeApprovals) Phones() []webapproval.Phone {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]webapproval.Phone(nil), f.phones...)
}

func (f *fakeApprovals) Remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.phones = nil
}

func (f *fakeApprovals) request() { f.requestFrom("iPhone · Safari") }

func (f *fakeApprovals) requestFrom(browser string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, webapproval.Request{ID: "req1", Login: "alex@example.com", Browser: browser, Code: "482913", Created: time.Now()})
}

func webApprovalsApp(t *testing.T, on bool) (*testApp, *fakeApprovals, *mg.Tester) {
	t.Helper()
	ta := newTestApp(t, fakeapi.OnePhone)
	fa := &fakeApprovals{}
	ta.opt.WebMirror = fakeMirror{}
	ta.opt.WebApprovals = fa
	ta.settings.Update(func(s *Settings) { s.WebMirror, s.WebApprovals = true, on })
	ta.sync()
	ta.openSettings(secPhones)
	tt := newTester(t, ta.view, 1280, 2600)
	return ta, fa, tt
}

// Settings adds a phone only on the person's Allow, after showing the
// code the phone shows; the link's token goes only to the clipboard.
func TestWebApprovalsSettings(t *testing.T) {
	ta, fa, tt := webApprovalsApp(t, false)
	ta.waitFor(t, "the switch", func() bool { tt.Frame(); return tt.HasText("Answer approvals in the browser") })
	if tt.HasText("Make a link") {
		t.Fatal("Add a phone shows while the switch is off")
	}
	press(t, tt, "Answer approvals in the browser")
	ta.waitFor(t, "Add a phone", func() bool { tt.Advance(tailnetEveryRemote); return tt.HasText("Make a link") })
	press(t, tt, "Make a link")
	settle(tt)
	if !tt.HasText("Link for your phone") {
		t.Fatalf("no link: %q", tt.Texts())
	}
	if tt.HasText("PAIRTOKEN") {
		t.Fatal("the link's token is on screen")
	}
	press(t, tt, "Copy the link for your phone")
	if got := tt.Clipboard(); got != "https://macbook.tail1234.ts.net:8443/approvals#pair=PAIRTOKEN" {
		t.Fatalf("copied %q", got)
	}

	fa.request()
	ta.waitFor(t, "the request", func() bool { tt.Advance(webApprovalsEvery); return tt.HasText("A browser asks to answer approvals") })
	if !tt.HasText("iPhone · Safari · alex@example.com. Allow it only if your phone shows this code:") || !tt.HasText("482 913") ||
		tt.HasText("Link for your phone") {
		t.Fatalf("request: %q", tt.Texts())
	}
	// No Allow until the person says which phone the browser is on.
	if slices.Contains(tt.Texts(), "Allow") || !tt.HasText("Which phone is this browser on?") {
		t.Fatalf("Allow before the phone is chosen: %q", tt.Texts())
	}
	press(t, tt, "Choose…")
	press(t, tt, "Pixel 9")
	settle(tt)
	if !slices.Contains(tt.Texts(), "Allow") {
		t.Fatalf("no Allow once the phone is chosen: %q", tt.Texts())
	}
	if len(fa.allowed) != 0 {
		t.Fatal("allowed by itself")
	}
	if tt.HasText("This browser says it runs on") {
		t.Fatal("a warning for a phone connected to Automan")
	}
	press(t, tt, "Allow")
	ta.waitFor(t, "the phone", func() bool {
		tt.Advance(webApprovalsEvery)
		return tt.HasText("iPhone · Safari · alex@example.com · on Pixel 9") && !tt.HasText("A browser asks to answer approvals")
	})
	// Kept by the phone's id, not its label in the menu.
	if id := ta.devices.Peek()[0].Info.ID; len(fa.allowed) != 1 || fa.allowed[0] != "req1" || fa.devices[0] != id {
		t.Fatalf("allowed %v on %v", fa.allowed, fa.devices)
	}
	press(t, tt, "Remove")
	ta.waitFor(t, "no phone", func() bool { tt.Frame(); return tt.HasText("None yet.") })
}

// A browser that says it runs on an Android phone, said to be on another
// device while an Android phone is connected: Settings warns that it may
// be that phone, whose agent could then answer.
func TestWebApprovalsOtherDevice(t *testing.T) {
	ta, fa, tt := webApprovalsApp(t, true)
	fa.requestFrom("Android · Chrome")
	ta.waitFor(t, "the request", func() bool { tt.Advance(webApprovalsEvery); return tt.HasText("Which phone is this browser on?") })
	press(t, tt, "Choose…")
	press(t, tt, "Another device")
	settle(tt)
	if !tt.HasText("This browser says it runs on an Android phone, and an Android phone is connected to Automan.") {
		t.Fatalf("no warning: %q", tt.Texts())
	}
	press(t, tt, "Allow")
	ta.waitFor(t, "the phone", func() bool { tt.Frame(); return len(fa.Phones()) == 1 })
	if fa.devices[0] != "" {
		t.Fatalf("allowed on %q", fa.devices[0])
	}
}

// TestWebApprovalsScreenshots writes Settings › Phones › Web mirror with a
// request to answer approvals, in each language and theme, to the folder
// AUTOMAN_SCREENSHOTS names.
func TestWebApprovalsScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			ta, fa, _ := webApprovalsApp(t, true)
			fa.request()
			tt := shotTester(t, ta, lang, dark, 1280, 2000)
			ta.waitFor(t, "the request", func() bool { tt.Advance(webApprovalsEvery); return tt.HasText("482 913") })
			settle(tt)
			theme := map[bool]string{false: "light", true: "dark"}[dark]
			shot(tt, "web-approvals-settings-"+theme+"-"+langShort(lang)+".png")
		}
	}
}
