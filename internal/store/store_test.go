package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aliforever/skillpath/internal/learning"
)

const (
	stepPort    learning.StepKey = "go.basics.port-a-function.v1"
	stepServe   learning.StepKey = "go.http.fixed-json.v1"
	stepTable   learning.StepKey = "sqlite.table.create-and-query.v1"
	stepPersist learning.StepKey = "sqlite.go.persist-a-task.v1"
)

// fixture is a store on a real database file with one learner who knows
// REST and wants to build a Go API backed by SQLite.
type fixture struct {
	*Store
	path string
	lib  *learning.Library
	id   int64
	goal GoalEdit
}

func newFixture(t *testing.T) (*fixture, Snapshot) {
	t.Helper()
	lib, err := learning.Default()
	if err != nil {
		t.Fatalf("load library: %v", err)
	}
	f := &fixture{path: filepath.Join(t.TempDir(), "skillpath.db"), lib: lib}
	f.open(t)

	ctx := t.Context()
	snap, err := f.Create(ctx, "Sam")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	f.id = snap.Profile.ID

	snap, err = f.SaveProfile(ctx, f.id, snap.Profile.Version, ProfileEdit{
		Label:          "Sam",
		SessionMinutes: 20,
		Assessments: []learning.Assessment{
			{Skill: f.skill(t, "REST API"), Level: learning.LevelIndependent, Experience: "Two years of Express APIs."},
		},
	})
	if err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}

	tpl, ok := lib.Template("go-api-sqlite")
	if !ok {
		t.Fatal("template go-api-sqlite is missing")
	}
	f.goal = GoalEdit{Goal: Goal{Kind: tpl.Kind, Text: tpl.Title, Template: tpl.Key}}
	for _, r := range tpl.Requirements {
		f.goal.Requirements = append(f.goal.Requirements, learning.Requirement{Skill: r.Skill, Target: r.Target})
	}
	snap, err = f.SaveGoal(ctx, f.id, snap.Profile.Version, f.goal)
	if err != nil {
		t.Fatalf("SaveGoal: %v", err)
	}
	return f, snap
}

// open opens the database file, replacing any store opened before.
func (f *fixture) open(t *testing.T) {
	t.Helper()
	s, err := Open(t.Context(), f.path, f.lib)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	// A fixed clock that moves one minute per reading keeps completion
	// order deterministic.
	clock := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time {
		clock = clock.Add(time.Minute)
		return clock
	}
	f.Store = s
	t.Cleanup(func() { s.Close() })
}

func (f *fixture) skill(t *testing.T, name string) learning.SkillID {
	t.Helper()
	s, ok := f.lib.Catalog().ByName(name)
	if !ok {
		t.Fatalf("skill %q is not in the catalog", name)
	}
	return s.ID
}

func (f *fixture) withoutSkill(t *testing.T, name string) GoalEdit {
	t.Helper()
	id := f.skill(t, name)
	edit := f.goal
	edit.Requirements = slices.DeleteFunc(slices.Clone(f.goal.Requirements), func(r learning.Requirement) bool { return r.Skill == id })
	return edit
}

func stepKeys(steps []learning.Step) []learning.StepKey {
	keys := make([]learning.StepKey, len(steps))
	for i, s := range steps {
		keys[i] = s.Key
	}
	return keys
}

