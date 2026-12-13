package ui

import (
	"strings"
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/gateway"
)

// TestQuotedStepElsewhere: the quotes of TestQuotedStep in Activity and in
// Watch replay.
func TestQuotedStepElsewhere(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	const q1, q2 = "Battery at 82%, charging.", "Low Power Mode is off."
	tv := quotedTask(q1, q2)
	tv.ID = "quoted-task"
	ta.page.Set(pageActivity)
	tt := newTester(t, ta.view, 1280, 900)
	frameUntil(t, ta, tt, "Activity")
	// Replace history with our quoted task once Activity has loaded.
	ta.waitFor(t, "Activity loaded", func() bool { tt.Frame(); return len(ta.history.Peek()) > 0 })
	ta.history.Set([]gateway.TaskView{tv})
	tt.Frame()
	press(t, tt, tv.Title)
	frameUntil(t, ta, tt, "You said: “Is that enough?”")
	quoteAbove(t, tt, q1, "You said: “Is that enough?”")
	quoteAbove(t, tt, q2, "You quoted Automan's reply")
	if n := strings.Count(strings.Join(tt.Texts(), "\n"), "Quoted from Automan's reply: "+q1); n != 2 {
		t.Errorf("%q quoted %d times, want 2: %q", q1, n, tt.Texts())
	}
	frameUntil(t, ta, tt, locales.ReplayWatch())
	press(t, tt, locales.ReplayWatch())
	frameUntil(t, ta, tt, locales.ReplayNext())
	press(t, tt, locales.ReplayNext())
	frameUntil(t, ta, tt, "You said: “Is that enough?”")
	quoteAbove(t, tt, q1, "You said: “Is that enough?”")
}
