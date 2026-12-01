package policy

import (
	"testing"

	"github.com/zero-agentic/automan/internal/screen"
)

// The screens of Automan's Android app hold the person's approvals, Stop and
// rules: they are blocked, no task can lift that, and the agent can neither
// open them nor act on them, nor stop or uninstall the app. Pressing home
// still works, so the agent can leave. Other apps are not blocked by it.
func TestAutomanScreenBlocked(t *testing.T) {
	e := Default()
	for _, pkg := range []string{"app.automan.companion", "app.automan.companion.dev"} {
		automan := screen.App{ID: pkg, Name: "Automan"}
		if rule, blocked := e.Blocked(automan); !blocked || rule != RuleAutomanApps {
			t.Fatalf("Blocked(%s) = %q, %v", pkg, rule, blocked)
		}
		if rule, blocked := e.Blocked(screen.App{ID: pkg + "@10"}); !blocked || rule != RuleAutomanApps {
			t.Fatalf("Blocked(%s in a work profile) = %q, %v", pkg, rule, blocked)
		}

		for _, in := range []Input{
			{Op: OpLaunch, Launch: automan},
			{Op: OpLaunch, Launch: automan, AllowBlocked: true},
			{Op: OpTap, App: automan, Target: &screen.Element{Role: screen.RoleButton, Label: "Allow once"}},
			{Op: OpTap, App: automan, AllowBlocked: true},
			{Op: OpKey, Key: "back", App: automan},
			{Op: OpStop, Launch: automan},
			{Op: OpUninstall, Launch: automan},
		} {
			if v := e.Evaluate(in); v.Decision != Deny || v.Rule != RuleAutomanApps {
				t.Errorf("%s %s: %+v", pkg, in.Op, v)
			}
		}
		if v := e.Evaluate(Input{Op: OpKey, Key: "home", App: automan}); v.Decision == Deny {
			t.Errorf("home on %s: %+v", pkg, v)
		}
	}
	for _, other := range []string{"app.automan.companionx", "app.automan.standalone", "com.android.settings"} {
		if _, blocked := e.Blocked(screen.App{ID: other}); blocked {
			t.Errorf("%s is blocked", other)
		}
	}
}

// Automan's iPhone app is blocked the same way, under each id it gets: its
// own builds, desktop Automan's builds with the person's team, and SideStore's.
// Other apps whose ids merely start alike are not, nor are ids under
// "automan." without a team id after it.
func TestIPhoneAppBlocked(t *testing.T) {
	e := Default()
	for _, id := range []string{"app.automan.iphone", "app.automan.iphone.standalone", "app.automan.iphone.standalone.tunnel",
		"app.automan.iphone.ABCDE12345", "automan.abcde12345", "automan.abcde12345.activity", "AUTOMAN.ABCDE12345.Tunnel",
		"APP.AUTOMAN.IPHONE.APP"} {
		app := screen.App{ID: id, Name: "Automan"}
		if !IsAutomanScreen(app) || !IsAutomanApp(app) {
			t.Errorf("%s: IsAutomanScreen %v, IsAutomanApp %v", id, IsAutomanScreen(app), IsAutomanApp(app))
		}
		if rule, blocked := e.Blocked(app); !blocked || rule != RuleAutomanApps {
			t.Errorf("Blocked(%s) = %q, %v", id, rule, blocked)
		}
		for _, in := range []Input{
			{Op: OpLaunch, Launch: app, AllowBlocked: true},
			{Op: OpTap, App: app, AllowBlocked: true},
			{Op: OpUninstall, Launch: app},
		} {
			if v := e.Evaluate(in); v.Decision != Deny || v.Rule != RuleAutomanApps {
				t.Errorf("%s %s: %+v", id, in.Op, v)
			}
		}
	}
	for _, id := range []string{"app.automan.iphoneclone", "com.example.automan", "automan.notes", "automan.app.reader",
		"automan.abcde1234", "automan.abcde123456", "automan.abcde-1234.app"} {
		if _, blocked := e.Blocked(screen.App{ID: id}); blocked {
			t.Errorf("%s is blocked", id)
		}
	}
}

// XCTest runners are Automan's apps, which agents cannot uninstall or stop,
// but their screens are not blocked, even under ids that would otherwise
// read as Automan's iPhone app: Automan Helper built with the person's team is
// automan.<team id>.WebDriverAgentRunner.xctrunner.
func TestXCTestRunnerNotBlocked(t *testing.T) {
	e := Default()
	for _, id := range []string{"automan.abcde12345.WebDriverAgentRunner.xctrunner", "app.automan.iphone.helper.xctrunner",
		"com.example.WebDriverAgentRunner.xctrunner"} {
		app := screen.App{ID: id, Name: "Automan Helper"}
		if IsAutomanScreen(app) {
			t.Errorf("IsAutomanScreen(%s)", id)
		}
		if !IsAutomanApp(app) {
			t.Errorf("IsAutomanApp(%s) = false", id)
		}
		if rule, blocked := e.Blocked(app); blocked {
			t.Errorf("Blocked(%s) = %q", id, rule)
		}
		if v := e.Evaluate(Input{Op: OpTap, App: app}); v.Rule == RuleAutomanApps {
			t.Errorf("tap on %s: %+v", id, v)
		}
		for _, op := range []Op{OpUninstall, OpStop} {
			if v := e.Evaluate(Input{Op: op, Launch: app}); v.Decision != Deny || v.Rule != RuleAutomanApps {
				t.Errorf("%s %s: %+v", op, id, v)
			}
		}
	}
}
