package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/guides"
	"github.com/zero-agentic/automan/harness/ai/providers"
	"github.com/zero-agentic/automan/internal/operator"
)

func TestChooseMode(t *testing.T) {
	ready := composerIn{Pilot: true, Model: true, KeyKnown: true, Key: true}
	with := func(f func(*composerIn)) composerIn { in := ready; f(&in); return in }
	for _, tc := range []struct {
		name string
		in   composerIn
		want composerMode
	}{
		{"off", composerIn{}, modeNone},
		{"new", ready, modeNew},
		{"no model", with(func(in *composerIn) { in.Model, in.Key = false, false }), modeSetupModel},
		{"no key", with(func(in *composerIn) { in.Key = false }), modeSetupKey},
		{"keychain not yet", with(func(in *composerIn) { in.KeyKnown, in.Key = false, false }), modeNone},
		{"busy", with(func(in *composerIn) { in.Busy = true }), modeBlocked},
		{"running", with(func(in *composerIn) { in.Thread, in.Running = true, true }), modeRunning},
		{"running without a key", with(func(in *composerIn) { in.Thread, in.Running, in.Key, in.Model = true, true, false, false }), modeRunning},
		{"ended", with(func(in *composerIn) { in.Thread, in.Continuable = true, true }), modeContinue},
		{"ended on a busy phone", with(func(in *composerIn) { in.Thread, in.Continuable, in.Busy = true, true, true }), modeBlocked},
		{"cannot go on", with(func(in *composerIn) { in.Thread = true }), modeNewOnly},
		{"off while running", composerIn{Thread: true, Running: true}, modeNone},
	} {
		if got := chooseMode(tc.in); got != tc.want {
			t.Errorf("%s: mode %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestDraftsStayWithTheirConversation: words typed for one conversation
// never show in another's box, nor in a new conversation's.
func TestDraftsStayWithTheirConversation(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	field := func(name string) string {
		t.Helper()
		x, ok := tt.AccessByRole(mg.RoleTextField, name)
		if !ok {
			t.Fatalf("no %q in %q", name, tt.Texts())
		}
		return x.Value
	}
	typeIn := func(name, text string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Type(text)
		tt.Frame()
	}
	a, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"})
	if err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	typeIn("Message for Automan", "for Clock")

	// Words typed while it ran wait for Continue once it ended.
	fp.stop(id)
	frameUntil(t, ta, tt, "Next message for Automan")
	if v := field("Next message for Automan"); v != "for Clock" {
		t.Errorf("once Open Clock ended, the box holds %q", v)
	}

	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if v := field("Task for Automan"); v != "" {
		t.Errorf("the new conversation's box holds %q", v)
	}
	typeIn("Task for Automan", "a new task")

	ta.pickThread(id, threadRef{Conv: a})
	frameUntil(t, ta, tt, "Next message for Automan")
	if v := field("Next message for Automan"); v != "for Clock" {
		t.Errorf("back on Open Clock, the box holds %q", v)
	}

	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Maps"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Open Maps")
	if v := field("Message for Automan"); v != "" {
		t.Errorf("another conversation's box holds %q", v)
	}
	fp.stop(id)
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Task for Automan")
	if v := field("Task for Automan"); v != "a new task" {
		t.Errorf("the new conversation's box holds %q, not what was typed for it", v)
	}
}

// A new conversation's first message takes pictures from the picker and
// dropped on the box, the skills checked in the Skills menu and the words
// typed: Start sends the pictures as the task's and the skills as the
// conversation's; a file that is no picture says so and is left out.
func TestComposerSendsPicturesAndSkills(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	writeSkill(t, fp, "dinely-signin", "Sign in to Dinely", "Body.\n")
	dir := t.TempDir()
	var paths []string
	for i, name := range []string{"a.png", "b.png", "notes.txt"} {
		data := gradientPNG(t, color.RGBA{R: uint8(40 * i), A: 255}, color.RGBA{B: 200, A: 255})
		if name == "notes.txt" {
			data = []byte("not a picture")
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	ta.openDialog = func(o mygo.OpenDialogOptions) ([]string, error) {
		if !o.Multiple || len(o.Filters) != 1 {
			t.Errorf("picker %+v", o)
		}
		return []string{paths[0], paths[2]}, nil
	}

	frameUntil(t, ta, tt, "Attach")
	press(t, tt, "Attach")
	press(t, tt, "Pictures")
	frameUntil(t, ta, tt, "Picture 1")
	frameUntil(t, ta, tt, `“notes.txt” is not a PNG, JPEG, GIF or WebP picture of 5 MB or less`)
	box, _ := tt.AccessByRole(mg.RoleGroup, "Ask Automan")
	if !tt.DropFiles(mg.Point{X: box.Bounds.X + box.Bounds.W/2, Y: box.Bounds.Y + box.Bounds.H/2}, paths[1]) {
		t.Fatal("the box took no files")
	}
	frameUntil(t, ta, tt, "Picture 2")

	press(t, tt, "Skills")
	frameUntil(t, ta, tt, "Sign in to Dinely")
	checked := func(label string) bool {
		t.Helper()
		b, ok := tt.AccessByRole(mg.RoleCheckBox, label)
		if !ok {
			t.Fatalf("no checkbox %q in %q", label, tt.Texts())
		}
		return b.Checked
	}
	if !checked("dinely-signin") {
		t.Error("a new conversation's skill is not checked")
	}
	g := guides.All()[0]
	if b, ok := tt.AccessByRole(mg.RoleCheckBox, g.App); !ok || !b.Checked || !b.Disabled {
		t.Errorf("built-in %q: %+v", g.App, b)
	}
	tick(t, tt, "dinely-signin")
	if checked("dinely-signin") {
		t.Error("dinely-signin stayed checked")
	}
	press(t, tt, locales.ComposerSkillsAll())
	if !checked("dinely-signin") {
		t.Error("Select all left dinely-signin")
	}
	press(t, tt, locales.ComposerSkillsClear())
	if checked("dinely-signin") || !checked(g.App) {
		t.Error("Clear left dinely-signin or took the built-in")
	}
	press(t, tt, "Skills")

	if err := tt.Click("Task for Automan"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Order lunch")
	tt.Frame()
	press(t, tt, "Start")
	if len(fp.started) != 1 {
		t.Fatalf("started %+v", fp.started)
	}
	st := fp.started[0]
	if st.task != "Order lunch" || st.skills == nil || len(st.skills) != 0 || len(st.extra.Images) != 2 || st.extra.Images[0].MIME != "image/png" || st.extra.Screen {
		t.Errorf("started %q with skills %v, %d pictures, screen %v", st.task, st.skills, len(st.extra.Images), st.extra.Screen)
	}
	if nd := ta.draftOf(newDraft(ta.devices.Peek()[0].Info.ID)); len(nd.pics.Peek()) != 0 || nd.skills.Peek() != nil {
		t.Errorf("the box kept %d pictures and %v", len(nd.pics.Peek()), nd.skills.Peek())
	}
}

// The model menu lists the enabled providers' models, its search keeps
// those whose name, ID or provider matches, and a choice is Ask Automan's
// model, as Settings › Agents sets it.
func TestComposerModelMenu(t *testing.T) {
	ta, _, tt := newAskApp(t, true, true)
	saveTestKey(t, ta, "openai")
	useModel(ta, "openai", "gpt-6.1-sol")
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	frameUntil(t, ta, tt, "Claude Opus 5.5")
	press(t, tt, "Claude Opus 5.5")
	frameUntil(t, ta, tt, "GPT-6.1 Sol")
	typeIn(t, tt, "Search models", "openai")
	frameUntil(t, ta, tt, "gpt-6.1-sol")
	if _, ok := tt.AccessByRole(mg.RoleButton, "Claude Opus 5.5"); !ok {
		t.Errorf("the chip went: %q", tt.Texts())
	}
	if tt.HasText("claude-opus-5-5") {
		t.Errorf("the search kept Anthropic's models: %q", tt.Texts())
	}
	press(t, tt, "GPT-6.1 Sol")
	if ta.settings.Peek().PilotModel != "openai/gpt-6.1-sol" || tt.HasText("Search models") {
		t.Errorf("model %q, %q", ta.settings.Peek().PilotModel, tt.Texts())
	}
	frameUntil(t, ta, tt, "Switched to GPT-6.1 Sol")
}

// A model of the box's menu says whether it reads pictures and reasons,
// and its window; its price is a short request's, not the tier of a long
// one (Haiku 5.5 costs five times as much over 100K tokens in).
func TestComposerModelRow(t *testing.T) {
	clockAt(t, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)) // a Saturday: DeepSeek's off-peak rates
	ta, _, tt := newAskApp(t, true, true)
	saveTestKey(t, ta, "deepseek")
	useModel(ta, "deepseek", "deepseek-v4-pro")
	useModel(ta, providers.Anthropic, "claude-haiku-5-5")
	frameUntil(t, ta, tt, "Claude Haiku 5.5")
	press(t, tt, "Claude Haiku 5.5")
	frameUntil(t, ta, tt, "US$0.1 / US$0.5")
	if !tt.HasText("1M") {
		t.Errorf("no window: %q", tt.Texts())
	}
	typeIn(t, tt, "Search models", "deepseek")
	frameUntil(t, ta, tt, "deepseek-v4-pro")
	typeIn(t, tt, "Search models", "")
	tt.Frame()
	for name, want := range map[string]string{
		"Claude Haiku 5.5": "Cache read US$0.01 · Cache write US$0.125\nReads pictures · Reasoning · 1M context window",
		"deepseek-v4-pro":  "Cache read US$0.022\nReasoning · 1M context window",
	} {
		if got := rowDescription(tt, name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// rowDescription is the description of the button of a name that has one.
func rowDescription(tt *mg.Tester, name string) string {
	for _, x := range tt.AccessAll() {
		if x.Role == mg.RoleButton && x.Name == name && x.Description != "" {
			return x.Description
		}
	}
	return ""
}

// A model the conversation is too long for is refused with why, under the
// box, and the conversation keeps its model.
func TestComposerModelTooLong(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	saveTestKey(t, ta, "openai")
	useModel(ta, "openai", "gpt-6.1-sol")
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	fp.mu.Lock()
	fp.modelErr = operator.ErrTooLong
	fp.mu.Unlock()
	frameUntil(t, ta, tt, "Message for Automan")
	press(t, tt, "Claude Opus 5.5")
	frameUntil(t, ta, tt, "GPT-6.1 Sol")
	press(t, tt, "GPT-6.1 Sol")
	frameUntil(t, ta, tt, locales.ComposerErrModel("GPT-6.1 Sol", locales.ComposerErrTooLong()))
	if s, _ := fp.get(id); s.Config.Model != providers.DefaultModel {
		t.Errorf("the conversation's model is %q", s.Config.Model)
	}
}

func TestTokenCount(t *testing.T) {
	for n, want := range map[int64]string{900: "900", 1000: "1K", 128_000: "128K", 272_000: "272K", 999_400: "999K", 999_500: "1M",
		1_000_000: "1M", 1_048_576: "1M", 1_500_000: "1.5M"} {
		if got := tokenCount(n); got != want {
			t.Errorf("tokenCount(%d) = %q, want %q", n, got, want)
		}
	}
}

// A conversation that goes on takes words, quotes, pictures, the screen
// and a change of its skills, but no Schedule. Its model is its own: a model
// chosen there is the conversation's, shown in its thread, and Ask
// Automan's stays.
func TestComposerInAConversation(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	saveTestKey(t, ta, "openai")
	useModel(ta, "openai", "gpt-6.1-sol")
	useModel(ta, providers.Anthropic, providers.DefaultModel)
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	for i, field := range []string{"Message for Automan", "Next message for Automan"} {
		frameUntil(t, ta, tt, field)
		if b, ok := tt.AccessByRole(mg.RoleButton, "Attach"); !ok || b.Disabled {
			t.Errorf("%s: Attach %+v", field, b)
		}
		if b, ok := tt.AccessByRole(mg.RoleButton, "Skills"); !ok || b.Disabled {
			t.Errorf("%s: Skills %+v", field, b)
		}
		if tt.HasText(locales.SchedButton()) {
			t.Errorf("%s: Schedule… shows", field)
		}
		from, to := "Claude Opus 5.5", "GPT-6.1 Sol"
		if i == 1 {
			from, to = to, from
		}
		press(t, tt, from)
		frameUntil(t, ta, tt, to)
		press(t, tt, to)
		frameUntil(t, ta, tt, locales.ThreadModelSwitched(to))
		if s, _ := fp.get(id); s.Config.Model != []string{"gpt-6.1-sol", providers.DefaultModel}[i] {
			t.Errorf("%s: the conversation's model is %q", field, s.Config.Model)
		}
		if _, ok := tt.AccessByRole(mg.RoleButton, to); !ok || ta.settings.Peek().PilotModel != providers.Anthropic+"/"+providers.DefaultModel {
			t.Errorf("%s: chip %q, Ask Automan's model %q", field, tt.Texts(), ta.settings.Peek().PilotModel)
		}
		fp.stop(id)
	}
}

// A message to a conversation that runs, and the next after it ended,
// take a picture and the current screen: Steer and Continue get them, with
// the default words when the box has none. Stop gives the waiting one back
// to the box with both.
func TestComposerAttachOnFollowUps(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	path := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(path, gradientPNG(t, color.RGBA{R: 40, A: 255}, color.RGBA{B: 200, A: 255}), 0o600); err != nil {
		t.Fatal(err)
	}
	ta.openDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{path}, nil }
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock"}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	press(t, tt, "Attach")
	press(t, tt, locales.ComposerPictures())
	frameUntil(t, ta, tt, "Picture 1")
	press(t, tt, "Attach")
	press(t, tt, locales.ComposerScreen())
	press(t, tt, locales.AskSend())
	frameUntil(t, ta, tt, locales.AskQueueTakeAll())
	s, _ := fp.get(id)
	if len(fp.extras) != 1 || len(fp.extras[0].Images) != 1 || !fp.extras[0].Screen || len(s.Steering) != 1 || s.Steering[0].Text != locales.AskScreenDefault() {
		t.Fatalf("steered with %+v, steering %+v", fp.extras, s.Steering)
	}
	if dr := ta.draftOf(s.ID); len(dr.pics.Peek()) != 0 || dr.screen.Peek() {
		t.Errorf("the box kept %d pictures, screen %v", len(dr.pics.Peek()), dr.screen.Peek())
	}

	fp.stop(id)
	frameUntil(t, ta, tt, "Next message for Automan")
	dr := ta.draftOf(s.ID)
	ta.waitFor(t, "the message back in the box", func() bool { tt.Frame(); return dr.screen.Peek() && len(dr.pics.Peek()) == 1 })
	if dr.text.Peek() != locales.AskScreenDefault() {
		t.Errorf("the box holds %q", dr.text.Peek())
	}
	dr.sent()
	tt.Frame()
	press(t, tt, "Attach")
	press(t, tt, locales.ComposerScreen())
	typeIn(t, tt, "Next message for Automan", "And now?")
	press(t, tt, locales.AskContinue())
	if len(fp.extras) != 2 || !fp.extras[1].Screen || len(fp.extras[1].Images) != 0 || fp.cont[0] != "And now?" {
		t.Errorf("continued %q with %+v", fp.cont, fp.extras)
	}
}

// The Skills menu of a conversation that goes on shows its skills, and a
// change there becomes the conversation's.
func TestComposerSkillsOfAConversation(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	writeSkill(t, fp, "dinely-signin", "Sign in to Dinely", "Body.\n")
	writeSkill(t, fp, "weather-tips", "Weather tips", "Body.\n")
	if _, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Open Clock", Skills: []string{"weather-tips"}}); err != nil {
		t.Fatal(err)
	}
	frameUntil(t, ta, tt, "Message for Automan")
	press(t, tt, "Skills")
	frameUntil(t, ta, tt, "Sign in to Dinely")
	for name, want := range map[string]bool{"dinely-signin": false, "weather-tips": true} {
		if b, ok := tt.AccessByRole(mg.RoleCheckBox, name); !ok || b.Checked != want {
			t.Errorf("%s: %+v", name, b)
		}
	}
	tick(t, tt, "dinely-signin")
	ta.waitFor(t, "the conversation's skills", func() bool {
		s, _ := fp.get(id)
		return len(s.Skills) == 2
	})
	if s, _ := fp.get(id); s.Skills[0] != "weather-tips" || s.Skills[1] != "dinely-signin" {
		t.Errorf("the conversation's skills are %v", s.Skills)
	}
}

// A cost under half a cent reads as less than a cent, never as nothing.
func TestDollars(t *testing.T) {
	for v, want := range map[float64]string{
		0:      locales.AskDollars("0.00"),
		0.004:  "<" + locales.AskDollars("0.01"),
		0.005:  locales.AskDollars("0.01"),
		0.18:   locales.AskDollars("0.18"),
		12.345: locales.AskDollars("12.35"),
	} {
		if got := dollars(v); got != want {
			t.Errorf("dollars(%v) = %q, want %q", v, got, want)
		}
	}
}

// writeFiler keeps filer, an agent on a phone with the file tools.
func writeFiler(t *testing.T, fp *fakePilot) {
	t.Helper()
	err := fp.defs.Write("", operator.Definition{Name: "filer", Description: "Files", Extensions: append(slices.Clone(opExtensions), "files"),
		Body: "Do the task.\n"})
	if err != nil {
		t.Fatal(err)
	}
}

// A phone's box attaches files and long pasted text when the agent of its
// conversation takes them, as All phones' does, and not otherwise.
func TestComposerAttachesFilesWhereTheAgentTakesThem(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	writeFiler(t, fp)
	writeDef(t, fp, "careful", "Careful")
	file := filepath.Join(t.TempDir(), "stores.csv")
	if err := os.WriteFile(file, []byte("Store\nNorth\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	drop := func() {
		t.Helper()
		box, ok := tt.AccessByRole(mg.RoleGroup, locales.AskTitle())
		if !ok {
			t.Fatalf("no box: %q", tt.Texts())
		}
		tt.DropFiles(mg.Point{X: box.Bounds.X + 20, Y: box.Bounds.Y + 20}, file)
	}

	ta.newThread(ta.devices.Peek()[0].Info.ID)
	ta.settings.Update(func(s *Settings) { s.PilotAgent = "careful" })
	rereadDefs(ta, tt)
	frameUntil(t, ta, tt, locales.ComposerAttach())
	drop()
	frameUntil(t, ta, tt, `“stores.csv” is not a PNG, JPEG, GIF or WebP picture of 5 MB or less`)
	press(t, tt, locales.ComposerAttach())
	if tt.HasText(locales.ComposerFiles()) {
		t.Error("the Attach menu offers files to an agent without them")
	}
	press(t, tt, locales.ComposerAttach())

	ta.settings.Update(func(s *Settings) { s.PilotAgent = "filer" })
	tt.Frame()
	drop()
	frameUntil(t, ta, tt, locales.ComposerRemove("stores.csv"))
	press(t, tt, locales.ComposerAttach())
	frameUntil(t, ta, tt, locales.ComposerFiles())
	press(t, tt, locales.ComposerAttach())
	typeIn(t, tt, locales.AskField(), "Check these stores")
	tt.SetClipboard(strings.Repeat("x", operator.MaxPastedChars+1))
	tt.Command("paste")
	tt.Frame()
	frameUntil(t, ta, tt, locales.ComposerPasted(operator.MaxPastedChars+1))
	press(t, tt, locales.AskStart())
	if len(fp.started) != 1 {
		t.Fatalf("started %+v", fp.started)
	}
	s := fp.started[0]
	if s.device != ta.devices.Peek()[0].Info.ID || s.cfg.Agent != "filer" || s.task != "Check these stores" || !slices.Equal(s.extra.Files, []string{file}) ||
		len(s.extra.Pasted) != 1 || len(s.extra.Phones) != 0 {
		t.Errorf("started %+v", s)
	}
}

// gradientPNG is a picture of a gradient from one color to another, as a
// person's photo stands in for in the screenshots.
func gradientPNG(t *testing.T, from, to color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			f := float64(x+y) / 238
			mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-f) + float64(b)*f) }
			img.SetRGBA(x, y, color.RGBA{mix(from.R, to.R), mix(from.G, to.G), mix(from.B, to.B), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The tray over the box lists the queued messages with when Automan reads
// them: Edit takes one back into the box, Withdraw drops another, and the
// rest stay queued.
func TestComposerQueueTray(t *testing.T) {
	ta, fp, tt := newAskApp(t, true, true)
	id := ta.devices.Peek()[0].Info.ID
	conv, err := fp.Start(ta.pilotConfig(), operator.Request{Device: id, Task: "Find coffee"})
	if err != nil {
		t.Fatal(err)
	}
	fp.Steer(conv, "Not fertilizer, coffee", nil, operator.Extra{})
	fp.FollowUp(conv, "Then note the prices", nil, operator.Extra{})
	fp.FollowUp(conv, "And the ratings", nil, operator.Extra{})
	ta.pilotChanged()
	frameUntil(t, ta, tt, locales.AskQueuedCount(3))
	for _, want := range []string{locales.AskQueueNext(), locales.AskQueueWhenDone(), "Not fertilizer, coffee", "Then note the prices"} {
		if !tt.HasText(want) {
			t.Errorf("tray missing %q: %q", want, tt.Texts())
		}
	}
	press(t, tt, locales.AskQueueEdit())
	frameUntil(t, ta, tt, locales.AskQueuedCount(2))
	if got := ta.draftOf(conv).text.Peek(); got != "Not fertilizer, coffee" {
		t.Errorf("the box holds %q", got)
	}
	press(t, tt, locales.AskQueueWithdraw())
	frameUntil(t, ta, tt, locales.AskQueuedCount(1))
	s, _ := fp.get(id)
	if len(s.Steering) != 0 || len(s.FollowUp) != 1 || s.FollowUp[0].Text != "And the ratings" {
		t.Errorf("left queued: %+v %+v", s.Steering, s.FollowUp)
	}
}
