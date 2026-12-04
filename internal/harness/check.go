package harness

import (
	"context"
	"strings"
	"time"

	"github.com/zero-agentic/automan/internal/llm"
	"github.com/zero-agentic/automan/internal/llm/api"
)

// Check checks the model of cfg as llm.Check does, with the key Options.Key
// gives for it and the Runner's HTTP client, and counts what it used in
// Options.Usage. It blocks: call it off the UI's thread.
func (r *Runner) Check(ctx context.Context, cfg Config) llm.CheckResult {
	cfg = cfg.Normalize()
	key := ""
	if r.opt.Key != nil {
		k, err := r.opt.Key(ctx, cfg.KeyName())
		if err != nil && !cfg.KeyOptional() {
			return llm.CheckResult{Problem: llm.CheckNoKey}
		}
		key = k
	}
	return r.CheckWith(ctx, cfg, key)
}

// CheckWith is Check with a key of the caller's, which it does not keep.
func (r *Runner) CheckWith(ctx context.Context, cfg Config, key string) llm.CheckResult {
	m := cfg.Normalize().LLM()
	if m.ID != "" && strings.TrimSpace(key) == "" && !cfg.KeyOptional() {
		return llm.CheckResult{Problem: llm.CheckNoKey}
	}
	res, u := llm.Check(ctx, r.opt.Models, m, key, llm.Options{HTTPClient: r.opt.HTTPClient, Learned: r.opt.Learned})
	r.opt.Usage.Add(time.Now(), m, u)
	return res
}

// ListModels asks the provider of cfg which models it offers, as
// api.ListModels does, with the key Options.Key gives for it and the
// Runner's HTTP client. It blocks: call it off the UI's thread.
func (r *Runner) ListModels(ctx context.Context, cfg Config) ([]string, error) {
	cfg = cfg.Normalize()
	key := ""
	if r.opt.Key != nil {
		k, err := r.opt.Key(ctx, cfg.KeyName())
		if err != nil && !cfg.KeyOptional() {
			return nil, err
		}
		key = k
	}
	return api.ListModels(ctx, r.opt.HTTPClient, cfg.LLM(), key)
}