func TestProfileRoundTrip(t *testing.T) {
	f, saved := newFixture(t)

	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	f.open(t)
	got, err := f.Load(t.Context(), f.id)
	if err != nil {
		t.Fatalf("Load after reopening: %v", err)
	}

	p := got.Profile
	if p.Label != "Sam" || p.SessionMinutes != 20 || p.Goal != f.goal.Goal {
		t.Errorf("profile = %q, %d minutes, goal %+v", p.Label, p.SessionMinutes, p.Goal)
	}
	if len(p.Assessments) != 1 || p.Assessments[0].Experience != "Two years of Express APIs." {
		t.Errorf("assessments = %+v", p.Assessments)
	}
	if len(p.Requirements) != 3 {
		t.Errorf("got %d requirements, want 3", len(p.Requirements))
	}
	if p.Version != saved.Profile.Version {
		t.Errorf("version = %d, want %d", p.Version, saved.Profile.Version)
	}
	if !slices.Equal(stepKeys(got.Plan.Steps), stepKeys(saved.Plan.Steps)) || len(got.Plan.Steps) != 7 {
		t.Errorf("plan after reopening = %v, want the 7 steps saved", stepKeys(got.Plan.Steps))
	}

	// Only the goal edit changed the plan, so only it left a revision.
	if len(got.Revisions) != 1 || got.Revisions[0].Reason != "Goal updated" {
		t.Fatalf("revisions = %+v, want one for the goal", got.Revisions)
	}
	rev := got.Revisions[0]
	if len(rev.Changes.Added) != 7 || rev.RemainingMinutes != 150 {
		t.Errorf("revision added %d steps with %d minutes left, want 7 and 150", len(rev.Changes.Added), rev.RemainingMinutes)
	}

	profiles, err := f.Profiles(t.Context())
	if err != nil {
		t.Fatalf("Profiles: %v", err)
	}
	if want := []Summary{{ID: f.id, Label: "Sam", GoalText: f.goal.Goal.Text}}; !slices.Equal(profiles, want) {
		t.Errorf("Profiles() = %+v, want %+v", profiles, want)
	}
}

func TestCompletionCreditSurvivesRemovalRestartAndRestore(t *testing.T) {
	f, snap := newFixture(t)
	ctx := t.Context()

	snap, err := f.Complete(ctx, f.id, snap.Profile.Version, stepTable)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if got := stepKeys(snap.Plan.Done); !slices.Equal(got, []learning.StepKey{stepTable}) {
		t.Fatalf("done = %v, want the table step", got)
	}

	snap, err = f.SaveGoal(ctx, f.id, snap.Profile.Version, f.withoutSkill(t, "SQLite"))
	if err != nil {
		t.Fatalf("remove SQLite: %v", err)
	}
	if len(snap.Plan.Done) != 0 {
		t.Errorf("done = %v with SQLite removed, want none", stepKeys(snap.Plan.Done))
	}
	if !snap.Profile.Completed(stepTable) {
		t.Error("completion record was dropped with the requirement")
	}
	if got := snap.Revisions[0].Changes.Removed; len(got) != 1 || got[0].Key != stepPersist {
		t.Errorf("revision removed %+v, want only the open persist step", got)
	}

	if err := f.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	f.open(t)

	snap, err = f.SaveGoal(ctx, f.id, snap.Profile.Version, f.goal)
	if err != nil {
		t.Fatalf("restore SQLite: %v", err)
	}
	if got := stepKeys(snap.Plan.Done); !slices.Equal(got, []learning.StepKey{stepTable}) {
		t.Errorf("done = %v after restoring SQLite, want the table step back", got)
	}
	if got := snap.Revisions[0].Changes.Added; len(got) != 1 || got[0].Key != stepPersist {
		t.Errorf("restore added %+v, want only the persist step", got)
	}
}

func TestStaleEditIsRefused(t *testing.T) {
	f, snap := newFixture(t)
	ctx := t.Context()
	version := snap.Profile.Version

	if _, err := f.SaveGoal(ctx, f.id, version, f.withoutSkill(t, "SQLite")); err != nil {
		t.Fatalf("first edit: %v", err)
	}
	_, err := f.SaveGoal(ctx, f.id, version, f.withoutSkill(t, "Golang"))
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("second edit from the same version: error = %v, want ErrConflict", err)
	}

	got, err := f.Load(ctx, f.id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Profile.Version != version+1 {
		t.Errorf("version = %d, want %d: exactly one edit should have landed", got.Profile.Version, version+1)
	}
	if !slices.ContainsFunc(got.Profile.Requirements, func(r learning.Requirement) bool { return r.Skill == f.skill(t, "Golang") }) {
		t.Error("the refused edit removed Golang anyway")
	}
}

func TestCompleteIsIdempotent(t *testing.T) {
	f, snap := newFixture(t)
	ctx := t.Context()
	version := snap.Profile.Version

	first, err := f.Complete(ctx, f.id, version, stepPort)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	// The second click still carries the version from before the first.
	second, err := f.Complete(ctx, f.id, version, stepPort)
	if err != nil {
		t.Fatalf("repeated Complete: %v", err)
	}

	if second.Profile.Version != first.Profile.Version {
		t.Errorf("repeat moved the version from %d to %d", first.Profile.Version, second.Profile.Version)
	}
	if len(second.Profile.Completions) != 1 {
		t.Errorf("got %d completions, want 1", len(second.Profile.Completions))
	}
	if len(second.Revisions) != len(first.Revisions) {
		t.Errorf("repeat added a revision")
	}
	if next, ok := second.Plan.Next(); !ok || next.Key == stepPort {
		t.Errorf("next step = %q, want something after the completed step", next.Key)
	}
}

