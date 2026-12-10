package store

import "testing"

func TestReviewReaddUnicodeSkill(t *testing.T) {
	f, snap := newFixture(t)
	for _, name := range []string{"Écriture", "écriture"} {
		edit := f.goal
		edit.NewSkills = []NewSkill{{Name: name, Target: 1}}
		var err error
		snap, err = f.SaveGoal(t.Context(), f.id, snap.Profile.Version, edit)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(snap.Profile.Custom) != 1 {
		t.Fatalf("custom skills: %+v", snap.Profile.Custom)
	}
}
