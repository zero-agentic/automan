// Results of a run: error classes, outcomes, step reports, and live events.

package engine

import (
	"context"
	"errors"
	"time"

	"github.com/zero-agentic/automan/internal/rpa/spec"
)

// ErrorClass classifies step failures (inspired by UiPath REFramework):
//   - ErrSystem: transient phone/network/model fault -> eligible for step retry.
//   - ErrBusiness: deterministic mismatch / verification failure / app logic error -> no blind retry, enter teardown.
//   - ErrPolicy: blocked by policy / fail_fast popup -> fail-fast into teardown.
//   - ErrStopped: person pressed Stop All -> abort without running teardown (device marked dirty if mid-run).
//   - ErrLocked: the phone is locked and nothing ran -> the step waits for it to unlock and goes on.
type ErrorClass string

const (
	ErrNone     ErrorClass = ""
	ErrSystem   ErrorClass = "system"
	ErrBusiness ErrorClass = "business"
	ErrPolicy   ErrorClass = "policy"
	ErrStopped  ErrorClass = "stopped"
	ErrLocked   ErrorClass = "locked"
)

// Outcome is the final status of a flow run.
type Outcome string

const (
	OutcomeDone        Outcome = "done"
	OutcomeFailed      Outcome = "failed"
	OutcomeStopped     Outcome = "stopped"
	OutcomeCancelled   Outcome = "cancelled"
	OutcomeQuarantined Outcome = "quarantined"
)

// ErrCancelled, as the cause of Run's context (context.WithCancelCause),
// cancels a run instead of stopping it: its steps end as stopped, and its
// teardown still runs once any step has run. Any other cancel is a Stop,
// which skips teardown.
var ErrCancelled = errors.New("engine: run cancelled")

// cancelled reports whether ctx ended with ErrCancelled.
func cancelled(ctx context.Context) bool { return errors.Is(context.Cause(ctx), ErrCancelled) }

// StepStatus is the result of a single step execution.
type StepStatus string

const (
	StepPassed  StepStatus = "passed"
	StepSkipped StepStatus = "skipped"
	StepFailed  StepStatus = "failed"
	StepStopped StepStatus = "stopped"
)

// ActionResult is the outcome of a deterministic action step.
type ActionResult struct {
	OK         bool
	Status     string
	ErrorClass ErrorClass
	Message    string
}

// BatchStatus is how a phone_batch step ended.
type BatchStatus string

const (
	BatchDone     BatchStatus = "done"
	BatchMismatch BatchStatus = "mismatch" // an op did not match the screen: on_batch_mismatch applies
	BatchFailed   BatchStatus = "failed"
)

// BatchResult is the outcome of a deterministic phone_batch step.
type BatchResult struct {
	Status BatchStatus
	Class  ErrorClass
	// StoppedAt is the index of the op the batch stopped at, -1 when done.
	StoppedAt int
	Message   string
}

// AgentResult is the outcome of a bounded operator sub-run.
type AgentResult struct {
	OK         bool
	ErrorClass ErrorClass
	Summary    string
	Steps      int
	Tokens     int64
	Cost       float64
	Outputs    map[string]string
}

// HandoffResult is the outcome of a human handoff step.
type HandoffResult struct {
	OK         bool
	ErrorClass ErrorClass
	Note       string
}

// Event reports live flow state transitions to callers/UI.
type Event struct {
	Phase   string // "preflight" | "step" | "verify" | "teardown" | "popup" | "done"
	StageID string
	Title   string
	Status  string
	Detail  string
}

// StepReport records what happened in one flow step (main or teardown).
type StepReport struct {
	ID         string        `json:"id"`
	Title      string        `json:"title,omitempty"`
	Kind       spec.Kind     `json:"kind"`
	Status     StepStatus    `json:"status"`
	Attempts   int           `json:"attempts"`
	Fallback   bool          `json:"fallback,omitempty"` // true when batch fell back to bounded agent
	ErrorClass ErrorClass    `json:"error_class,omitempty"`
	Detail     string        `json:"detail,omitempty"`
	Checks     []CheckResult `json:"checks,omitempty"`
	Duration   time.Duration `json:"duration,omitempty"`
	// LockWait is how long of Duration the step waited for the phone to
	// be unlocked, and AISteps how many steps its AI took.
	LockWait time.Duration `json:"lock_wait,omitempty"`
	AISteps  int           `json:"ai_steps,omitempty"`
}

// Result is the complete, structured report of executing a flows.
type Result struct {
	FlowID          string        `json:"flow_id,omitempty"`
	FlowName        string        `json:"flow_name,omitempty"`
	Outcome         Outcome       `json:"outcome"`
	MainOutcome     Outcome       `json:"main_outcome"`
	ErrorClass      ErrorClass    `json:"error_class,omitempty"`
	Summary         string        `json:"summary,omitempty"`
	PreflightChecks []CheckResult `json:"preflight_checks,omitempty"`
	// PreflightLockWait is how long the checks before the steps waited for
	// the phone to be unlocked.
	PreflightLockWait time.Duration     `json:"preflight_lock_wait,omitempty"`
	Steps             []StepReport      `json:"steps,omitempty"`
	TeardownRan       bool              `json:"teardown_ran,omitempty"`
	TeardownPassed    bool              `json:"teardown_passed,omitempty"`
	TeardownSteps     []StepReport      `json:"teardown_steps,omitempty"`
	QuarantineReason  string            `json:"quarantine_reason,omitempty"`
	Outputs           map[string]string `json:"outputs,omitempty"`
	TotalSteps        int               `json:"total_steps,omitempty"`
	TotalTokens       int64             `json:"total_tokens,omitempty"`
	TotalCost         float64           `json:"total_cost,omitempty"`
}

func classifyErr(ctx context.Context, err error) ErrorClass {
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return ErrStopped
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrSystem
	}
	return ErrSystem
}
