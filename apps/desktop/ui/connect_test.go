package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	s "github.com/egoist/mygo/style"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/agents"
	"github.com/zero-agentic/automan/internal/gateway"
)

func TestShellWord(t *testing.T) {
	plain := "/Applications/Automan.app/Contents/MacOS/Automan"
	if got := shellWord(plain); got != plain {
		t.Errorf("shellWord(%q) = %q, want it as it is", plain, got)
	}
	cases := map[string]string{
		"/Users/me/My Apps/Automan.app/Contents/MacOS/Automan": `'/Users/me/My Apps/Automan.app/Contents/MacOS/Automan'`,
		"/tmp/it's/automan": `'/tmp/it'\''s/automan'`,
	}
	if runtime.GOOS == "windows" {
		cases = map[string]string{
			`C:\Users\Jane Doe\AppData\Local\Programs\Automan\Automan.exe`: `"C:\Users\Jane Doe\AppData\Local\Programs\Automan\Automan.exe"`,
		}
	}
	for in, want := range cases {
		if got := shellWord(in); got != want {
			t.Errorf("shellWord(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAgentCommand(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	cmd := agentCommand()
	if !strings.HasSuffix(cmd, " mcp") || !strings.Contains(cmd, filepath.Base(exe)) {
		t.Errorf("agentCommand() = %q, want this executable (%s) and mcp", cmd, exe)
	}
	if strings.Contains(agentProgram(), "automan ") || agentProgram() == "automan" {
		t.Errorf("agentProgram() = %q: a name on the PATH, which another program can take", agentProgram())
	}
}

func TestConnectAgents(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.sync()
	ta.openSettings(secAgents)
	tt := newTester(t, ta.view, 1280, 2400)
	claude := "claude mcp add --scope user automan -- " + agentCommand()
	// Without a way to change agents' settings, the commands show under
	// their labels; copying them gives their text.
	for _, want := range []string{"Connect an agent", "Command to add Automan to Claude Code", "Command that starts Automan for an agent"} {
		if !tt.HasText(want) {
			t.Fatalf("Settings › Agents lacks %q: %q", want, tt.Texts())
		}
	}
	for label, want := range map[string]string{
		"Copy the command for Claude Code":  claude,
		"Copy the command for other agents": agentCommand(),
	} {
		press(t, tt, label)
		if tt.Clipboard() != want {
			t.Errorf("%s copied %q, want %q", label, tt.Clipboard(), want)
		}
	}
}

// fakeSetup is the agents on a computer that is not this one.
type fakeSetup struct {
	mu      sync.Mutex
	list    []agents.Status
	calls   []string
	err     error
	restart agents.RestartKind
	opens   map[string]bool // agents whose Connect opens Automan's extension in their app
	byHand  map[string]bool // agents whose Connect leaves Automan's extension to drag into their app
}

// fakeBundle is where fakeSetup's Connect puts Automan's extension.
const fakeBundle = "/data/agents/Automan.mcpb"

func (f *fakeSetup) Find(context.Context) []agents.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agents.Status(nil), f.list...)
}

func (f *fakeSetup) change(id string, state agents.State, what string) (agents.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, what+" "+id)
	if f.err != nil {
		return agents.Result{}, f.err
	}
	if what == "connect" && f.opens[id] {
		return agents.Result{Opened: fakeBundle}, nil
	}
	if what == "connect" && f.byHand[id] {
		return agents.Result{ByHand: fakeBundle}, nil
	}
	for i := range f.list {
		if f.list[i].ID == id {
			f.list[i].State, f.list[i].Why = state, agents.WhyNone
		}
	}
	return agents.Result{Backups: []string{"/backups/" + id}, Restart: f.restart}, nil
}

func (f *fakeSetup) Connect(_ context.Context, id string) (agents.Result, error) {
	return f.change(id, agents.Connected, "connect")
}

func (f *fakeSetup) Remove(_ context.Context, id string) (agents.Result, error) {
	return f.change(id, agents.NotConnected, "remove")
}

func (f *fakeSetup) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func someAgents() []agents.Status {
	return []agents.Status{
		{ID: "claude-code", Name: "Claude Code", Found: true, Settings: "/home/.claude.json", Restart: agents.RestartSession},
		{ID: "codex", Name: "Codex", Found: true, State: agents.Outdated, Why: agents.WhyMissing, Settings: "/home/.codex/config.toml"},
		{ID: "cursor", Name: "Cursor", Found: true, State: agents.Connected, Settings: "/home/.cursor/mcp.json"},
		{ID: "vscode", Name: "VS Code"},
		{ID: "gemini", Name: "Gemini CLI"},
	}
}

