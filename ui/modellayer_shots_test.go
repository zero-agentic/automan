package ui

import (
	"os"
	"testing"
)

// TestModelScreenshots writes the box's model menu, in each language and
// theme, to the folder AUTOMAN_SCREENSHOTS names: thread-<state>-<theme>-<lang>.png.
func TestModelScreenshots(t *testing.T) {
	dir := os.Getenv("AUTOMAN_SCREENSHOTS")
	if dir == "" {
		t.Skip("set AUTOMAN_SCREENSHOTS to a folder to write the screenshots")
	}
	for _, lang := range testLanguages() {
		inLanguage(t, lang)
		ps := panelShooter{t: t, dir: dir, lang: lang}
		ta, _, id := panelApp(t)
		ta.newThread(id)
		threeProviders(t, ta)
		ta.ask.model = true
		ps.take(ta, "models", false, false)
		ta.ask.model = false
	}
}
