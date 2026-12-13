package ext

import (
	"testing"

	"github.com/zero-agentic/automan/internal/policy"
)

func TestPropose(t *testing.T) {
	d := &fakeDeps{}
	wantError(t, propose(d, nil, map[string]any{"flow_id": "x", "mode": "full"}), "permission_denied")
	wantError(t, propose(d, nil, map[string]any{}), "invalid_argument")
	wantError(t, propose(d, nil, map[string]any{"yaml": "steps: ["}), "invalid_argument")
	if len(d.proposed) != 0 {
		t.Fatalf("refused calls proposed %v", d.proposed)
	}

	wantText(t, propose(d, nil, map[string]any{"flow_id": "morning", "phones": []any{"pixel"}}), "proposed")
	p := d.proposed[0]
	if p.FlowID != "morning" || p.Flow != nil || !p.Trial || p.Mode != policy.ModeRules || p.Args["phones"] == nil {
		t.Fatalf("proposal = %+v", p)
	}

	wantText(t, propose(d, nil, map[string]any{"flow_id": "renamed", "yaml": varYAML, "trial": false}), "proposed")
	p = d.proposed[1]
	if p.Flow == nil || p.Flow.ID != "renamed" || p.Flow.Name != "Sign in" || p.Trial {
		t.Fatalf("inline proposal = %+v", p)
	}
}