func TestCompleteRequiresAReadyStep(t *testing.T) {
	f, snap := newFixture(t)

	for _, step := range []learning.StepKey{stepPersist, "no.such.step.v1"} {
		_, err := f.Complete(t.Context(), f.id, snap.Profile.Version, step)
		if !errors.Is(err, ErrNotReady) {
			t.Errorf("Complete(%s) error = %v, want ErrNotReady", step, err)
		}
	}

	got, err := f.Load(t.Context(), f.id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.Profile.Completions) != 0 || got.Profile.Version != snap.Profile.Version {
		t.Errorf("refused completions left %d records at version %d", len(got.Profile.Completions), got.Profile.Version)
	}
}

func TestReopen(t *testing.T) {
	f, snap := newFixture(t)
	ctx := t.Context()

	snap, err := f.Complete(ctx, f.id, snap.Profile.Version, stepPort)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	snap, err = f.Reopen(ctx, f.id, snap.Profile.Version, stepPort)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	if snap.Profile.Completed(stepPort) || len(snap.Plan.Done) != 0 {
		t.Error("step is still completed after Reopen")
	}
	if got := snap.Revisions[0].Reason; got != `Reopened "Port a function you know to Go"` {
		t.Errorf("revision reason = %q", got)
	}

	again, err := f.Reopen(ctx, f.id, 0, stepPort)
	if err != nil {
		t.Fatalf("Reopen of an open step: %v", err)
	}
	if again.Profile.Version != snap.Profile.Version {
		t.Error("reopening an open step changed the profile")
	}
}

func TestAcceptAdvice(t *testing.T) {
	advice := func(step learning.StepKey, promote bool) Advice {
		return Advice{
			Step:     step,
			Promote:  promote,
			Exercise: "Create the tasks table with the sqlite3 shell.",
			DoneWhen: "The rows survive reopening the file.",
			Reason:   "You asked to see data on disk first.",
		}
	}

	t.Run("promoting a ready step reorders the plan", func(t *testing.T) {
		f, snap := newFixture(t)

		got, err := f.AcceptAdvice(t.Context(), f.id, snap.Profile.Version, advice(stepTable, true))
		if err != nil {
			t.Fatalf("AcceptAdvice: %v", err)
		}
		if next, _ := got.Plan.Next(); next.Key != stepTable {
			t.Errorf("next step = %q, want the promoted table step", next.Key)
		}
		rev := got.Revisions[0]
		if !rev.Changes.Reordered || rev.Reason != `Advisor moved "Create and query a SQLite table" forward` {
			t.Errorf("revision = %+v", rev)
		}
		stored, ok := got.Profile.AdviceFor(stepTable)
		if !ok || stored.Version != got.Profile.Version || stored.DoneWhen != "The rows survive reopening the file." {
			t.Errorf("stored advice = %+v, ok = %v", stored, ok)
		}
	})

	t.Run("tailoring a step leaves the order alone", func(t *testing.T) {
		f, snap := newFixture(t)

		got, err := f.AcceptAdvice(t.Context(), f.id, snap.Profile.Version, advice(stepPort, false))
		if err != nil {
			t.Fatalf("AcceptAdvice: %v", err)
		}
		if len(got.Revisions) != len(snap.Revisions) {
			t.Error("tailoring recorded a revision although the plan did not change")
		}
		if got.Profile.Version != snap.Profile.Version+1 {
			t.Errorf("version = %d, want %d", got.Profile.Version, snap.Profile.Version+1)
		}
	})

	t.Run("promoting a blocked step is refused", func(t *testing.T) {
		f, snap := newFixture(t)

		_, err := f.AcceptAdvice(t.Context(), f.id, snap.Profile.Version, advice(stepPersist, true))
		if !errors.Is(err, ErrNotReady) {
			t.Fatalf("error = %v, want ErrNotReady", err)
		}
	})

	t.Run("advice for a finished step is refused", func(t *testing.T) {
		f, snap := newFixture(t)
		snap, err := f.Complete(t.Context(), f.id, snap.Profile.Version, stepTable)
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}

		_, err = f.AcceptAdvice(t.Context(), f.id, snap.Profile.Version, advice(stepTable, false))
		if !errors.Is(err, ErrNotReady) {
			t.Fatalf("error = %v, want ErrNotReady", err)
		}
	})

	t.Run("advice made against an old version is refused", func(t *testing.T) {
		f, snap := newFixture(t)
		if _, err := f.Complete(t.Context(), f.id, snap.Profile.Version, stepPort); err != nil {
			t.Fatalf("Complete: %v", err)
		}

		_, err := f.AcceptAdvice(t.Context(), f.id, snap.Profile.Version, advice(stepTable, true))
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("error = %v, want ErrConflict", err)
		}
	})
}

