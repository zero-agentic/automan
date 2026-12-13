// A flow confirmed in a single-device conversation: its stage policy, popups, and finish checks.

package operator

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/policy"
	"github.com/zero-agentic/automan/internal/rpa/engine"
	"github.com/zero-agentic/automan/internal/rpa/spec"
	"github.com/zero-agentic/automan/internal/rpa/store"
)

// stageController is an optional interface implemented by *gateway.Gateway to
// tighten policy on an active device lease for an RPA step.
type stageController interface {
	SetStagePolicy(deviceID string, stage *policy.StageOverride) error
}

// setStagePolicy installs or clears stage on device when the gateway supports
// it.
func (r *Runner) setStagePolicy(device string, stage *policy.StageOverride) error {
	if r == nil || r.opt.Phones == nil || device == "" {
		return nil
	}
	sc, ok := r.opt.Phones.(stageController)
	if !ok {
		return nil
	}
	return sc.SetStagePolicy(device, stage)
}

// applyStagePolicy installs req.Stage on the gateway lease right after
// phone_connect succeeds.
func (s *stretch) applyStagePolicy(device string) {
	if s.ru.req.Stage == nil {
		return
	}
	_ = s.ru.r.setStagePolicy(device, s.ru.req.Stage)
}

// clearStagePolicy removes any stage override before the stretch closes.
func (s *stretch) clearStagePolicy() {
	if s.ru.req.Stage == nil {
		return
	}
	_ = s.ru.r.setStagePolicy(s.ru.req.Device, nil)
}

// verifyFinishChecks runs deterministic EndChecks before allowing finish(done)
// to terminate the run. Returns a non-empty failure message when any check
// does not hold.
func (s *stretch) verifyFinishChecks(ctx context.Context) string {
	checks := s.ru.req.EndChecks
	if len(checks) == 0 || s.ru.r.opt.Phones == nil {
		return ""
	}
	if _, ok := s.ru.r.opt.Phones.(deviceInspector); !ok {
		return ""
	}
	dev := phoneDeviceState{phones: s.ru.r.opt.Phones, device: s.ru.req.Device}
	baseCfg := configOf(s.ru.s.Status().Config, s.ru.s.Status().App)
	verifier := s.ru.r.visualVerifierFor(baseCfg, s.ru.req.Device, nil)
	results, ok := engine.EvaluateChecks(ctx, dev, checks, 200*time.Millisecond, verifier)
	if ok {
		return ""
	}
	var failed []string
	for _, r := range results {
		if !r.Passed {
			failed = append(failed, fmt.Sprintf("- [%s] %s", r.Check.Kind, r.Detail))
		}
	}
	return "Cannot finish with outcome \"done\" because required verification checks did not pass:\n" +
		strings.Join(failed, "\n") +
		"\nComplete the missing steps on the phone, or call finish with outcome \"failed\" if it cannot be completed."
}

// checkFailFastPopups inspects the live screen against fail_fast popup rules
// during an agent run and returns the abort reason if one triggered.
func (s *stretch) checkFailFastPopups(ctx context.Context) (string, bool) {
	popups := s.ru.req.Popups
	if len(popups) == 0 || s.ru.r.opt.Phones == nil {
		return "", false
	}
	if _, ok := s.ru.r.opt.Phones.(deviceInspector); !ok {
		return "", false
	}
	dev := phoneDeviceState{phones: s.ru.r.opt.Phones, device: s.ru.req.Device}
	for _, p := range popups {
		if p.Action != spec.PopupFailFast {
			continue
		}
		chk := p.When
		chk.Timeout = 0
		r := engine.EvaluateCheck(ctx, dev, chk, 0, s.ru.r.opt.VisualVerifier)
		if r.Passed {
			if p.Reason != "" {
				return p.Reason, true
			}
			return fmt.Sprintf("fail-fast popup %q detected (%s)", p.Name, r.Detail), true
		}
	}
	return "", false
}

// RPA returns the Runner's flow store, or nil when none is set.
func (r *Runner) RPA() *store.Store {
	if r == nil {
		return nil
	}
	return r.opt.RPA
}

// SetRPAModels updates the Settings-level default flow execution and
// verifier model refs (provider/model). Safe for concurrent use.
func (r *Runner) SetRPAModels(rpaModel, verifierModel string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.opt.RPAModel = strings.TrimSpace(rpaModel)
	r.opt.VerifierModel = strings.TrimSpace(verifierModel)
	r.mu.Unlock()
}

// resolveFlowConfig applies Decision W3's 3-tier model hierarchy:
// Flow.Model > Options.RPAModel (Settings) > base Config model.
func (r *Runner) resolveFlowConfig(base Config, flow *spec.Flow) Config {
	ref := ""
	if flow != nil && strings.TrimSpace(flow.Model) != "" {
		ref = strings.TrimSpace(flow.Model)
	} else if r != nil {
		r.mu.Lock()
		ref = strings.TrimSpace(r.opt.RPAModel)
		r.mu.Unlock()
	}
	if ref == "" || r == nil || r.opt.Model == nil {
		return base
	}
	if m, ok := r.opt.Model(ref); ok {
		base.Provider, base.API, base.Model, base.BaseURL, base.Price = m.Provider, m.API, m.ID, m.BaseURL, m.Cost
	}
	return base
}

// flowConfig is base with the model a run of flow uses (W3), or ErrNoModel
// when a model the run can call resolves to nothing (D18): the agent model
// for agent steps and batch steps that fall back to the agent, the verifier
// model (which falls back to the agent model) for visual_assert checks. A
// nil flow is a job of instructions, which always needs the agent model.
// Trial and batch jobs and MCP runs all refuse by this rule.
func (r *Runner) flowConfig(base Config, flow *spec.Flow) (Config, error) {
	cfg := r.resolveFlowConfig(base, flow)
	switch {
	case cfg.Model == "" && (flow == nil || flow.NeedsAgentModel()):
		return cfg, ErrNoModel
	case flow != nil && flow.NeedsVerifier() && r.opt.VisualVerifier == nil && r.resolveVerifierConfig(cfg, flow).Normalize().Model == "":
		return cfg, ErrNoModel
	}
	return cfg, nil
}