func setupApp(t *testing.T, s fakeapi.Scenario, list []agents.Status) (*testApp, *fakeSetup) {
	t.Helper()
	ta := newTestApp(t, s)
	f := &fakeSetup{list: list, restart: agents.RestartSession}
	ta.opt.AgentSetup = f
	ta.sync()
	return ta, f
}

// agentsRead waits for the agents on this computer and the gateway's.
func agentsRead(t *testing.T, ta *testApp, tt *mg.Tester) {
	t.Helper()
	_, canList := ta.app.api.(agentLister)
	ta.waitFor(t, "the agents", func() bool {
		tt.Frame()
		return ta.agents.setup.Peek().Loaded && (!canList || ta.agents.gw.Peek().Loaded)
	})
	settle(tt)
}

// noAgents is a fake gateway that no agent has connected to yet.
type noAgents struct{ *fakeapi.API }

func (noAgents) Agents(context.Context) ([]gateway.AgentView, error) { return nil, nil }

// firstRun is setupApp on a gateway that no agent has connected to.
func firstRun(t *testing.T, s fakeapi.Scenario, list []agents.Status) (*testApp, *fakeSetup) {
	t.Helper()
	ta, f := setupApp(t, s, list)
	ta.app.api = noAgents{ta.api}
	return ta, f
}