func TestCustomSkills(t *testing.T) {
	f, snap := newFixture(t)
	ctx := t.Context()

	edit := f.goal
	edit.NewSkills = []NewSkill{
		{Name: "  Event   sourcing ", Target: learning.LevelGuided},
		{Name: "docker", Target: learning.LevelGuided}, // a catalog skill, typed by hand
	}
	snap, err := f.SaveGoal(ctx, f.id, snap.Profile.Version, edit)
	if err != nil {
		t.Fatalf("SaveGoal: %v", err)
	}

	if len(snap.Profile.Custom) != 1 || snap.Profile.Custom[0].Name != "Event sourcing" {
		t.Fatalf("custom skills = %+v, want only Event sourcing", snap.Profile.Custom)
	}
	custom := snap.Profile.Custom[0].ID
	if !custom.Custom() {
		t.Errorf("custom skill ID %q does not look custom", custom)
	}
	if !slices.ContainsFunc(snap.Profile.Requirements, func(r learning.Requirement) bool { return r.Skill == f.skill(t, "Docker") }) {
		t.Error("typing a catalog skill's name did not require the catalog skill")
	}
	if !slices.ContainsFunc(snap.Plan.Steps, func(s learning.Step) bool { return s.Skill == custom && s.Generic }) {
		t.Error("the custom skill has no step in the plan")
	}

	// Adding the same name again, in another case, reuses the skill.
	edit.NewSkills = []NewSkill{{Name: "event sourcing", Target: learning.LevelIndependent}}
	snap, err = f.SaveGoal(ctx, f.id, snap.Profile.Version, edit)
	if err != nil {
		t.Fatalf("SaveGoal again: %v", err)
	}
	if len(snap.Profile.Custom) != 1 {
		t.Errorf("custom skills = %+v, want the one skill reused", snap.Profile.Custom)
	}
	if !slices.Contains(snap.Profile.Requirements, learning.Requirement{Skill: custom, Target: learning.LevelIndependent}) {
		t.Errorf("requirements = %+v, want the custom skill at Independent", snap.Profile.Requirements)
	}
}

