package ui

import (
	"context"
	"sync"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// remoteTailnetApp is Settings › Agents with remote agents on and a fake
// Tailscale that says what tn holds.
func remoteTailnetApp(t *testing.T) (*testApp, *mg.Tester, func(RemoteTailnet)) {
	t.Helper()
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.opt.AgentToken = "tok-5ecret"
	ta.opt.NewAgentToken = func() (string, error) { return "new-agent-token", nil }
	var mu sync.Mutex
	var tn RemoteTailnet
	var addrs []string
	ta.opt.RemoteTailnet = func(_ context.Context, addr string) RemoteTailnet {
		mu.Lock()
		defer mu.Unlock()
		addrs = append(addrs, addr)
		return tn
	}
	ta.settings.Update(func(s *Settings) { s.RemoteAgents = true })
	ta.sync()
	ta.openSettings(secAgents)
	tt := newTester(t, ta.view, 1280, 4000)
	set := func(v RemoteTailnet) {
		mu.Lock()
		tn = v
		mu.Unlock()
		tt.Advance(tailnetEveryRemote) // Settings reads Tailscale again
	}
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, a := range addrs {
			if a != DefaultRemoteAddr {
				t.Errorf("Tailscale read for %q, want %q", a, DefaultRemoteAddr)
			}
		}
	})
	return ta, tt, set
}

// Remote agents shows nothing about the tailnet without Tailscale; the
// command that serves Automan on the tailnet while Tailscale is connected
// but does not serve it; and the tailnet URL once it does.
func TestRemoteAgentsTailnet(t *testing.T) {
	ta, tt, set := remoteTailnetApp(t)
	ta.waitFor(t, "Tailscale read", func() bool { tt.Frame(); return tt.HasText(locales.RemoteURLTitle()) })
	if tt.HasText("Agents on your tailnet") || tt.HasText("Tailnet URL") {
		t.Fatalf("the tailnet shows without Tailscale: %q", tt.Texts())
	}

	set(RemoteTailnet{Name: "macbook.tail1234.ts.net"})
	ta.waitFor(t, "the serve command", func() bool { tt.Frame(); return tt.HasText("Agents on your tailnet") })
	if !tt.HasText("Command to serve Automan on your tailnet") || !tt.HasText("https://macbook.tail1234.ts.net/mcp") || tt.HasText("Tailnet URL") {
		t.Errorf("the serve command: %q", tt.Texts())
	}

	set(RemoteTailnet{Name: "macbook.tail1234.ts.net", URL: "https://macbook.tail1234.ts.net/mcp"})
	ta.waitFor(t, "the tailnet URL", func() bool { tt.Frame(); return tt.HasText("Tailnet URL") })
	if tt.HasText("Agents on your tailnet") || tt.HasText("Command to serve Automan on your tailnet") {
		t.Errorf("the serve command stays once Tailscale serves Automan: %q", tt.Texts())
	}
	press(t, tt, "Copy the tailnet url")
	if got := tt.Clipboard(); got != "https://macbook.tail1234.ts.net/mcp" {
		t.Errorf("copied %q", got)
	}
}

