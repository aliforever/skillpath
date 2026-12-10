package learning

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"
)

func TestReviewGeneratedPlans(t *testing.T) {
	lib := defaultLibrary(t)
	rng := rand.New(rand.NewSource(431))
	skills := slices.Collect(lib.Catalog().All())
	custom := Skill{ID: CustomID("fixture"), Name: "手仕事"}
	skills = append(skills, custom)
	for trial := range 500 {
		in := PlanInput{Custom: []Skill{custom}, SessionMinutes: rng.Intn(61)}
		rng.Shuffle(len(skills), func(i, j int) { skills[i], skills[j] = skills[j], skills[i] })
		for _, sk := range skills[:1+rng.Intn(len(skills))] {
			in.Requirements = append(in.Requirements, Requirement{Skill: sk.ID, Target: Level(1 + rng.Intn(3))})
			in.Assessments = append(in.Assessments, Assessment{Skill: sk.ID, Level: Level(rng.Intn(4))})
		}
		base := mustBuild(t, lib, in)
		for _, i := range rng.Perm(len(base.Steps)) {
			k := base.Steps[i].Key
			if rng.Intn(3) == 0 {
				in.Completed = append(in.Completed, k)
			}
			if rng.Intn(4) == 0 {
				in.Promoted = append(in.Promoted, k, k)
			}
		}
		p := mustBuild(t, lib, in)
		slices.Reverse(in.Requirements)
		if !reflect.DeepEqual(p, mustBuild(t, lib, in)) {
			t.Fatalf("trial %d: unstable order", trial)
		}
		seen := map[StepKey]bool{}
		mark := func(k StepKey) {
			if seen[k] {
				t.Fatalf("trial %d: duplicate %s", trial, k)
			}
			seen[k] = true
		}
		index := map[StepKey]int{}
		minutes := 0
		for i, s := range p.Steps {
			mark(s.Key)
			index[s.Key] = i
			minutes += s.Minutes
		}
		for _, s := range p.Done {
			mark(s.Key)
			if !slices.Contains(in.Completed, s.Key) {
				t.Fatal("unearned completion")
			}
		}
		for _, s := range p.Skipped {
			mark(s.Exercise.Key)
			if s.Have < s.Exercise.Reaches {
				t.Fatal("unearned skip")
			}
		}
		if minutes != p.RemainingMinutes() {
			t.Fatalf("trial %d: minutes", trial)
		}
		for i, s := range p.Steps {
			var blockers []StepKey
			for _, k := range s.Needs {
				if j, open := index[k]; open {
					if j >= i {
						t.Fatalf("trial %d: %s before %s", trial, s.Key, k)
					}
					blockers = append(blockers, k)
				}
			}
			if !slices.Equal(s.BlockedBy, blockers) || (len(blockers) == 0) != (s.State == StateReady) {
				t.Fatalf("trial %d: readiness of %s", trial, s.Key)
			}
		}
		d := Diff(base, p)
		if len(d.Completed) != len(in.Completed) || len(d.Reopened)+len(d.Added)+len(d.Removed) != 0 {
			t.Fatalf("trial %d: diff %+v", trial, d)
		}
		rev := Diff(p, base)
		if len(rev.Reopened) != len(in.Completed) || rev.Reordered != d.Reordered {
			t.Fatalf("trial %d: inverse diff", trial)
		}
	}
}
