package learning

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
)

// randomInput builds a valid plan input from the catalog, the library's
// own skills and a few learner-defined ones.
func randomInput(r *rand.Rand, lib *Library) PlanInput {
	catalog := slices.Collect(lib.Catalog().All())
	var authored []SkillID
	for _, ex := range lib.exercises {
		if !slices.Contains(authored, ex.Skill) {
			authored = append(authored, ex.Skill)
		}
	}

	var in PlanInput
	for i := range r.IntN(3) {
		in.Custom = append(in.Custom, Skill{ID: SkillID(fmt.Sprintf("c:own-%d", i)), Name: fmt.Sprintf("Own skill %d", i)})
	}
	pick := func() SkillID {
		switch n := r.IntN(10); {
		case n < 5:
			return authored[r.IntN(len(authored))]
		case n < 7 && len(in.Custom) > 0:
			return in.Custom[r.IntN(len(in.Custom))].ID
		default:
			return catalog[r.IntN(len(catalog))].ID
		}
	}

	seen := map[SkillID]bool{}
	for range r.IntN(8) {
		if id := pick(); !seen[id] {
			seen[id] = true
			in.Requirements = append(in.Requirements, Requirement{Skill: id, Target: Level(1 + r.IntN(3))})
		}
	}
	seen = map[SkillID]bool{}
	for range r.IntN(8) {
		if id := pick(); !seen[id] {
			seen[id] = true
			in.Assessments = append(in.Assessments, Assessment{Skill: id, Level: Level(r.IntN(4))})
		}
	}
	in.SessionMinutes = []int{0, 10, 20, 45}[r.IntN(4)]
	return in
}

// checkPlan reports every broken promise of a plan built from in.
func checkPlan(t *testing.T, in PlanInput, p Plan) {
	t.Helper()
	want := map[SkillID]Gap{}
	for _, g := range p.Gaps {
		want[g.Skill.ID] = g
	}
	if len(p.Gaps) != len(in.Requirements) {
		t.Errorf("%d gaps for %d requirements", len(p.Gaps), len(in.Requirements))
	}

	open := map[StepKey]int{}
	for i, s := range p.Steps {
		if _, dup := open[s.Key]; dup {
			t.Errorf("step %s is listed twice", s.Key)
		}
		open[s.Key] = i
	}
	inPlan := map[StepKey]bool{}
	for _, s := range p.Done {
		if _, dup := open[s.Key]; dup || inPlan[s.Key] {
			t.Errorf("done step %s is listed twice", s.Key)
		}
		inPlan[s.Key] = true
		if s.State != StateDone || !slices.Contains(in.Completed, s.Key) {
			t.Errorf("done step %s: state %q, completed %v", s.Key, s.State, slices.Contains(in.Completed, s.Key))
		}
	}

	minutes := 0
	reached := map[SkillID][]Level{}
	for i, s := range p.Steps {
		minutes += s.Minutes
		g, required := want[s.Skill]
		if !required || s.Reaches <= g.Have || s.Reaches > g.Want {
			t.Errorf("step %s reaches %v, outside the gap %v to %v", s.Key, s.Reaches, g.Have, g.Want)
		}
		reached[s.Skill] = append(reached[s.Skill], s.Reaches)
		if slices.Contains(in.Completed, s.Key) {
			t.Errorf("completed step %s is still open", s.Key)
		}
		if s.Minutes <= 0 || s.Title == "" || s.DoneWhen == "" {
			t.Errorf("step %s lacks minutes, a title or a finish line", s.Key)
		}
		var waiting []StepKey
		for _, need := range s.Needs {
			at, isOpen := open[need]
			if !isOpen {
				continue
			}
			waiting = append(waiting, need)
			if at > i {
				t.Errorf("step %s comes before its prerequisite %s", s.Key, need)
			}
		}
		if !slices.Equal(waiting, s.BlockedBy) {
			t.Errorf("step %s: BlockedBy = %v, want %v", s.Key, s.BlockedBy, waiting)
		}
		if wantState := map[bool]State{true: StateReady, false: StateBlocked}[len(waiting) == 0]; s.State != wantState {
			t.Errorf("step %s: state %q, want %q", s.Key, s.State, wantState)
		}
	}
	for _, s := range p.Done {
		reached[s.Skill] = append(reached[s.Skill], s.Reaches)
	}
	if got := p.RemainingMinutes(); got != minutes {
		t.Errorf("RemainingMinutes = %d, want %d", got, minutes)
	}
	for _, sk := range p.Skipped {
		if _, isOpen := open[sk.Exercise.Key]; isOpen || inPlan[sk.Exercise.Key] {
			t.Errorf("skipped exercise %s is also a step", sk.Exercise.Key)
		}
		if g := want[sk.Exercise.Skill]; sk.Exercise.Reaches > g.Have || sk.Have != g.Have {
			t.Errorf("skipped exercise %s reaches %v above the learner's %v", sk.Exercise.Key, sk.Exercise.Reaches, g.Have)
		}
	}
	// Every missing level of every gap has something to do.
	for _, g := range p.Gaps {
		for lvl := g.Have + 1; lvl <= g.Want; lvl++ {
			if !slices.Contains(reached[g.Skill.ID], lvl) {
				t.Errorf("nothing takes %s to level %v", g.Skill.Name, lvl)
			}
		}
	}
	if len(p.Steps) > 0 {
		next, ok := p.Next()
		if !ok || next.State != StateReady {
			t.Errorf("an unfinished plan has no next step (%v, %v)", next.Key, ok)
		}
		if p.Steps[0].State != StateReady {
			t.Errorf("the first step %s is not ready", p.Steps[0].Key)
		}
	}
	if d := Diff(p, p); !d.Empty() {
		t.Errorf("a plan differs from itself: %+v", d)
	}
}