// Remote agents marks the URL Tailscale Funnel gives to the internet as
// public, warns that only the agent token keeps anyone out, and gives the
// command that turns Funnel off, never one that turns it on. With Funnel
// on from a command running in a terminal, it says to stop that command.
func TestRemoteAgentsFunnel(t *testing.T) {
	ta, tt, set := remoteTailnetApp(t)
	const url = "https://macbook.tail1234.ts.net/mcp"
	notShown := func(state string, texts ...string) {
		t.Helper()
		for _, s := range texts {
			if tt.HasText(s) {
				t.Errorf("%s: %q shows: %q", state, s, tt.Texts())
			}
		}
	}

	set(RemoteTailnet{Name: "macbook.tail1234.ts.net", URL: url, Funnel: true, FunnelOff: "tailscale funnel --https=443 off"})
	ta.waitFor(t, "the public URL", func() bool { tt.Frame(); return tt.HasText("Public URL (Tailscale Funnel)") })
	shows(t, tt, "Tailscale Funnel serves Automan here to the whole internet",
		"Anyone on the internet can reach Automan at this address, and only the agent token keeps them out.",
		"click New token", "Turn off Tailscale Funnel", "Command to turn off Tailscale Funnel for Automan")
	notShown("Funnel on", "Tailnet URL", "Agents on your tailnet", "Command to serve Automan on your tailnet", "--bg")
	press(t, tt, "Copy the public url")
	if got := tt.Clipboard(); got != url {
		t.Errorf("copied %q, want the public URL", got)
	}
	// The off command's Copy button ends the row of its title and hint,
	// over the command.
	title, ok1 := tt.Find("Turn off Tailscale Funnel")
	hint, ok2 := tt.Find(locales.RemoteFunnelOffHint())
	cmd, ok3 := tt.Find("Command to turn off Tailscale Funnel for Automan")
	if !ok1 || !ok2 || !ok3 || cmd.W == 0 || hint.H == 0 {
		t.Fatalf("the off command: %v %v %v", title, hint, cmd)
	}
	tt.ClickAt(mg.Point{X: cmd.X + cmd.W - 14, Y: (title.Y + hint.Y + hint.H) / 2})
	tt.Frame()
	if got := tt.Clipboard(); got != "tailscale funnel --https=443 off" {
		t.Errorf("copied %q, want the command that turns Funnel off", got)
	}

	// Funnel from `tailscale funnel 7465` running in a terminal.
	set(RemoteTailnet{Name: "macbook.tail1234.ts.net", URL: url, Funnel: true})
	ta.waitFor(t, "where Funnel runs", func() bool { tt.Frame(); return tt.HasText("A tailscale funnel command running in a terminal") })
	shows(t, tt, "Public URL (Tailscale Funnel)", "Anyone on the internet can reach Automan", "Turn off Tailscale Funnel")
	notShown("Funnel in a terminal", "Command to turn off Tailscale Funnel for Automan", "Tailnet URL", "Command to serve Automan on your tailnet")

	// Funnel off: the tailnet URL again.
	set(RemoteTailnet{Name: "macbook.tail1234.ts.net", URL: url})
	ta.waitFor(t, "the tailnet URL", func() bool { tt.Frame(); return tt.HasText("Tailnet URL") })
	notShown("Funnel off", "Public URL", "Anyone on the internet", "Turn off Tailscale Funnel", "A tailscale funnel command")
}

func TestServeCommand(t *testing.T) {
	for addr, want := range map[string]string{
		"127.0.0.1:7465":   "tailscale serve --bg 7465",
		"localhost:7466":   "tailscale serve --bg 7466",
		"[::1]:7465":       "tailscale serve --bg 7465",
		"0.0.0.0:7465":     "tailscale serve --bg 7465",
		":7465":            "tailscale serve --bg 7465",
		"192.168.1.5:7465": "tailscale serve --bg http://192.168.1.5:7465",
		"100.101.2.3:7465": "tailscale serve --bg http://100.101.2.3:7465",
		"not an address":   "",
	} {
		if got := serveCommand(addr); got != want {
			t.Errorf("%s: %q, want %q", addr, got, want)
		}
	}
}

// TestRemoteAgentsTailnetScreenshots draws Remote agents with the serve
// command, with the tailnet URL, and with the public URL of Tailscale
// Funnel (turned on with --bg, and from a terminal), in light and dark, in
// each of the app's languages, into $AUTOMAN_SCREENSHOTS, for the notes.
func TestRemoteAgentsTailnetScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		for _, dark := range []bool{false, true} {
			ta, _, set := remoteTailnetApp(t)
			st := shotTester(t, ta, lang, dark, 1280, 1300)
			theme := map[bool]string{false: "light", true: "dark"}[dark]
			for _, c := range []struct {
				name, want string
				tn         RemoteTailnet
			}{
				{"serve", "Command to serve Automan on your tailnet", RemoteTailnet{Name: "macbook.tail1234.ts.net"}},
				{"url", locales.RemoteTailnetURL(), RemoteTailnet{Name: "macbook.tail1234.ts.net", URL: "https://macbook.tail1234.ts.net/mcp"}},
				{"funnel", locales.RemoteFunnelOffLabel(), RemoteTailnet{Name: "macbook.tail1234.ts.net", URL: "https://macbook.tail1234.ts.net/mcp", Funnel: true,
					FunnelOff: "tailscale funnel --https=443 off"}},
				{"funnel-terminal", locales.RemoteFunnelOffForeground(), RemoteTailnet{Name: "macbook.tail1234.ts.net", URL: "https://macbook.tail1234.ts.net/mcp", Funnel: true}},
			} {
				set(c.tn)
				st.Advance(tailnetEveryRemote)
				ta.waitFor(t, c.name, func() bool { st.Frame(); return st.HasText(c.want) })
				settle(st)
				shot(st, "remote-tailnet-"+c.name+"-"+lang+"-"+theme+".png")
			}
		}
	}
}

// shows wants each text in what tt shows.
func shows(t *testing.T, tt *mg.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
}
