package spec

import "testing"

func TestRefString(t *testing.T) {
	for _, tc := range []struct {
		ref  Ref
		want string
	}{
		{At(SectionFlow).AtField("name"), "name"},
		{At(SectionSteps).AtStep(1).AtOp(0).AtField("find"), "steps[1].batch[0].find"},
		{At(SectionTeardown).AtStep(0).AtCheck(2).AtField("app"), "teardown[0].verify[2].app"},
		{At(SectionPreflight).AtCheck(0), "preflight.checks[0]"},
		{At(SectionPopups).AtStep(3).AtField("when.text"), "popups[3].when.text"},
	} {
		if got := tc.ref.String(); got != tc.want {
			t.Errorf("String() = %q, want %q", got, tc.want)
		}
	}
}
