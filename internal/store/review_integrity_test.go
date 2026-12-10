package store

import (
	"errors"
	"reflect"
	"testing"

	"github.com/aliforever/skillpath/internal/learning"
)

func TestReviewLateFailureRollsBack(t *testing.T) {
	f, before := newFixture(t)
	ctx := t.Context()
	if _, err := f.db.ExecContext(ctx, `CREATE TRIGGER refuse_revision BEFORE INSERT ON revisions BEGIN SELECT RAISE(ABORT, 'test revision fault'); END`); err != nil {
		t.Fatal(err)
	}
	edit := f.goal
	edit.NewSkills = []NewSkill{{Name: "新しい", Target: 2}}
	if _, err := f.SaveGoal(ctx, f.id, before.Profile.Version, edit); err == nil {
		t.Fatal("fault missed")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	f.open(t)
	after, err := f.Load(ctx, f.id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.Profile, after.Profile) || !reflect.DeepEqual(before.Plan, after.Plan) || len(before.Revisions) != len(after.Revisions) {
		t.Fatal("partial change")
	}
}

func TestReviewCorruptData(t *testing.T) {
	for _, stmt := range []string{
		`UPDATE requirements SET skill_id='missing' WHERE skill_id=(SELECT min(skill_id) FROM requirements)`,
		`UPDATE revisions SET changes='broken'`,
		`UPDATE revisions SET created_at='broken'`,
	} {
		f, _ := newFixture(t)
		if _, err := f.db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Load(t.Context(), f.id); err == nil {
			t.Fatalf("accepted corruption: %s", stmt)
		}
	}
}

func TestReviewConcurrentDoubleComplete(t *testing.T) {
	f, s := newFixture(t)
	ctx := t.Context()
	results := make(chan error, 8)
	for range cap(results) {
		go func() { _, err := f.Complete(ctx, f.id, s.Profile.Version, stepPort); results <- err }()
	}
	for range cap(results) {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	after, err := f.Load(ctx, f.id)
	if err != nil || after.Profile.Version != s.Profile.Version+1 || len(after.Profile.Completions) != 1 {
		t.Fatalf("duplicate completion: %v %+v", err, after.Profile)
	}
	_, err = f.Reopen(ctx, f.id, s.Profile.Version, stepPort)
	if !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	a := Advice{Step: learning.StepKey("absent"), Exercise: "e", DoneWhen: "d", Reason: "r"}
	if _, err := f.AcceptAdvice(ctx, f.id, after.Profile.Version, a); !errors.Is(err, ErrNotReady) {
		t.Fatal(err)
	}
}
