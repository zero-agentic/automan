package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
	"github.com/zero-agentic/automan/internal/driver"
)

// TestFeedbackDiagnosticsSayWhyCompanionFailed: when the companion's
// service did not come on, the diagnostics carry what the phone showed, in
// English, while the card says it in the app's language (issue #56: the
// line about it in automan.log had scrolled out of the last lines).
func TestFeedbackDiagnosticsSayWhyCompanionFailed(t *testing.T) {
	inLanguage(t, "zh-Hans")
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "Pixel 9", func() bool { return ta.device("pixel-9") != nil })
	const detail = "no answer within 10s; Android is still binding it; its app is not running"
	ta.api.SetInstallError("pixel-9", fmt.Errorf("android: %w", &driver.CompanionStartError{Detail: detail}))
	ta.installCompanion(*ta.device("pixel-9"))
	ta.waitFor(t, "the install", func() bool { return ta.phone.comp.installing.Peek()["pixel-9"].IsZero() })
	lines := strings.Join(ta.diagnosticLines(), "\n")
	if !strings.Contains(lines, "Companion on pixel-9: ") || !strings.Contains(lines, detail) {
		t.Errorf("the diagnostics do not say why: %q", lines)
	}
	// Turning it on again starts afresh.
	ta.api.SetInstallError("pixel-9", nil)
	ta.installCompanion(*ta.device("pixel-9"))
	ta.waitFor(t, "the install", func() bool { return ta.phone.comp.installing.Peek()["pixel-9"].IsZero() })
	if lines := strings.Join(ta.diagnosticLines(), "\n"); strings.Contains(lines, "Companion on") {
		t.Errorf("an old failure stays: %q", lines)
	}
}
