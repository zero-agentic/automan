package companion

import (
	"context"
	"time"
)

// OverlayDisplay is the display Android simulates for the app.
type OverlayDisplay struct {
	// Available says the app may open one: Android 16, the permission and
	// the person's switch.
	Available bool `json:"available"`
	// Busy says the person uses "Simulate secondary displays" themselves,
	// so the app may not open one.
	Busy bool `json:"busy"`
	// ID is the display's id; 0 when none is open.
	ID int `json:"display"`
	// Trusted and Private are the display's flags as Android reports
	// them. A display from own_content_only is trusted and not private,
	// which lets the app start activities there and its accessibility
	// service read and touch it.
	Trusted bool `json:"trusted"`
	Private bool `json:"private"`
}

// overlayWait bounds opening and closing the display: the app waits up to
// 5 s for Android to add it, and up to 3 s for Android to remove it.
const overlayWait = 15 * time.Second

// OpenOverlayDisplay asks the app for an overlay display of w×h pixels at
// dpi that hosts its own tasks, or the one it opened before. Android shows
// it in a floating window of its own. The error has code unsupported
// (driver.ErrUnsupported) without the permission, before Android 16 or
// with the person's switch off, and busy when the person uses "Simulate
// secondary displays" themselves.
func (c *Client) OpenOverlayDisplay(ctx context.Context, w, h, dpi int) (*OverlayDisplay, error) {
	var d OverlayDisplay
	params := map[string]any{"op": "open", "width": w, "height": h, "density_dpi": dpi}
	if err := c.callFor(ctx, overlayWait, "overlay_display", params, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

// OverlayDisplayState reports whether the app may open an overlay display
// and the one it has open, if any.
func (c *Client) OverlayDisplayState(ctx context.Context) (*OverlayDisplay, error) {
	var d OverlayDisplay
	if err := c.call(ctx, "overlay_display", map[string]any{"op": "state"}, &d, true); err != nil {
		return nil, err
	}
	return &d, nil
}

// CloseOverlayDisplay removes the overlay display the app opened while it
// is display, or whichever it opened for 0, and returns once Android
// removed it: Android moves the apps on it under the ones on the main
// display. It leaves the setting alone when the person changed it since.
func (c *Client) CloseOverlayDisplay(ctx context.Context, display int) error {
	params := map[string]any{"op": "close"}
	if display != 0 {
		params["display"] = display
	}
	return c.callFor(ctx, overlayWait, "overlay_display", params, nil)
}

// LandedUnknown is Launch's display when the app showed no window within
// the app's wait.
const LandedUnknown = -1

// Launch starts an app's launcher activity on a display: 0 is the main
// one; others need a display Android lets ordinary apps start activities
// on (trusted and public, such as the overlay display). On another
// display it returns the display the app's window shows on within 2 s, 0
// for an app that refused that display, or LandedUnknown. Builds that run
// tasks on the phone only. Retried on a dead connection only on the main
// display, as Call is.
func (c *Client) Launch(ctx context.Context, pkg string, display int) (landed int, err error) {
	params := map[string]any{"package": pkg}
	if display != 0 {
		params["display"] = display
	}
	r := struct {
		Display *int `json:"display"`
	}{}
	if err := c.call(ctx, "launch", params, &r, display == 0); err != nil {
		return LandedUnknown, err
	}
	switch {
	case display == 0:
		return 0, nil
	case r.Display == nil:
		return LandedUnknown, nil
	}
	return *r.Display, nil
}
