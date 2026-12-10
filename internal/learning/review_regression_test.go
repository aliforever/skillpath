package learning

import "testing"

func TestReviewPlanDoesNotMutateLibrary(t *testing.T) {
	lib := defaultLibrary(t)
	in := flagship(t, lib)
	plan := mustBuild(t, lib, in)
	step, _ := plan.Step(stepPersist)
	step.Needs[0] = "absent"
	rebuilt := mustBuild(t, lib, in)
	again, _ := rebuilt.Step(stepPersist)
	if again.Needs[0] != stepServe {
		t.Fatalf("prerequisites changed to %v", again.Needs)
	}
}
