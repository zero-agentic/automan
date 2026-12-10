package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/harness/runtime"
	"github.com/zero-agentic/automan/internal/operator"
)

// The assistant's box starts a conversation without a phone, with what it is
// about: the phones selected, a file dropped on it, and text pasted past
// the words' limit as a file; the panel then shows the conversation.
func TestAssistantStartsAConversation(t *testing.T) {
	ta, fp := assistantApp(t)
	tt := mg.NewTester(ta.view, 1440, 900)
	sel := []string{"pixel-8a", "iphone-16e"}
	ta.grid.sel = sel
	settle(ta, tt)
	mustHave(t, tt, locales.WallSelected(2), locales.AssistantEmpty())
	file := filepath.Join(t.TempDir(), "stores.csv")
	if err := os.WriteFile(file, []byte("Store\nNorth\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	box, ok := tt.AccessByRole(mg.RoleGroup, locales.AskTitle())
	if !ok {
		t.Fatalf("no box: %q", tt.Texts())
	}
	tt.DropFiles(box.Bounds.X+20, box.Bounds.Y+20, file)
	frameUntil(t, ta, tt, "stores.csv")
	typeIn(t, tt, locales.AskSteerField(), "Check these stores")
	tt.SetClipboard(strings.Repeat("x", operator.MaxPastedChars+1))
	tt.Command("paste")
	tt.Frame()
	mustHave(t, tt, locales.AssistantPasted(operator.MaxPastedChars+1))
	press(t, tt, locales.SendSend())
	if len(fp.started) != 1 {
		t.Fatalf("started %+v", fp.started)
	}
	s := fp.started[0]
	if s.device != "" || s.cfg.Agent != assistantAgent || s.task != "Check these stores" || !slices.Equal(s.extra.Phones, sel) ||
		!slices.Equal(s.extra.Files, []string{file}) || len(s.extra.Pasted) != 1 {
		t.Errorf("started %+v", s)
	}
	tt.Frame()
	if ref := ta.assistantRef(); ref.Conv == "" || hasText(tt, "stores.csv ") || ta.draftOf(newDraft(allPhones)).text != "" {
		t.Errorf("the panel after Send: %+v, %q", ref, tt.Texts())
	}
	mustHave(t, tt, "Check these stores")

	// New empties the panel; the history opens the conversation again.
	press(t, tt, locales.ThreadNew())
	if ta.assistantRef().Conv != "" {
		t.Error("New shows the conversation")
	}
	press(t, tt, locales.AssistantHistory())
	press(t, tt, "Check these stores")
	if ta.assistantRef().Conv == "" {
		t.Error("the history did not open it")
	}
}

// A conversation of the assistant's shows its plan card, whose Start confirms
// the batch task, Edit opens Send task's form, which replaces it, and
// Discard stops it; its task card opens the task in its phone's thread.
func TestAssistantCards(t *testing.T) {
	ta, fp := assistantApp(t)
	tt := mg.NewTester(ta.view, 1440, 900)
	w := assistantShotWords["en"]
	assistantDemo(fp, ta.pilotConfig(), w, []string{"pixel-8a", "iphone-16e"})
	refreshJobs(ta, tt)
	ta.setNeeds(nil)
	tt.Frame()
	mustHave(t, tt, w.title, w.reply, "Pixel 8a", w.running)
	press(t, tt, locales.AskStart())
	settle(ta, tt)
	if got := strings.Join(fp.jobCalls, ","); got != "confirm jd1" {
		t.Fatalf("calls %q", got)
	}
	refreshJobs(ta, tt)
	if !hasText(tt, locales.JobsStateRunning()) {
		t.Errorf("no job card once started: %q", tt.Texts())
	}

	fp.setJob("jd1", func(j *operator.Job) { j.State = operator.JobProposed })
	refreshJobs(ta, tt)
	press(t, tt, locales.SettingsEdit())
	if !ta.compose.page || ta.compose.replaces != "jd1" || ta.compose.text != w.instruction {
		t.Fatalf("Edit: page %v, replaces %q, text %q", ta.compose.page, ta.compose.replaces, ta.compose.text)
	}
	ta.compose.page = false
	ta.selectPhone(allPhones)
	tt.Frame()
	press(t, tt, locales.JobsDiscard())
	settle(ta, tt)
	if !slices.Contains(fp.jobCalls, "stop jd1") {
		t.Errorf("Discard: %q", fp.jobCalls)
	}

	press(t, tt, locales.AssistantTaskOn("Pixel 8a"))
	if ta.sel != "pixel-8a" || ta.threadRefOf("pixel-8a").Conv != "ct1" {
		t.Errorf("the task card shows %q, thread %+v", ta.sel, ta.threadRefOf("pixel-8a"))
	}
}

// A running conversation of the assistant's has Stop, and the box takes
// messages for it; without a model the box is the setup card.
func TestAssistantRunsAndStops(t *testing.T) {
	ta, fp := assistantApp(t)
	tt := mg.NewTester(ta.view, 1440, 900)
	cfg := ta.pilotConfig()
	cfg.Agent = assistantAgent
	if _, err := fp.Start(cfg, operator.Request{Task: "Tidy the stores list"}); err != nil {
		t.Fatal(err)
	}
	settle(ta, tt)
	ta.setNeeds(nil)
	tt.Frame()
	typeIn(t, tt, locales.AskSteerField(), "Keep the phone numbers")
	press(t, tt, locales.AskSend())
	fp.mu.Lock()
	queued := len(fp.status[""].Steering)
	fp.mu.Unlock()
	if queued != 1 {
		t.Errorf("%d queued", queued)
	}
	press(t, tt, locales.TasksStop())
	if !slices.Contains(fp.stops(), "") {
		t.Errorf("Stop: %v", fp.stops())
	}
	tt.Frame()
	if s, _ := fp.Conversation(ta.assistantRef().Conv); s.End != runtime.Stopped {
		t.Errorf("after Stop: %+v", s)
	}

	ta.settings.PilotModel = ""
	tt.Frame()
	mustHave(t, tt, locales.AskSetupModel())
}
