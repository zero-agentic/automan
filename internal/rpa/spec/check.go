// Checks: declarative L1 and L2 assertions on a phone's state.

package spec

import (
	"slices"
	"time"
)

// CheckKind identifies a deterministic (L1) or visual (L2) assertion.
type CheckKind string

const (
	CheckAppForeground   CheckKind = "app_foreground"
	CheckAppInstalled    CheckKind = "app_installed"
	CheckAppNotInstalled CheckKind = "app_not_installed"
	CheckTextShown       CheckKind = "text_shown"
	CheckTextNotShown    CheckKind = "text_not_shown"
	CheckSwitchOn        CheckKind = "switch_on"
	CheckSwitchOff       CheckKind = "switch_off"
	CheckTransportUSB    CheckKind = "transport_usb"
	CheckVisualAssert    CheckKind = "visual_assert"
)

// Check is a declarative assertion evaluated by the RPA engine.
type Check struct {
	Kind    CheckKind     `yaml:"kind" json:"kind"`
	App     string        `yaml:"app,omitempty" json:"app,omitempty"`
	Text    string        `yaml:"text,omitempty" json:"text,omitempty"`
	Any     []string      `yaml:"any,omitempty" json:"any,omitempty"`
	Role    string        `yaml:"role,omitempty" json:"role,omitempty"`
	Prompt  string        `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	Timeout time.Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Capture bool          `yaml:"capture,omitempty" json:"capture,omitempty"`
}

// Clone returns a deep copy of c.
func (c Check) Clone() Check {
	c.Any = slices.Clone(c.Any)
	return c
}
