// The engine's bridge to a phone: what it observes and what it runs.

package engine

import (
	"context"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/screen"
)

// Runtime is the execution bridge between Engine and a real or fake phone.
type Runtime interface {
	DeviceState
	SetStagePolicy(stage *policy.StageOverride) error
	RunAction(ctx context.Context, tool string, args map[string]any) (ActionResult, error)
	RunBatch(ctx context.Context, ops []spec.Op) (BatchResult, error)
	RunAgent(ctx context.Context, step spec.Step, guard spec.Guard, fallbackNote string) (AgentResult, error)
	RunHandoff(ctx context.Context, message string) (HandoffResult, error)
	// WaitUnlock returns once the phone is unlocked: at once when it is,
	// else when it is unlocked on it, from the computer or by the run's
	// mode; or with an error when ctx ends or the run may wait no longer.
	WaitUnlock(ctx context.Context) error
	OnEvent(Event)
	// ReachedPhone reports whether a step has acted on the phone yet: a
	// session to it was established. A cancelled run that did not skips
	// teardown.
	ReachedPhone() bool
}

// DeviceState provides read-only deterministic observation of a phone for
// preflight checks, step prechecks, post-step verification, and popup guards.
type DeviceState interface {
	ObserveScreen(ctx context.Context) (*screen.Screen, error)
	InstalledApps(ctx context.Context) ([]App, error)
	Transport() string // "usb" | "wifi" | ""
}

// App is an app installed on a phone, as app_installed checks read it.
type App struct {
	ID      string   // package name or bundle id
	Name    string   // display name
	Aliases []string // other names the phone shows for it
}

// VisualVerifier evaluates an L2 visual_assert check independently of the
// executing agent's conversation context.
type VisualVerifier func(ctx context.Context, prompt string, scr *screen.Screen) (pass bool, confidence string, detail string, err error)
