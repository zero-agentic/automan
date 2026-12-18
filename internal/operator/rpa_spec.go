// A flow's run as a job: the run panel's, a schedule's and rpa_propose's.

package operator

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
)

// FlowRun is a run of Flow on the phones of Target.
type FlowRun struct {
	Flow   spec.Flow `json:"flow"`
	Title  string    `json:"title,omitempty"`
	Target Target    `json:"target"`
	// Dist is how the rows split; "" is by data when the run has a dataset
	// or a step binds one, else every phone.
	Dist        Dist               `json:"dist,omitempty"`
	Dataset     string             `json:"dataset,omitempty"`
	Vars        map[string]FlowVar `json:"vars,omitempty"`
	Assign      Assign             `json:"assign,omitempty"`
	PhoneColumn string             `json:"phone_column,omitempty"`
	Concurrency int                `json:"concurrency,omitempty"`
	Retry       int                `json:"retry,omitempty"`
	Trial       bool               `json:"trial,omitempty"`
	Mode        policy.Mode        `json:"mode,omitempty"`
	Cost        float64            `json:"cost,omitempty"` // a row's limit, US dollars
	Unattended  *Unattended        `json:"unattended,omitempty"`
}

// FlowSpec is the job of run: the flow's snapshot, with an output field for
// each output its agent steps bring back.
func FlowSpec(run FlowRun) JobSpec {
	flow := run.Flow.Clone()
	s := JobSpec{Title: run.Title, FlowID: flow.ID, Flow: &flow, Target: Target{Phones: slices.Clone(run.Target.Phones), Group: run.Target.Group},
		Dist: run.Dist, Vars: maps.Clone(run.Vars), Assign: run.Assign, PhoneColumn: run.PhoneColumn, Concurrency: run.Concurrency,
		Retry: run.Retry, Trial: run.Trial, Mode: run.Mode, PerRow: Limits{Cost: run.Cost}}
	if run.Unattended != nil {
		u := *run.Unattended
		s.Unattended = &u
	}
	if run.Dataset != "" {
		s.Source = Source{Kind: SourceDataset, Dataset: run.Dataset}
	}
	if s.Dist == "" {
		s.Dist = DistEach
		if run.Dataset != "" || len(flow.StepDatasets()) > 0 {
			s.Dist = DistRows
		}
	}
	for _, step := range flow.Steps {
		if step.Agent == nil {
			continue
		}
		for _, name := range step.Agent.Outputs {
			name = strings.TrimSpace(name)
			if name != "" && !slices.ContainsFunc(s.Outputs, func(f OutputField) bool { return f.Name == name }) {
				s.Outputs = append(s.Outputs, OutputField{Name: name, Type: FieldText})
			}
		}
	}
	return s
}

// savedFlow is the flow saved as id.
func (r *Runner) savedFlow(id string) (spec.Flow, error) {
	if r.opt.RPA == nil {
		return spec.Flow{}, ErrNoFlow
	}
	flow, err := r.opt.RPA.Get(id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return spec.Flow{}, fmt.Errorf("%w: %s", ErrNoFlow, id)
	case err != nil:
		return spec.Flow{}, fmt.Errorf("%w: %v", ErrFlow, err)
	}
	return flow, nil
}
