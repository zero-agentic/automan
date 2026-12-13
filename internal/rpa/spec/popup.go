// Popups and preflight: guards against unexpected screens and dirty phones.

package spec

// Popup actions: how a matched popup rule is handled.
const (
	PopupTapLabel = "tap_label"
	PopupHandoff  = "handoff"
	PopupFailFast = "fail_fast"
)

// Popup guards against expected or dangerous popups during step execution.
type Popup struct {
	Name   string `yaml:"name" json:"name"`
	When   Check  `yaml:"when" json:"when"`
	Action string `yaml:"action" json:"action"` // tap_label | handoff | fail_fast
	Target string `yaml:"target,omitempty" json:"target,omitempty"`
	Reason string `yaml:"reason,omitempty" json:"reason,omitempty"`
}

// Preflight dirty actions: what happens when preflight checks fail.
const (
	PreflightFail        = "fail"
	PreflightRunTeardown = "run_teardown"
)

// Preflight verifies the device starts from a clean baseline.
type Preflight struct {
	Checks  []Check `yaml:"checks" json:"checks"`
	OnDirty string  `yaml:"on_dirty,omitempty" json:"on_dirty,omitempty"` // fail | run_teardown
}
