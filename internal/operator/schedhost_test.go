package operator

import (
	"slices"
	"testing"
	"time"

	"github.com/zero-agentic/automan/internal/schedule"
)

// A template's schedule runs the template on its phones, unattended
// unless the person pressed Run now.
func TestTemplateSpec(t *testing.T) {
	tp := JobSpec{Dist: DistEach, Instructions: []Instruction{{Text: "Read the prices"}}, Target: Target{Phones: []string{"gone"}}}
	s := schedule.Schedule{Target: schedule.Target{Phones: []string{"a"}}, Wait: 10, Notify: true}
	spec := templateSpec(tp, s, false)
	if u := spec.Unattended; u == nil || u.Wait != 10*time.Minute || !u.Notify || !slices.Equal(spec.Target.Phones, []string{"a"}) {
		t.Errorf("spec: %+v, unattended %+v", spec, spec.Unattended)
	}
	if m := templateSpec(tp, s, true); m.Unattended != nil {
		t.Error("Run now is unattended")
	}
}
