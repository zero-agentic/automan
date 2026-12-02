package harness

import (
	"context"

	"github.com/zero-agentic/automan/internal/agent"
	"github.com/zero-agentic/automan/internal/llm"
)

// batch is not built yet.
func (o *orchRun) batch(context.Context, llm.Call) (agent.Result, error) {
	return fail("unavailable", "Batches are not available yet."), nil
}
