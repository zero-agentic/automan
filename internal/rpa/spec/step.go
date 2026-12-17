// Steps of a flow: their kinds, payloads, and failure policies.

package spec

import (
	"slices"
	"strings"
	"time"
)

// Kind identifies how a step executes.
type Kind string

const (
	KindAction  Kind = "action"  // deterministic gateway call (zero LLM)
	KindBatch   Kind = "batch"   // deterministic phone_batch UI macro (zero LLM)
	KindAgent   Kind = "agent"   // bounded operator sub-run under StagePolicy
	KindHandoff Kind = "handoff" // explicit human handoff
)

// Mismatch policies for batch steps.
const (
	MismatchAgentFallback = "agent_fallback"
	MismatchFail          = "fail"
	MismatchHandoff       = "handoff"
)

// Failure policies for steps.
const (
	OnFailureTeardown = "teardown"
	OnFailureHandoff  = "handoff"
	OnFailureContinue = "continue"
)

// Step is one ordered phase in a flow's main steps or teardown.
type Step struct {
	ID        string `yaml:"id" json:"id"`
	Title     string `yaml:"title,omitempty" json:"title,omitempty"`
	Kind      Kind   `yaml:"kind" json:"kind"`
	Sensitive bool   `yaml:"sensitive,omitempty" json:"sensitive,omitempty"`
	// Dataset optionally binds this step to a specific dataset ID so its
	// {{column}} variables resolve independently from other steps.
	Dataset string `yaml:"dataset,omitempty" json:"dataset,omitempty"`

	Guards Guard `yaml:"guards,omitempty" json:"guards,omitempty"`

	Action  *Action  `yaml:"action,omitempty" json:"action,omitempty"`
	Batch   []Op     `yaml:"batch,omitempty" json:"batch,omitempty"`
	Agent   *Agent   `yaml:"agent,omitempty" json:"agent,omitempty"`
	Handoff *Handoff `yaml:"handoff,omitempty" json:"handoff,omitempty"`

	MaxSteps int           `yaml:"max_steps,omitempty" json:"max_steps,omitempty"`
	Timeout  time.Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`

	Precheck []Check `yaml:"precheck,omitempty" json:"precheck,omitempty"`
	Verify   []Check `yaml:"verify,omitempty" json:"verify,omitempty"`

	Retries         int    `yaml:"retries,omitempty" json:"retries,omitempty"`
	OnBatchMismatch string `yaml:"on_batch_mismatch,omitempty" json:"on_batch_mismatch,omitempty"`
	OnFailure       string `yaml:"on_failure,omitempty" json:"on_failure,omitempty"`
}

// EffectiveBatchMismatch returns the batch mismatch policy applying Decision
// W2: explicit setting wins; otherwise sensitive steps default to fail, and
// normal steps default to agent_fallback.
func (s Step) EffectiveBatchMismatch() string {
	if s.OnBatchMismatch != "" {
		return s.OnBatchMismatch
	}
	if s.Sensitive {
		return MismatchFail
	}
	return MismatchAgentFallback
}

// Label returns a human-readable step name.
func (s Step) Label() string {
	if strings.TrimSpace(s.Title) != "" {
		return strings.TrimSpace(s.Title)
	}
	return s.ID
}

// DeviceTool is the tool an action step calls.
const DeviceTool = "phone_device"

// DeviceArgs are the args of DeviceTool that change the phone; an action
// step sets at least one. Its values are the ones phone_device takes.
var (
	DeviceArgs   = []string{"rotation", "appearance", "location", "fold", "reset"}
	Rotations    = []string{"portrait", "landscape", "upside_down", "reverse_landscape", "auto"}
	Appearances  = []string{"light", "dark"}
	Folds        = []string{"closed", "half", "open"}
	DeviceResets = []string{"rotation", "appearance", "location", "fold", "language", "all"}
)

// Action configures a deterministic gateway tool call.
type Action struct {
	Tool string         `yaml:"tool" json:"tool"`
	Args map[string]any `yaml:"args,omitempty" json:"args,omitempty"`
}

// Agent configures a bounded operator sub-run.
type Agent struct {
	Goal    string   `yaml:"goal" json:"goal"`
	Outputs []string `yaml:"outputs,omitempty" json:"outputs,omitempty"`
}

// Handoff configures an explicit human handoff point.
type Handoff struct {
	Message string `yaml:"message" json:"message"`
}

// Clone returns a deep copy of s.
func (s Step) Clone() Step {
	s.Guards = cloneGuard(s.Guards)
	if s.Action != nil {
		a := *s.Action
		a.Args = cloneMap(a.Args)
		s.Action = &a
	}
	if s.Batch != nil {
		b := make([]Op, len(s.Batch))
		for j, op := range s.Batch {
			b[j] = op.Clone()
		}
		s.Batch = b
	}
	if s.Agent != nil {
		ag := *s.Agent
		ag.Outputs = slices.Clone(ag.Outputs)
		s.Agent = &ag
	}
	if s.Handoff != nil {
		h := *s.Handoff
		s.Handoff = &h
	}
	s.Precheck = cloneChecks(s.Precheck)
	s.Verify = cloneChecks(s.Verify)
	return s
}
