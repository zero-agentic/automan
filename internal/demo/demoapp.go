package demo

import (
	"strings"

	"github.com/zero-agentic/automan/internal/screen"
)

// DemoApp is the package id of the test APK (internal/apppkg/testdata).
// Installed from it, the phone opens it on a sign-in screen, with a
// developer screen behind it that takes a token and a region. Saving the
// token toasts it back, as apps do, which shows where a read gives a value
// away. Its state is its fields, which clearing the app's data resets.
const DemoApp = "app.automan.testapp"

// Regions the Demo App offers, the first is the default.
var demoRegions = []string{"US", "EU", "Asia"}

// demoField is the id of a field of the Demo App, and the key of its value.
func demoField(name string) string { return DemoApp + ":" + name }

// demoDeveloper is the name of the developer screen.
var demoDeveloper = screenOf(DemoApp) + "/developer"

// renderDemoApp draws the Demo App's screens. Callers hold d.mu.
func (d *Device) renderDemoApp(b *builder, sub string, a added, field func(id, hint string) (string, []string)) {
	b.s.App = screen.App{Name: a.name, ID: a.id}
	input := func(name, hint string, extra ...string) {
		label, st := field(demoField(name), hint)
		b.row(screen.RoleInput, label, demoField(name), 120, append(append(st, screen.StateEditable), extra...)...)
	}
	if sub == "developer" {
		b.row(screen.RoleButton, "Back", demoField("back"), 100)
		input("token", "Developer token")
		b.row(screen.RoleText, "Region", demoField("regiontitle"), 80)
		region := d.demoRegion()
		for _, r := range demoRegions {
			var st []string
			if r == region {
				st = []string{screen.StateSelected}
			}
			b.row(screen.RoleButton, r, demoField("region:"+r), 120, st...)
		}
		b.row(screen.RoleButton, "Save", demoField("save"), 140)
		return
	}
	b.row(screen.RoleText, a.name+" "+a.version, "added:title", 120)
	if d.fields[demoField("signedin")] != "" {
		b.row(screen.RoleText, "Signed in as "+d.fields[demoField("email")], demoField("who"), 100)
	} else {
		input("email", "Email")
		_, st := field(demoField("password"), "Password")
		b.row(screen.RoleInput, "Password", demoField("password"), 120, append(st, screen.StateEditable, screen.StatePassword)...)
		b.row(screen.RoleButton, "Sign in", demoField("signin"), 140)
	}
	b.row(screen.RoleButton, "Developer", demoField("developer"), 120)
}

// demoRegion is the region the Demo App is set to. Callers hold d.mu.
func (d *Device) demoRegion() string {
	if r := d.fields[demoField("region")]; r != "" {
		return r
	}
	return demoRegions[0]
}

// pressDemoApp reacts to a tap on an element of the Demo App. Callers hold d.mu.
func (d *Device) pressDemoApp(id string) {
	toast := func(t string) { d.events = append(d.events, screen.Event{Kind: screen.EventToast, Text: t}) }
	d.focus = ""
	switch name := strings.TrimPrefix(id, DemoApp+":"); {
	case name == "email" || name == "password" || name == "token":
		d.focus = id
	case name == "signin":
		if d.fields[demoField("email")] == "" || d.fields[demoField("password")] == "" {
			toast("Enter your email and password")
			return
		}
		d.fields[demoField("signedin")] = "1"
		toast("Signed in")
	case name == "developer":
		d.stack = append(d.stack, demoDeveloper)
	case name == "back":
		d.stack = d.stack[:len(d.stack)-1]
	case strings.HasPrefix(name, "region:"):
		d.fields[demoField("region")] = strings.TrimPrefix(name, "region:")
	case name == "save":
		if d.fields[demoField("token")] == "" {
			toast("Enter a developer token")
			return
		}
		toast("Token saved: " + d.fields[demoField("token")] + " (" + d.demoRegion() + ")")
	}
}