// TestBuildRandomPlans checks the promises of a plan on many generated
// learners, then walks each plan to its end with promotions, completions
// out of order and reopened steps along the way.
func TestBuildRandomPlans(t *testing.T) {
	lib := defaultLibrary(t)
	for seed := range uint64(400) {
		r := rand.New(rand.NewPCG(seed, 1))
		in := randomInput(r, lib)
		p, err := lib.Build(in)
		if err != nil {
			t.Fatalf("seed %d: Build: %v", seed, err)
		}
		checkPlan(t, in, p)

		shuffled := in
		shuffled.Assessments = slices.Clone(in.Assessments)
		shuffled.Requirements = slices.Clone(in.Requirements)
		r.Shuffle(len(shuffled.Assessments), reflect.Swapper(shuffled.Assessments))
		r.Shuffle(len(shuffled.Requirements), reflect.Swapper(shuffled.Requirements))
		if again, err := lib.Build(shuffled); err != nil || !reflect.DeepEqual(p, again) {
			t.Errorf("seed %d: the plan depends on input order (%v)", seed, err)
		}

		in.Completed = append(in.Completed, "no.such.step.v1")
		for guard := 0; len(p.Steps) > 0; guard++ {
			if guard > 500 {
				t.Fatalf("seed %d: the plan never ends", seed)
			}
			switch r.IntN(6) {
			case 0: // promote any open step, ready or not
				target := p.Steps[r.IntN(len(p.Steps))]
				in.Promoted = append([]StepKey{target.Key}, in.Promoted...)
				promoted, err := lib.Build(in)
				if err != nil {
					t.Fatalf("seed %d: Build after promotion: %v", seed, err)
				}
				first := promoted.Steps[0].Key
				if first != target.Key && !needs(promoted, target.Key, first) {
					t.Errorf("seed %d: promoted %s, but %s came first", seed, target.Key, first)
				}
			case 1: // reopen a finished step
				if len(in.Completed) > 1 {
					i := 1 + r.IntN(len(in.Completed)-1)
					in.Completed = slices.Delete(in.Completed, i, i+1)
				}
			default:
				ready := slices.Collect(p.Ready())
				in.Completed = append(in.Completed, ready[r.IntN(len(ready))].Key)
			}
			before := p
			if p, err = lib.Build(in); err != nil {
				t.Fatalf("seed %d: Build: %v", seed, err)
			}
			checkPlan(t, in, p)
			if len(p.Steps)+len(p.Done) != len(before.Steps)+len(before.Done) {
				t.Errorf("seed %d: progress changed the size of the plan", seed)
			}
		}
		if t.Failed() {
			t.Fatalf("seed %d failed; input: %+v", seed, in)
		}
	}
}

// needs reports whether step depends on dep, directly or not.
func needs(p Plan, step, dep StepKey) bool {
	s, ok := p.Step(step)
	if !ok {
		return false
	}
	for _, n := range s.Needs {
		if n == dep || needs(p, n, dep) {
			return true
		}
	}
	return false
}