func TestFailedEditChangesNothing(t *testing.T) {
	f, snap := newFixture(t)
	ctx := t.Context()

	edit := f.goal
	edit.Goal.Text = "Something else entirely"
	edit.Requirements = append(slices.Clone(f.goal.Requirements), learning.Requirement{Skill: "s:0", Target: learning.LevelGuided})

	_, err := f.SaveGoal(ctx, f.id, snap.Profile.Version, edit)
	if !errors.Is(err, learning.ErrUnknownSkill) {
		t.Fatalf("error = %v, want ErrUnknownSkill", err)
	}

	got, err := f.Load(ctx, f.id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Profile.Goal != f.goal.Goal || len(got.Profile.Requirements) != 3 || got.Profile.Version != snap.Profile.Version {
		t.Errorf("failed edit left goal %+v, %d requirements, version %d", got.Profile.Goal, len(got.Profile.Requirements), got.Profile.Version)
	}
}

func TestInputValidation(t *testing.T) {
	f, snap := newFixture(t)
	ctx := t.Context()
	v := snap.Profile.Version
	golang := f.skill(t, "Golang")

	tests := []struct {
		name      string
		do        func() error
		wantField string
	}{
		{"empty name", func() error { _, err := f.Create(ctx, "  "); return err }, "name"},
		{"long name", func() error {
			_, err := f.SaveProfile(ctx, f.id, v, ProfileEdit{Label: strings.Repeat("é", maxLabel+1)})
			return err
		}, "name"},
		{"session too long", func() error {
			_, err := f.SaveProfile(ctx, f.id, v, ProfileEdit{Label: "Sam", SessionMinutes: 600})
			return err
		}, "session length"},
		{"level out of range", func() error {
			_, err := f.SaveProfile(ctx, f.id, v, ProfileEdit{Label: "Sam", Assessments: []learning.Assessment{{Skill: golang, Level: 7}}})
			return err
		}, "level"},
		{"goal kind", func() error {
			_, err := f.SaveGoal(ctx, f.id, v, GoalEdit{Goal: Goal{Kind: "hobby"}})
			return err
		}, "goal kind"},
		{"target zero", func() error {
			_, err := f.SaveGoal(ctx, f.id, v, GoalEdit{Goal: Goal{Kind: learning.GoalStack}, Requirements: []learning.Requirement{{Skill: golang}}})
			return err
		}, "target level"},
		{"new skill without a name", func() error {
			_, err := f.SaveGoal(ctx, f.id, v, GoalEdit{Goal: Goal{Kind: learning.GoalStack}, NewSkills: []NewSkill{{Name: " ", Target: 1}}})
			return err
		}, "skill name"},
		{"advice without an exercise", func() error {
			_, err := f.AcceptAdvice(ctx, f.id, v, Advice{Step: stepPort, DoneWhen: "x", Reason: "y"})
			return err
		}, "exercise"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var fieldErr *FieldError
			if err := tt.do(); !errors.As(err, &fieldErr) {
				t.Fatalf("error = %v, want a *FieldError", err)
			}
			if fieldErr.Field != tt.wantField {
				t.Errorf("field = %q, want %q", fieldErr.Field, tt.wantField)
			}
		})
	}

	if got, err := f.Load(ctx, f.id); err != nil || got.Profile.Version != v {
		t.Errorf("rejected input changed the profile: version %d, err %v", got.Profile.Version, err)
	}
}

func TestUnknownProfile(t *testing.T) {
	f, _ := newFixture(t)
	ctx := t.Context()

	if _, err := f.Load(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("Load error = %v, want ErrNotFound", err)
	}
	if _, err := f.Complete(ctx, 999, 1, stepPort); !errors.Is(err, ErrNotFound) {
		t.Errorf("Complete error = %v, want ErrNotFound", err)
	}
}

func TestCancelledContext(t *testing.T) {
	f, _ := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := f.Load(ctx, f.id); !errors.Is(err, context.Canceled) {
		t.Errorf("Load error = %v, want context.Canceled", err)
	}
}

func TestOpenRefusesNewerSchema(t *testing.T) {
	f, _ := newFixture(t)
	if _, err := f.db.ExecContext(t.Context(), `PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	_, err := Open(t.Context(), f.path, f.lib)
	if err == nil || !strings.Contains(err.Error(), "schema version 99") {
		t.Errorf("Open error = %v, want it to name schema version 99", err)
	}
}

func TestInTxRollsBack(t *testing.T) {
	f, _ := newFixture(t)
	boom := errors.New("boom")

	_, err := f.inTx(t.Context(), func(tx *sql.Tx) (int, error) {
		if _, err := tx.ExecContext(t.Context(), `DELETE FROM profiles`); err != nil {
			t.Fatal(err)
		}
		return 0, boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want boom", err)
	}
	if _, err := f.Load(t.Context(), f.id); err != nil {
		t.Errorf("profile is gone after a rolled-back transaction: %v", err)
	}
}

func TestConcurrentEditsFromOneVersion(t *testing.T) {
	f, snap := newFixture(t)
	version := snap.Profile.Version
	edit := f.withoutSkill(t, "SQLite")

	const editors = 8
	errs := make(chan error, editors)
	for range editors {
		go func() {
			_, err := f.SaveGoal(t.Context(), f.id, version, edit)
			errs <- err
		}()
	}

	won := 0
	for range editors {
		switch err := <-errs; {
		case err == nil:
			won++
		case !errors.Is(err, ErrConflict):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d edits succeeded from one version, want exactly 1", won)
	}
}
