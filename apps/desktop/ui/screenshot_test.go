package ui

import (
	"testing"
	"time"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// TestPanelScreenshots renders the approval panel in light and dark into
// $AUTOMAN_SCREENSHOTS, for the notes. It has no video, so a tester draws
// it as the window would.
func TestPanelScreenshots(t *testing.T) {
	shot := shotWriter(t)
	ta := newTestAppTimeout(t, fakeapi.ThreePhones, 45*time.Second)
	ta.waitFor(t, "two approvals", func() bool { return len(panelNeeds(ta.needs.Peek())) == 2 })
	for _, dark := range []bool{false, true} {
		tt := newTester(t, ta.panelView, panelW, 700)
		tt.SetScale(2)
		tt.SetDark(dark)
		settle(tt)
		name := "approval-panel-light.png"
		if dark {
			name = "approval-panel-dark.png"
		}
		shot(tt, name)
	}
}