func TestConnectAgentsFound(t *testing.T) {
	ta, f := setupApp(t, fakeapi.OnePhone, someAgents())
	ta.openSettings(secAgents)
	tt := newTester(t, ta.view, 1280, 2400)
	agentsRead(t, ta, tt)
	for _, want := range []string{"Claude Code", "Not connected", "Codex", "Starts an Automan that is no longer there", "Cursor", "Connected",
		"Not on this computer: VS Code and Gemini CLI.", "Add an agent by hand"} {
		if !tt.HasText(want) {
			t.Fatalf("lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("Command that starts Automan for an agent") {
		t.Error("the commands show before Add an agent by hand")
	}
	// Connect: the setup connects it, and the row says what to do next.
	press(t, tt, "Connect Claude Code")
	ta.waitFor(t, "the connection", func() bool { tt.Frame(); return tt.HasText("Start a new Claude Code session") })
	if got := f.called(); len(got) != 1 || got[0] != "connect claude-code" {
		t.Errorf("calls %q", got)
	}
	if !tt.HasText("Automan kept a copy of the settings as they were.") {
		t.Errorf("no word of the copy: %q", tt.Texts())
	}
	var revealed string
	ta.reveal = func(p string) { revealed = p }
	press(t, tt, "Show the copy of Claude Code's settings")
	if revealed != "/backups/claude-code" {
		t.Errorf("showed %q", revealed)
	}
	// Update sets an outdated entry right; Remove takes Automan out.
	press(t, tt, "Update Automan in Codex")
	ta.waitFor(t, "the update", func() bool { tt.Frame(); return len(f.called()) == 2 && !ta.agents.anyBusy() })
	press(t, tt, "Remove Automan from Cursor")
	ta.waitFor(t, "the removal", func() bool { tt.Frame(); return tt.HasText("Removed.") })
	if got := f.called(); strings.Join(got, ", ") != "connect claude-code, connect codex, remove cursor" {
		t.Errorf("calls %q", got)
	}
	// A failure says why.
	f.mu.Lock()
	f.err = errors.New("Automan left /home/.cursor/mcp.json as it is: not valid JSON at byte 3")
	f.mu.Unlock()
	press(t, tt, "Connect Cursor")
	ta.waitFor(t, "the failure", func() bool {
		tt.Frame()
		return tt.HasText("That didn't work: Automan left /home/.cursor/mcp.json as it is")
	})
	// The commands still show, on asking.
	press(t, tt, "Add an agent by hand")
	if !tt.HasText("Command that starts Automan for an agent") {
		t.Error("no commands")
	}
}

func TestConnectAgentsNoneFound(t *testing.T) {
	ta, _ := setupApp(t, fakeapi.OnePhone, []agents.Status{
		{ID: "claude-code", Name: "Claude Code"}, {ID: "claude-desktop", Name: "Claude Desktop"}, {ID: "codex", Name: "Codex"},
	})
	ta.openSettings(secAgents)
	tt := newTester(t, ta.view, 1280, 2400)
	agentsRead(t, ta, tt)
	for _, want := range []string{"Automan found no agent on this computer.", "Get Claude Code", "Get Claude Desktop", "Automan also works with Codex."} {
		if !tt.HasText(want) {
			t.Fatalf("lacks %q: %q", want, tt.Texts())
		}
	}
	var opened string
	saved := openURL
	openURL = func(_ *mg.Context, u string, done func(error)) { opened = u; done(nil) }
	t.Cleanup(func() { openURL = saved })
	press(t, tt, "Get Claude Code")
	if !strings.HasPrefix(opened, "https://claude.com/") {
		t.Errorf("opened %q", opened)
	}
}

// TestConnectAgentsInView: while no agent has connected, Settings › Agents
// says to connect one below, and Connect an agent comes right under that,
// before Ask Automan, so that the way to connect one shows without scrolling
// in the default window and the smallest, in each language, whether Automan
// found agents on this computer or not. Once one has connected, Ask Automan
// comes first again.
func TestConnectAgentsInView(t *testing.T) {
	sizes := [][2]float32{{1280, 820}, {1040, 620}}
	for _, f := range []struct {
		what  string
		list  []agents.Status
		first func() string // the label of the first way to connect
	}{
		{"agents found", []agents.Status{{ID: "claude-code", Name: "Claude Code", Found: true}, {ID: "claude-desktop", Name: "Claude Desktop", Found: true}, {ID: "codex", Name: "Codex"}},
			func() string { return locales.ConnectConnectLabel("Claude Code") }},
		{"none found", []agents.Status{{ID: "claude-code", Name: "Claude Code"}, {ID: "claude-desktop", Name: "Claude Desktop"}, {ID: "codex", Name: "Codex"}},
			func() string { return locales.ConnectGet("Claude Code") }},
	} {
		for _, lang := range testLanguages() {
			for _, size := range sizes {
				ta, _ := firstRun(t, fakeapi.OnePhone, f.list)
				ta.opt.Pilot = newFakePilot(t)
				ta.openSettings(secAgents)
				// The window, and one as wide that is tall enough to
				// show everything, to tell what a whole element measures.
				tt, tall := newTester(t, ta.view, size[0], size[1]), newTester(t, ta.view, size[0], 4000)
				inLanguage(t, lang, tt, tall)
				agentsRead(t, ta, tt)
				settle(tall)
				what := fmt.Sprintf("%s, %s, %vx%v", f.what, lang, size[0], size[1])
				if !tt.HasText(locales.SettingsAgentsNone()) {
					t.Errorf("%s: no word that no agent has connected: %q", what, tt.Texts())
				}
				for _, s := range []string{locales.ConnectIntro(), f.first()} {
					if box, ok := wholeInView(tt, tall, s, size[1]); !ok {
						t.Errorf("%s: %q %v does not show whole without scrolling", what, s, box)
					}
				}
				connect, _ := tall.Find(locales.ConnectIntro())
				if ask, ok := tall.Find(locales.SettingsAskIntro()); !ok || ask.Y < connect.Y {
					t.Errorf("%s: Connect an agent %v comes after Ask Automan %v", what, connect, ask)
				}
			}
		}
	}

	ta, _ := setupApp(t, fakeapi.OnePhone, someAgents())
	ta.opt.Pilot = newFakePilot(t)
	ta.openSettings(secAgents)
	tall := newTester(t, ta.view, 1280, 4000)
	ta.waitFor(t, "the agents", func() bool { tall.Frame(); return len(ta.agents.gw.Peek().List) > 0 })
	settle(tall)
	connect, okConnect := tall.Find(locales.ConnectIntro())
	if ask, okAsk := tall.Find(locales.SettingsAskIntro()); !okConnect || !okAsk || connect.Y < ask.Y {
		t.Errorf("with an agent connected, Connect an agent %v (%v) comes before Ask Automan %v (%v)", connect, okConnect, ask, okAsk)
	}
}

// wholeInView returns the box of the element labelled s in tt's window of
// height h, and whether it shows whole there without scrolling: in the
// window, and as big as in tall, the same view in a window tall enough to
// show everything.
func wholeInView(tt, tall *mg.Tester, s string, h float32) (mg.Rect, bool) {
	const eps = 0.5
	box, ok := tt.Find(s)
	full, okFull := tall.Find(s)
	return box, ok && okFull && full.H > 0 && box.W >= full.W-eps && box.H >= full.H-eps && box.Y+box.H <= h+eps
}

func TestAgentCard(t *testing.T) {
	one := []agents.Status{{ID: "claude-code", Name: "Claude Code", Found: true}, {ID: "codex", Name: "Codex"}}
	ta, f := firstRun(t, fakeapi.NoPhones, one)
	tt := cardTester(t, ta)
	if !tt.HasText("Automan found Claude Code on this computer.") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	// One found: the card connects it.
	press(t, tt, "Connect Claude Code")
	ta.waitFor(t, "the connection", func() bool { tt.Frame(); return !tt.HasText("Automan found Claude Code") })
	if got := f.called(); len(got) != 1 || got[0] != "connect claude-code" {
		t.Errorf("calls %q", got)
	}

	// Several found: Choose… opens Settings › Agents.
	ta, _ = firstRun(t, fakeapi.NoPhones, []agents.Status{
		{ID: "claude-code", Name: "Claude Code", Found: true}, {ID: "codex", Name: "Codex", Found: true}, {ID: "cursor", Name: "Cursor", Found: true},
	})
	tt = cardTester(t, ta)
	if !tt.HasText("Automan found Claude Code, Codex and Cursor on this computer.") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	press(t, tt, "Choose…")
	settle(tt)
	if ta.page.Peek() != pageSettings || ta.settingsSec.Peek() != secAgents || tt.HasText("Automan found Claude Code, Codex") {
		t.Errorf("Choose… went to page %v, section %v", ta.page.Peek(), ta.settingsSec.Peek())
	}

	// None found: where to get one; Not now hides the card.
	ta, _ = firstRun(t, fakeapi.NoPhones, []agents.Status{{ID: "claude-code", Name: "Claude Code"}})
	tt = cardTester(t, ta)
	if !tt.HasText("Automan lets an AI agent use your phone.") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	press(t, tt, "Not now")
	settle(tt)
	if tt.HasText("Automan lets an AI agent use your phone.") {
		t.Error("Not now kept the card")
	}

	// An agent that can't start Automan: Fix.
	ta, f = firstRun(t, fakeapi.NoPhones, []agents.Status{
		{ID: "claude-code", Name: "Claude Code", Found: true, State: agents.Outdated, Why: agents.WhyMissing},
	})
	tt = cardTester(t, ta)
	if !tt.HasText("Claude Code can't start Automan") {
		t.Fatalf("no card: %q", tt.Texts())
	}
	press(t, tt, "Fix Automan in Claude Code")
	ta.waitFor(t, "the fix", func() bool { tt.Frame(); return !tt.HasText("can't start Automan") })
	if got := f.called(); len(got) != 1 || got[0] != "connect claude-code" {
		t.Errorf("calls %q", got)
	}
}

// cardTester shows the sidebar's agent card once the agents were read.
func cardTester(t *testing.T, ta *testApp) *mg.Tester {
	t.Helper()
	tt := newTester(t, func() {
		useTheme()
		mg.Column().Style(s.Width(sidebarWidth)).Children(ta.agentCard)
	}, 400, 400)
	agentsRead(t, ta, tt)
	return tt
}

func TestAgentCardWaitsForAnAgent(t *testing.T) {
	// An agent that ran a task can reach Automan: no card.
	ta, _ := setupApp(t, fakeapi.OnePhone, []agents.Status{{ID: "claude-code", Name: "Claude Code", Found: true}})
	tt := cardTester(t, ta)
	ta.waitFor(t, "a task", func() bool { tt.Frame(); return len(ta.tasks.Peek()) > 0 })
	settle(tt)
	if tt.HasText("Automan found Claude Code") {
		t.Error("a card while an agent works")
	}
}

// TestAgentSetupScreenshots draws Settings › Agents › Connect an agent,
// before and after an agent has connected, and the sidebar's card, in each
// of the client's languages, into $AUTOMAN_SCREENSHOTS, to look for text
// that is cut or overflows.
func TestAgentSetupScreenshots(t *testing.T) {
	shot := shotWriter(t)
	for _, lang := range testLanguages() {
		save := func(ta *testApp, name string, w, h float32) {
			t.Helper()
			tt := shotTester(t, ta, lang, false, w, h)
			agentsRead(t, ta, tt)
			shot(tt, name+".png")
		}
		// Settings › Agents before an agent has connected, with Ask
		// Automan, in the default window and the smallest.
		ta, _ := firstRun(t, fakeapi.NoPhones, []agents.Status{{ID: "claude-code", Name: "Claude Code", Found: true},
			{ID: "claude-desktop", Name: "Claude Desktop", Found: true}, {ID: "codex", Name: "Codex"}})
		ta.openSettings(secAgents)
		save(ta, "agents-first-"+lang, 1280, 820)
		save(ta, "agents-first-small-"+lang, 1040, 620)

		list := someAgents()
		list = append(list[:3:3], agents.Status{ID: "windsurf", Name: "Windsurf", Found: true,
			Problem: "Automan can't read ~/.codeium/windsurf/mcp_config.json: not valid JSON at byte 12: expected a colon"}, list[3], list[4])
		ta, _ = setupApp(t, fakeapi.OnePhone, list)
		ta.openSettings(secAgents)
		ta.changeAgent("claude-code", false)
		ta.waitFor(t, "the connection", func() bool { return ta.agents.changes.Peek()["claude-code"].done })
		save(ta, "agents-settings-"+lang, 1280, 820)

		// Claude Desktop, whose extension Windows would not open in it: in
		// Settings › Agents, and on the card.
		desktop := []agents.Status{{ID: "claude-desktop", Name: "Claude Desktop", Found: true, Opens: true}}
		ta, f := setupApp(t, fakeapi.NoPhones, desktop)
		f.byHand = map[string]bool{"claude-desktop": true}
		ta.openSettings(secAgents)
		ta.changeAgent("claude-desktop", false)
		ta.waitFor(t, "the extension", func() bool { return ta.agents.changes.Peek()["claude-desktop"].done })
		save(ta, "agents-settings-drag-"+lang, 1280, 820)

		ta, _ = setupApp(t, fakeapi.OnePhone, []agents.Status{{ID: "claude-code", Name: "Claude Code"}, {ID: "claude-desktop", Name: "Claude Desktop"},
			{ID: "codex", Name: "Codex"}, {ID: "cursor", Name: "Cursor"}, {ID: "vscode", Name: "VS Code"}})
		ta.openSettings(secAgents)
		save(ta, "agents-none-"+lang, 1280, 820)

		for name, list := range map[string][]agents.Status{
			"one":    {{ID: "claude-code", Name: "Claude Code", Found: true}},
			"many":   {{ID: "claude-code", Name: "Claude Code", Found: true}, {ID: "codex", Name: "Codex", Found: true}, {ID: "cursor", Name: "Cursor", Found: true}},
			"none":   {{ID: "claude-code", Name: "Claude Code"}},
			"broken": {{ID: "claude-code", Name: "Claude Code", Found: true, State: agents.Outdated, Why: agents.WhyMissing}},
		} {
			ta, _ := firstRun(t, fakeapi.NoPhones, list)
			tt := newTester(t, func() {
				useTheme()
				mg.Column().Style(s.Width(sidebarWidth), s.Padding(sp2)).Children(ta.agentCard)
			}, sidebarWidth+2*sp2, 300)
			tt.SetScale(2)
			inLanguage(t, lang, tt)
			agentsRead(t, ta, tt)
			shot(tt, "agents-card-"+name+"-"+lang+".png")
		}
	}
}

func TestConnectClaudeDesktop(t *testing.T) {
	ta, f := setupApp(t, fakeapi.OnePhone, []agents.Status{{ID: "claude-desktop", Name: "Claude Desktop", Found: true}})
	f.opens = map[string]bool{"claude-desktop": true}
	ta.openSettings(secAgents)
	tt := newTester(t, ta.view, 1280, 2400)
	agentsRead(t, ta, tt)
	press(t, tt, "Connect Claude Desktop")
	ta.waitFor(t, "the extension", func() bool {
		tt.Frame()
		return tt.HasText("Automan's extension is open in Claude Desktop: click Install there.")
	})
	// Installed there: connected, and only Claude Desktop removes it.
	f.mu.Lock()
	f.list[0].State, f.list[0].Extension = agents.Connected, true
	f.mu.Unlock()
	ta.agents.findSetup()
	ta.waitFor(t, "the installed extension", func() bool {
		tt.Frame()
		return tt.HasText("Connected as an extension. Remove it in Claude Desktop's Settings › Extensions.")
	})
	if _, ok := tt.Find("Remove Automan from Claude Desktop"); ok {
		t.Error("a Remove button for the extension")
	}
	if tt.HasText("click Install there") {
		t.Error("still says to install it")
	}
}

// TestConnectClaudeDesktopByHand: on Windows, when Windows doesn't open
// Automan's extension with Claude Desktop (as with its Microsoft Store
// version), Connect shows the file in File Explorer and says to drag it
// into Claude Desktop, never that it opened, until Claude Desktop has it.
func TestConnectClaudeDesktopByHand(t *testing.T) {
	ta, f := setupApp(t, fakeapi.OnePhone, []agents.Status{{ID: "claude-desktop", Name: "Claude Desktop", Found: true, Opens: true}})
	f.byHand = map[string]bool{"claude-desktop": true}
	var revealed []string
	ta.reveal = func(p string) { revealed = append(revealed, p) }
	ta.openSettings(secAgents)
	tt := newTester(t, ta.view, 1280, 2400)
	agentsRead(t, ta, tt)
	press(t, tt, "Connect Claude Desktop")
	ta.waitFor(t, "the connection", func() bool { tt.Frame(); return ta.agents.changes.Peek()["claude-desktop"].done })
	if !slices.Equal(revealed, []string{fakeBundle}) {
		t.Errorf("showed %q, want the extension", revealed)
	}
	if !tt.HasText(locales.ConnectToastByHand("Claude Desktop")) || tt.HasText(locales.ConnectToastOpened("Claude Desktop")) {
		t.Errorf("toasts in %q", tt.Texts())
	}
	line := locales.ConnectDoneByHand("Claude Desktop", "Automan.mcpb")
	if !tt.HasText(line) || tt.HasText("click Install there") {
		t.Fatalf("lacks the line, or says the extension opened: %q", tt.Texts())
	}
	// The link shows it again.
	press(t, tt, "Show Automan.mcpb")
	if !slices.Equal(revealed, []string{fakeBundle, fakeBundle}) {
		t.Errorf("showed %q", revealed)
	}
	// Installed there: the line and the link go, as for one that opened.
	f.mu.Lock()
	f.list[0].State, f.list[0].Extension = agents.Connected, true
	f.mu.Unlock()
	ta.agents.findSetup()
	ta.waitFor(t, "the installed extension", func() bool {
		tt.Frame()
		return tt.HasText("Connected as an extension. Remove it in Claude Desktop's Settings › Extensions.")
	})
	if tt.HasText(line) {
		t.Error("still says to drag it")
	}
	if _, ok := tt.Find("Show Automan.mcpb"); ok {
		t.Error("still a link to the extension")
	}
}

// TestAgentCardByHand: the sidebar's card for the one agent found says the
// same, with the link, until Claude Desktop has Automan's extension.
func TestAgentCardByHand(t *testing.T) {
	ta, f := firstRun(t, fakeapi.NoPhones, []agents.Status{{ID: "claude-desktop", Name: "Claude Desktop", Found: true, Opens: true}})
	f.byHand = map[string]bool{"claude-desktop": true}
	var revealed []string
	ta.reveal = func(p string) { revealed = append(revealed, p) }
	tt := cardTester(t, ta)
	press(t, tt, "Connect Claude Desktop")
	line := locales.ConnectDoneByHand("Claude Desktop", "Automan.mcpb")
	ta.waitFor(t, "the line", func() bool { tt.Frame(); return tt.HasText(line) })
	if tt.HasText("click Install there") {
		t.Error("says the extension opened")
	}
	press(t, tt, "Show Automan.mcpb")
	if !slices.Equal(revealed, []string{fakeBundle, fakeBundle}) {
		t.Errorf("showed %q", revealed)
	}
	// Installed there: an agent can reach Automan, and the card goes.
	f.mu.Lock()
	f.list[0].State, f.list[0].Extension = agents.Connected, true
	f.mu.Unlock()
	ta.agents.findSetup()
	ta.waitFor(t, "the installed extension", func() bool { tt.Frame(); return !tt.HasText(line) })
	if _, ok := tt.Find("Show Automan.mcpb"); ok {
		t.Error("still a link to the extension")
	}
}
