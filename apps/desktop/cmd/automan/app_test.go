package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/ui"
	"github.com/zero-agentic/automan/internal/demo"
	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/gateway"
	"github.com/zero-agentic/automan/internal/mcp"
	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/screen"
	"github.com/zero-agentic/automan/internal/secret"
)

func TestSettingsReachTheGateway(t *testing.T) {
	dir := t.TempDir()
	pol, err := policy.Load(filepath.Join(dir, "rules.yaml"), filepath.Join(dir, "apps.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	providers, _ := demo.World()
	for cat, e := range demo.PolicyApps() {
		pol.AddApps(cat, e)
	}
	g, err := gateway.New(gateway.Options{Providers: providers, Policy: pol})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	rg := &runningGateway{Policy: pol, G: g}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	s := ui.DefaultSettings()
	gatewaySettings(&s, rg)
	if s.Mode != policy.ModeAuto || !s.HideCodes {
		t.Fatalf("defaults from the gateway: %+v", s)
	}
	for _, b := range s.BlockedApps {
		if b.Name == "Northbank" {
			t.Fatalf("the client's sample apps leaked into real settings: %+v", s.BlockedApps)
		}
	}

	next := s
	next.Mode, next.HideCodes = policy.ModeRules, false
	next.BlockedApps = append(append([]ui.BlockedApp(nil), s.BlockedApps...), ui.BlockedApp{Name: "Chatter"})
	applySettings(rg, s, next, log)
	if pol.Mode() != policy.ModeRules || pol.HideCodes() {
		t.Fatalf("after applying: mode %q, hide codes %v", pol.Mode(), pol.HideCodes())
	}
	var again ui.Settings
	gatewaySettings(&again, rg)
	found := false
	for _, b := range again.BlockedApps {
		found = found || b.Name == "Chatter"
	}
	if !found {
		t.Fatalf("Chatter not blocked: %+v", again.BlockedApps)
	}

	// Unblocking it again.
	applySettings(rg, again, s, log)
	var third ui.Settings
	gatewaySettings(&third, rg)
	for _, b := range third.BlockedApps {
		if b.Name == "Chatter" {
			t.Fatalf("Chatter still blocked: %+v", third.BlockedApps)
		}
	}
}

// Unblocking a finance app in Settings › Safety unblocks it for agents. The
// bundled table names Google Wallet by package and by name; a row that kept
// only the name used to leave it blocked by its package (Wise on an iPhone).
func TestUnblockingABundledFinanceApp(t *testing.T) {
	dir := t.TempDir()
	pol, err := policy.Load(filepath.Join(dir, "rules.yaml"), filepath.Join(dir, "apps.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	providers, _ := demo.World()
	g, err := gateway.New(gateway.Options{Providers: providers, Policy: pol})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	rg := &runningGateway{Policy: pol, G: g}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	wallet := screen.App{ID: "com.google.android.apps.walletnfcrel", Name: "Google Wallet"}
	if _, blocked := pol.Blocked(wallet); !blocked {
		t.Fatal("Google Wallet is not blocked to begin with")
	}

	var s ui.Settings
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		gatewaySettings(&s, rg)
		if hasBlocked(s, "Google Wallet") || time.Now().After(deadline) {
			break
		}
	}
	if !hasBlocked(s, "Google Wallet") {
		t.Fatalf("Google Wallet is not listed: %+v", s.BlockedApps)
	}
	next := s
	next.BlockedApps = nil
	for _, b := range s.BlockedApps {
		if b.Name != "Google Wallet" {
			next.BlockedApps = append(next.BlockedApps, b)
		}
	}
	applySettings(rg, s, next, log)
	if rule, blocked := pol.Blocked(wallet); blocked {
		t.Fatalf("still blocked by %q after unblocking it in Settings", rule)
	}
	var again ui.Settings
	gatewaySettings(&again, rg)
	if hasBlocked(again, "Google Wallet") {
		t.Fatalf("listed again: %+v", again.BlockedApps)
	}
}

func hasBlocked(s ui.Settings, name string) bool {
	for _, b := range s.BlockedApps {
		if b.Name == name {
			return true
		}
	}
	return false
}

// TestSettingsFollowHandEdits reads what the gateway keeps of the
// settings again after hand edits of the rules files, only once the policy
// changed, and passes on a later change from Settings without undoing
// them.
func TestSettingsFollowHandEdits(t *testing.T) {
	dir := t.TempDir()
	rules, apps := filepath.Join(dir, "rules.yaml"), filepath.Join(dir, "apps.yaml")
	pol, err := policy.Load(rules, apps)
	if err != nil {
		t.Fatal(err)
	}
	providers, _ := demo.World()
	g, err := gateway.New(gateway.Options{Providers: providers, Policy: pol})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	rg := &runningGateway{Policy: pol, G: g}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	blocked := func(s ui.Settings, name string) bool {
		for _, b := range s.BlockedApps {
			if b.Name == name {
				return b.Kind == policy.CategoryLabel(policy.CatBlocked)
			}
		}
		return false
	}

	s, v, ok := policySettings(rg, -1)
	if !ok || s.Mode != policy.ModeAuto || !s.HideCodes || blocked(s, "Chatter") {
		t.Fatalf("first read: %v %+v", ok, s)
	}
	if _, _, ok := policySettings(rg, v); ok {
		t.Fatal("read again with the policy as it was")
	}

	// By hand: Full access, codes show, Chatter blocked.
	data, err := os.ReadFile(rules)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.NewReplacer("\nmode: auto\n", "\nmode: full\n", "\nmask_codes: true\n", "\nmask_codes: false\n").Replace(string(data))
	for path, text := range map[string]string{rules: edited, apps: "add:\n  blocked:\n    names: [Chatter]\n"} {
		if err := os.WriteFile(path+".edit", []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".edit", path); err != nil {
			t.Fatal(err)
		}
	}
	pol.Refresh() // as the gateway does every two seconds
	s2, v2, ok := policySettings(rg, v)
	if !ok || v2 == v || s2.Mode != policy.ModeFull || s2.HideCodes || !blocked(s2, "Chatter") {
		t.Fatalf("after the hand edits: %v, version %d to %d, %+v", ok, v, v2, s2)
	}

	// Hide codes turned back on in Settings changes that alone.
	next := s2
	next.BlockedApps = append([]ui.BlockedApp(nil), s2.BlockedApps...)
	next.HideCodes = true
	applySettings(rg, s2, next, log)
	if pol.Mode() != policy.ModeFull || !pol.HideCodes() {
		t.Fatalf("after Hide codes: mode %q, hide codes %v", pol.Mode(), pol.HideCodes())
	}
	if _, ok := pol.Blocked(screen.App{Name: "Chatter"}); !ok {
		t.Fatal("Chatter is no longer blocked")
	}
	if data, _ := os.ReadFile(rules); !strings.Contains(string(data), "mode: full") {
		t.Fatalf("rules.yaml:\n%s", data)
	}
}

func TestAppFromText(t *testing.T) {
	if a := appFromText(" com.dinely.app "); a.ID != "com.dinely.app" || a.Name != "" {
		t.Errorf("package: %+v", a)
	}
	if a := appFromText("Google Wallet"); a.Name != "Google Wallet" || a.ID != "" {
		t.Errorf("name: %+v", a)
	}
}

func TestRemoteAgentsAndRecordingSettings(t *testing.T) {
	dir := t.TempDir()
	providers, _ := demo.World()
	g, err := gateway.New(gateway.Options{Providers: providers, DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rg := &runningGateway{G: g, Policy: g.Policy(), Remote: newRemoteAgents(mcp.New(g, "test"), "tok", log)}
	defer rg.Remote.Close()

	s := ui.DefaultSettings()
	startSettings(rg, s, log)
	if g.Retention() != 30 || rg.Remote.URL() != "" {
		t.Fatalf("start: retention %d, remote %q", g.Retention(), rg.Remote.URL())
	}
	next := s
	next.KeepDays, next.RemoteAgents, next.RemoteAddr = 7, true, "127.0.0.1:0"
	applySettings(rg, s, next, log)
	if g.Retention() != 7 {
		t.Fatalf("retention %d", g.Retention())
	}
	url := rg.Remote.URL()
	if !strings.HasPrefix(url, "http://127.0.0.1:") || !strings.HasSuffix(url, "/mcp") {
		t.Fatalf("remote url %q", url)
	}
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d", resp.StatusCode)
	}
	off := next
	off.RemoteAgents = false
	applySettings(rg, next, off, log)
	if rg.Remote.URL() != "" {
		t.Fatal("remote agents still on")
	}
	if _, err := http.Get(url); err == nil {
		t.Fatal("still listening")
	}
}

func TestPINNeedsTheSetting(t *testing.T) {
	ctx := context.Background()
	var reasons []string
	store := &secret.Memory{Confirm: func(reason string) error { reasons = append(reasons, reason); return nil }}
	p := pinSource{store: store}
	store.Save(secret.PINAccount("pixel"), "4711")
	if _, err := p.pin(ctx, "pixel"); err == nil || !strings.Contains(err.Error(), "off in Settings") {
		t.Fatalf("PIN with the setting off: %v", err)
	}
	p.on.Store(true)
	if pin, err := p.pin(ctx, "pixel"); err != nil || pin != "4711" {
		t.Fatalf("PIN %q, %v", pin, err)
	}
	if len(reasons) != 1 || reasons[0] != "unlock pixel" {
		t.Fatalf("confirmed for %q", reasons)
	}
	// Nothing saved: no prompt at all.
	if _, err := p.pin(ctx, "ipad"); !errors.Is(err, secret.ErrNotFound) || len(reasons) != 1 {
		t.Fatalf("no saved PIN: %v, %d prompts", err, len(reasons))
	}
	store.Confirm = func(string) error { return secret.ErrCancelled }
	if _, err := p.pin(ctx, "pixel"); !errors.Is(err, secret.ErrCancelled) {
		t.Fatalf("cancelled: %v", err)
	}
}

// Unlock without asking (#231) takes the PIN as an unlock does: only with
// the setting on, a PIN saved and the person's yes to a prompt that names
// the phone and the length.
func TestUnlockWindowPIN(t *testing.T) {
	ctx := context.Background()
	var reasons []string
	store := &secret.Memory{Confirm: func(reason string) error { reasons = append(reasons, reason); return nil }}
	p := pinSource{store: store}
	store.Save(secret.PINAccount("pixel"), "4711")
	if _, err := p.windowPIN(ctx, "pixel", 4*time.Hour); !errors.Is(err, errUnlockOff) || len(reasons) != 0 {
		t.Fatalf("with the setting off: %v, prompts %q", err, reasons)
	}
	p.on.Store(true)
	for length, want := range map[time.Duration]string{
		time.Hour:      "unlock pixel without asking for the next hour",
		4 * time.Hour:  "unlock pixel without asking for the next 4 hours",
		8 * time.Hour:  "unlock pixel without asking for the next 8 hours",
		24 * time.Hour: "unlock pixel without asking for the next 24 hours",
	} {
		reasons = nil
		if pin, err := p.windowPIN(ctx, "pixel", length); err != nil || pin != "4711" {
			t.Fatalf("%s: PIN %q, %v", length, pin, err)
		}
		if len(reasons) != 1 || reasons[0] != want {
			t.Fatalf("%s: confirmed for %q", length, reasons)
		}
	}
	reasons = nil
	if _, err := p.windowPIN(ctx, "ipad", time.Hour); !errors.Is(err, secret.ErrNotFound) || len(reasons) != 0 {
		t.Fatalf("no saved PIN: %v, prompts %q", err, reasons)
	}
	store.Confirm = func(string) error { return secret.ErrCancelled }
	if _, err := p.windowPIN(ctx, "pixel", time.Hour); !errors.Is(err, secret.ErrCancelled) {
		t.Fatalf("cancelled: %v", err)
	}
	// Turned off while the person confirmed: no PIN for the window.
	store.Confirm = func(string) error { p.on.Store(false); return nil }
	if pin, err := p.windowPIN(ctx, "pixel", time.Hour); !errors.Is(err, errUnlockOff) || pin != "" {
		t.Fatalf("turned off meanwhile: PIN %q, %v", pin, err)
	}
}

// An unlock in Full access reads the PIN without a prompt, and only with the
// setting on and a PIN saved.
func TestFullAccessPIN(t *testing.T) {
	ctx := context.Background()
	store := &secret.Memory{Confirm: func(string) error { t.Fatal("a prompt"); return nil }}
	p := pinSource{store: store}
	store.Save(secret.PINAccount("pixel"), "4711")
	if _, err := p.fullAccessPIN(ctx, "pixel"); !errors.Is(err, errUnlockOff) {
		t.Fatalf("with the setting off: %v", err)
	}
	p.on.Store(true)
	if pin, err := p.fullAccessPIN(ctx, "pixel"); err != nil || pin != "4711" {
		t.Fatalf("PIN %q, %v", pin, err)
	}
	if _, err := p.fullAccessPIN(ctx, "ipad"); !errors.Is(err, secret.ErrNotFound) {
		t.Fatalf("no saved PIN: %v", err)
	}
}

// Turning Settings › Unlock from this computer off ends unlock without
// asking on every phone.
func TestUnlockOffEndsUnlockWindows(t *testing.T) {
	dev := demo.NewDevice("pixel", "Pixel 9", driver.Android)
	g, err := gateway.New(gateway.Options{Providers: []driver.Provider{demo.NewProvider(driver.Android, dev)},
		DataDir: t.TempDir(), NoScreenshots: true, DiscoverEvery: 20 * time.Millisecond,
		UnlockWindowPIN: func(context.Context, string, time.Duration) (string, error) { return demo.PIN, nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	deadline := time.Now().Add(5 * time.Second)
	for len(g.Devices()) == 0 || g.Devices()[0].Status == gateway.DeviceOffline {
		if time.Now().After(deadline) {
			t.Fatal("the demo phone did not come online")
		}
		time.Sleep(10 * time.Millisecond)
	}
	rg := &runningGateway{G: g, Policy: g.Policy()}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	on := ui.DefaultSettings()
	on.UnlockFromComputer = true
	if err := g.OpenUnlockWindow("pixel", 4*time.Hour); err != nil {
		t.Fatal(err)
	}
	if until := g.Devices()[0].UnlockUntil; time.Until(until) < 3*time.Hour {
		t.Fatalf("window until %v", until)
	}
	applySettings(rg, on, on, log)
	if g.Devices()[0].UnlockUntil.IsZero() {
		t.Fatal("unchanged settings ended the window")
	}
	off := on
	off.UnlockFromComputer = false
	applySettings(rg, on, off, log)
	if until := g.Devices()[0].UnlockUntil; !until.IsZero() {
		t.Fatalf("the window stays until %v", until)
	}
}
