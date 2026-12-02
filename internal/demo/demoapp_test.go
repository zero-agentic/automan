package demo

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/internal/driver"
	"github.com/zero-agentic/automan/internal/screen"
)

const testAPK = "../apppkg/testdata/automan-test-1.apk"

// tapLabel taps the element with this label, as read (a field shows its value).
func tapLabel(t *testing.T, d *Device, label string) {
	t.Helper()
	s, err := d.Observe(context.Background(), driver.ObserveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range s.Elements {
		if e.Label == label {
			if err := d.Tap(context.Background(), e.Bounds.Center(), driver.TapOptions{}); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("%q is not on the screen:\n%s", label, s.Render())
}

func typeInto(t *testing.T, d *Device, field, text string) {
	t.Helper()
	tapLabel(t, d, field)
	if err := d.Type(context.Background(), text, driver.TypeOptions{}); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, d *Device) *screen.Screen {
	t.Helper()
	s, err := d.Observe(context.Background(), driver.ObserveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The Demo App signs in, keeps a token and a region, and toasts the token
// back when it is saved.
func TestDemoApp(t *testing.T) {
	ctx := context.Background()
	d := NewDevice("p", "Pixel 9", driver.Android)
	if err := d.InstallPackage(ctx, []string{testAPK}); err != nil {
		t.Fatal(err)
	}
	if err := d.Launch(ctx, DemoApp); err != nil {
		t.Fatal(err)
	}
	if s := read(t, d); s.App.ID != DemoApp || !strings.Contains(s.Render(), `input "Email"`) || !strings.Contains(s.Render(), "Automan Test 1.0") {
		t.Fatalf("the sign-in screen:\n%s", s.Render())
	}

	// Signing in needs both fields.
	tapLabel(t, d, "Sign in")
	if got := read(t, d).Render(); !strings.Contains(got, `toast: "Enter your email and password"`) {
		t.Fatalf("an empty sign-in:\n%s", got)
	}
	typeInto(t, d, "Email", "li.na@example.com")
	typeInto(t, d, "Password", "Hunter2-zq9!")
	tapLabel(t, d, "Sign in")
	got := read(t, d).Render()
	if !strings.Contains(got, `toast: "Signed in"`) || !strings.Contains(got, `"Signed in as li.na@example.com"`) || strings.Contains(got, "Hunter2") {
		t.Fatalf("signed in:\n%s", got)
	}

	// A token and a region, and a save that toasts the token.
	tapLabel(t, d, "Developer")
	typeInto(t, d, "Developer token", "tok_live_9f2c1d77ab")
	tapLabel(t, d, "EU")
	if got := read(t, d).Render(); !strings.Contains(got, `input "tok_live_9f2c1d77ab"`) || !regexp.MustCompile(`button "EU" @\S+ selected`).MatchString(got) {
		t.Fatalf("developer screen:\n%s", got)
	}
	tapLabel(t, d, "Save")
	if got := read(t, d).Render(); !strings.Contains(got, `toast: "Token saved: tok_live_9f2c1d77ab (EU)"`) {
		t.Fatalf("saved:\n%s", got)
	}

	// Back leaves the developer screen; a phone that closes the app goes home.
	tapLabel(t, d, "Back")
	if got := read(t, d).Render(); !strings.Contains(got, `button "Developer"`) {
		t.Fatalf("back:\n%s", got)
	}
	tapLabel(t, d, "Developer")
	if err := d.StopApp(ctx, DemoApp); err != nil {
		t.Fatal(err)
	}
	if s := read(t, d); s.App.ID == DemoApp {
		t.Fatalf("stopped, still in the app:\n%s", s.Render())
	}
}

// Clearing the Demo App's data signs it out and forgets its token and
// region, and leaves it installed; another app's fields stay.
func TestClearApp(t *testing.T) {
	ctx := context.Background()
	d := NewDevice("p", "Pixel 9", driver.Android)
	if err := d.InstallPackage(ctx, []string{testAPK}); err != nil {
		t.Fatal(err)
	}
	if err := d.Launch(ctx, DemoApp); err != nil {
		t.Fatal(err)
	}
	typeInto(t, d, "Email", "li.na@example.com")
	typeInto(t, d, "Password", "Hunter2-zq9!")
	tapLabel(t, d, "Sign in")
	tapLabel(t, d, "Developer")
	typeInto(t, d, "Developer token", "tok_live_9f2c1d77ab")
	tapLabel(t, d, "EU")
	d.fields["other:name"] = "kept"

	if err := d.ClearApp(ctx, DemoApp); err != nil {
		t.Fatal(err)
	}
	if err := d.Launch(ctx, DemoApp); err != nil {
		t.Fatal(err)
	}
	got := read(t, d).Render()
	if !strings.Contains(got, `input "Email"`) || strings.Contains(got, "li.na@example.com") {
		t.Fatalf("still signed in:\n%s", got)
	}
	tapLabel(t, d, "Developer")
	if got := read(t, d).Render(); strings.Contains(got, "tok_live") || !regexp.MustCompile(`button "US" @\S+ selected`).MatchString(got) {
		t.Fatalf("token or region kept:\n%s", got)
	}
	if d.fields["other:name"] != "kept" {
		t.Error("another app's data went")
	}
	if err := d.ClearApp(ctx, "app.not.installed"); !errors.Is(err, driver.ErrNotFound) {
		t.Errorf("not installed: %v", err)
	}
}
