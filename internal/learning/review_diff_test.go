package learning

import (
	"math/rand"
	"slices"
	"testing"
)

func TestReviewRandomDiffCategories(t *testing.T) {
	lib := defaultLibrary(t)
	rng := rand.New(rand.NewSource(5921))
	makePlan := func() Plan {
		in := flagship(t, lib)
		for i := range in.Requirements {
			in.Requirements[i].Target = Level(1 + rng.Intn(3))
		}
		if rng.Intn(2) == 0 {
			in.Requirements = in.Requirements[1:]
		}
		base := mustBuild(t, lib, in)
		for _, i := range rng.Perm(len(base.Steps)) {
			k := base.Steps[i].Key
			if rng.Intn(3) == 0 {
				in.Completed = append(in.Completed, k)
			}
			if rng.Intn(2) == 0 {
				in.Promoted = append(in.Promoted, k)
			}
		}
		return mustBuild(t, lib, in)
	}
	for range 300 {
		a, b := makePlan(), makePlan()
		d := Diff(a, b)
		oldOpen, oldDone, newOpen, newDone := stepKeys(a.Steps), stepKeys(a.Done), stepKeys(b.Steps), stepKeys(b.Done)
		check := func(keys []StepKey, included func(StepKey) bool, refs []StepRef) {
			t.Helper()
			want := []StepKey{}
			for _, k := range keys {
				if included(k) {
					want = append(want, k)
				}
			}
			got := []StepKey{}
			for _, r := range refs {
				got = append(got, r.Key)
			}
			slices.Sort(want)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Fatalf("category: got %v want %v", got, want)
			}
		}
		check(newOpen, func(k StepKey) bool { return !slices.Contains(oldOpen, k) && !slices.Contains(oldDone, k) }, d.Added)
		check(oldOpen, func(k StepKey) bool { return !slices.Contains(newOpen, k) && !slices.Contains(newDone, k) }, d.Removed)
		check(oldOpen, func(k StepKey) bool { return slices.Contains(newDone, k) }, d.Completed)
		check(newOpen, func(k StepKey) bool { return slices.Contains(oldDone, k) }, d.Reopened)
		changed := false
		for i, left := range oldOpen {
			for _, right := range oldOpen[i+1:] {
				l, r := slices.Index(newOpen, left), slices.Index(newOpen, right)
				if l >= 0 && r >= 0 && l > r {
					changed = true
				}
			}
		}
		if changed != d.Reordered {
			t.Fatal("wrong relative-order flag")
		}
	}
}
