package ui

import (
	"testing"

	"github.com/zero-agentic/automan/apps/desktop/ui/fakeapi"
)

// TestSidebarVibrancy: where the window shows its material, the sidebar
// leaves it to show through and the page stays opaque; where it shows
// none, the sidebar is the wings' gray.
func TestSidebarVibrancy(t *testing.T) {
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.sync()
	tt := newTester(t, ta.view, 1280, 820)
	for _, shows := range []bool{true, false} {
		tt.SetVibrancy(shows)
		settle(tt)
		img := tt.Image()
		scale := img.Bounds().Dx() / 1280
		alpha := func(x, y int) uint8 { return img.RGBAAt(x*scale, y*scale).A }
		// Below the sidebar's rows, above Activity; in the page.
		side, page := alpha(sidebarWidth/2, 600), alpha(sidebarWidth+20, 600)
		if shows && side != 0 {
			t.Errorf("with the material, the sidebar draws a background (alpha %d)", side)
		}
		if !shows && side != 255 {
			t.Errorf("without the material, the sidebar is not opaque (alpha %d)", side)
		}
		if page != 255 {
			t.Errorf("material %v: the page is not opaque (alpha %d)", shows, page)
		}
	}
}
