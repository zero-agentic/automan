package ext

import (
	"testing"
)

const varYAML = `
version: 1
name: Sign in
steps:
  - id: s1
    kind: agent
    agent:
      goal: "Sign in as {{email}}"
`

func TestValidate(t *testing.T) {
	d := withStore(t)
	wantError(t, validate(d, map[string]any{}), "invalid_argument")
	wantError(t, validate(d, map[string]any{"yaml": "steps: ["}), "invalid_argument")
	wantError(t, validate(d, map[string]any{"id": "nope"}), "not_found")
	wantError(t, validate(&fakeDeps{}, map[string]any{"id": "x"}), "not_found")
	wantText(t, validate(d, map[string]any{"yaml": varYAML}), "Valid flow \"Sign in\"", "Variables a run must be given values for: email.")

	wantError(t, validate(d, map[string]any{"yaml": varYAML, "dataset": "people"}), "not_found")
	d.columns = map[string][]string{"people": {"name"}}
	wantText(t, validate(d, map[string]any{"yaml": varYAML, "dataset": "people"}), "Dataset \"people\" has no column for: email.")

	d.saved(t, agentFlow("Morning", "Mail"))
	wantText(t, validate(d, map[string]any{"id": "morning"}), "Valid flow \"Morning\"")
}

func TestSave(t *testing.T) {
	wantError(t, save(&fakeDeps{}, map[string]any{"yaml": varYAML}), "invalid_argument")
	d := withStore(t)
	wantError(t, save(d, map[string]any{"yaml": "steps: ["}), "invalid_argument")
	wantError(t, save(d, map[string]any{"yaml": "version: 1\nname: Sign in\nsteps: []\n"}), "invalid_argument")
	if flows, _ := d.store.List(); len(flows) != 0 {
		t.Fatalf("a flow with lint errors was saved: %v", flows)
	}
	ok := `
version: 1
name: Sign in
steps:
  - id: s1
    kind: agent
    agent:
      goal: "Uninstall Mail"
`
	wantText(t, save(d, map[string]any{"yaml": ok, "id": "login"}), "Saved flow \"Sign in\" as login", "Warnings:", "(missing_teardown)")
	if f, err := d.store.Get("login"); err != nil || f.Steps[0].Agent.Goal != "Uninstall Mail" {
		t.Fatalf("store has %+v, %v", f, err)
	}
	wantError(t, save(d, map[string]any{"yaml": ok, "id": "Bad ID"}), "invalid_argument")
}
