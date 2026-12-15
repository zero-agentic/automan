package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/cmd/automan/locales"
	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// TestConnectionScreenshot writes Settings › Phones with the iPhone's
// connection choice, in each of the client's languages, into
// $AUTOMAN_SCREENSHOTS.
func TestConnectionScreenshot(t *testing.T) {
	write := shotWriter(t)
	for _, lang := range testLanguages() {
		ta := newTestApp(t, fakeapi.ThreePhones)
		ta.sync()
		ta.openPhoneSettings("iphone-17", tabConnection)
		tt := shotTester(t, ta, lang, false, 1280, 1500)
		waitText(t, ta, tt, "the iPhone's connections", locales.ConnectionTitle())
		write(tt, "connection-"+lang+".png")
	}
}
