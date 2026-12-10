package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/aliforever/skillpath/internal/learning"
)

// Limits on learner-supplied text, in characters.
const (
	maxLabel      = 80
	maxGoalText   = 500
	maxExperience = 300
	maxSkillName  = 60
	maxAdviceText = 1200
	maxMinutes    = 240
)

// ProfileEdit replaces who the learner is: their label, session length
// and the full set of assessments.
type ProfileEdit struct {
	Label          string
	SessionMinutes int
	Assessments    []learning.Assessment
}

// NewSkill is a skill the learner adds to the goal by name. A name that
// matches a catalog skill uses that skill.
type NewSkill struct {
	Name   string
	Target learning.Level
}

// GoalEdit replaces the goal and the full set of requirements.
type GoalEdit struct {
	Goal         Goal
	Requirements []learning.Requirement
	NewSkills    []NewSkill
}

// Create adds a profile with no skills and no goal.
func (s *Store) Create(ctx context.Context, label string) (Snapshot, error) {
	label = strings.TrimSpace(label)
	if err := checkText("name", label, maxLabel, true); err != nil {
		return Snapshot{}, err
	}
	return s.inTx(ctx, func(tx *sql.Tx) (Snapshot, error) {
		res, err := tx.ExecContext(ctx, `INSERT INTO profiles (label, created_at) VALUES (?, ?)`, label, stamp(s.now()))
		if err != nil {
			return Snapshot{}, fmt.Errorf("create profile: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return Snapshot{}, fmt.Errorf("create profile: %w", err)
		}
		return s.load(ctx, tx, id)
	})
}

// SaveProfile stores the learner's label, session length and assessments.
// version is the profile version the edit was made against.
func (s *Store) SaveProfile(ctx context.Context, id, version int64, edit ProfileEdit) (Snapshot, error) {
	edit.Label = strings.TrimSpace(edit.Label)
	if err := checkText("name", edit.Label, maxLabel, true); err != nil {
		return Snapshot{}, err
	}
	if edit.SessionMinutes < 0 || edit.SessionMinutes > maxMinutes {
		return Snapshot{}, &FieldError{"session length", fmt.Sprintf("must be between 0 and %d minutes", maxMinutes)}
	}
	edit.Assessments = slices.Clone(edit.Assessments) // the caller's slice stays as it was
	for i := range edit.Assessments {
		a := &edit.Assessments[i]
		a.Experience = strings.TrimSpace(a.Experience)
		if !a.Level.Valid() {
			return Snapshot{}, &FieldError{"level", "is not one of the four levels"}
		}
		if err := checkText("experience", a.Experience, maxExperience, false); err != nil {
			return Snapshot{}, err
		}
	}

	return s.edit(ctx, id, version, func(tx *sql.Tx, _ Snapshot) (string, error) {
		if _, err := tx.ExecContext(ctx,
			`UPDATE profiles SET label = ?, session_minutes = ? WHERE id = ?`, edit.Label, edit.SessionMinutes, id); err != nil {
			return "", fmt.Errorf("update profile: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM assessments WHERE profile_id = ?`, id); err != nil {
			return "", fmt.Errorf("clear assessments: %w", err)
		}
		for _, a := range edit.Assessments {
			if a.Level == learning.LevelNew && a.Experience == "" {
				continue // says nothing, so there is nothing to keep
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO assessments (profile_id, skill_id, level, experience) VALUES (?, ?, ?, ?)
				 ON CONFLICT (profile_id, skill_id) DO UPDATE SET level = excluded.level, experience = excluded.experience`,
				id, a.Skill, a.Level, a.Experience); err != nil {
				return "", fmt.Errorf("save assessment of %s: %w", a.Skill, err)
			}
		}
		return "Profile updated", nil
	})
}

// SaveGoal stores the goal and its requirements.
func (s *Store) SaveGoal(ctx context.Context, id, version int64, edit GoalEdit) (Snapshot, error) {
	edit.Goal.Text = strings.TrimSpace(edit.Goal.Text)
	if !edit.Goal.Kind.Valid() {
		return Snapshot{}, &FieldError{"goal kind", "must be role, project or stack"}
	}
	if err := checkText("goal", edit.Goal.Text, maxGoalText, false); err != nil {
		return Snapshot{}, err
	}
	for _, r := range edit.Requirements {
		if err := checkTarget(r.Target); err != nil {
			return Snapshot{}, err
		}
	}
	edit.NewSkills = slices.Clone(edit.NewSkills) // the caller's slice stays as it was
	for i := range edit.NewSkills {
		n := &edit.NewSkills[i]
		n.Name = strings.Join(strings.Fields(n.Name), " ")
		if err := checkText("skill name", n.Name, maxSkillName, true); err != nil {
			return Snapshot{}, err
		}
		if err := checkTarget(n.Target); err != nil {
			return Snapshot{}, err
		}
	}

	return s.edit(ctx, id, version, func(tx *sql.Tx, _ Snapshot) (string, error) {
		if _, err := tx.ExecContext(ctx,
			`UPDATE profiles SET goal_kind = ?, goal_text = ?, template_key = ? WHERE id = ?`,
			edit.Goal.Kind, edit.Goal.Text, edit.Goal.Template, id); err != nil {
			return "", fmt.Errorf("update goal: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM requirements WHERE profile_id = ?`, id); err != nil {
			return "", fmt.Errorf("clear requirements: %w", err)
		}

		requirements := slices.Clone(edit.Requirements)
		for _, n := range edit.NewSkills {
			skill, err := s.skillByName(ctx, tx, id, n.Name)
			if err != nil {
				return "", err
			}
			requirements = append(requirements, learning.Requirement{Skill: skill, Target: n.Target})
		}
		for _, r := range requirements {
			// A skill named twice keeps the target given last.
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO requirements (profile_id, skill_id, target) VALUES (?, ?, ?)
				 ON CONFLICT (profile_id, skill_id) DO UPDATE SET target = excluded.target`,
				id, r.Skill, r.Target); err != nil {
				return "", fmt.Errorf("save requirement for %s: %w", r.Skill, err)
			}
		}
		return "Goal updated", nil
	})
}

// skillByName returns the catalog skill with the given name, or the
// learner's own skill of that name, creating it when it is new.
func (s *Store) skillByName(ctx context.Context, tx *sql.Tx, profileID int64, name string) (learning.SkillID, error) {
	if skill, ok := s.lib.Catalog().ByName(name); ok {
		return skill.ID, nil
	}
	// The comparison is done here because SQLite's NOCASE only folds
	// ASCII, and "Écriture" and "écriture" are one skill to a learner.
	own, err := queryAll(ctx, tx, `SELECT id, name FROM custom_skills WHERE profile_id = ? ORDER BY id`, []any{profileID}, scanCustomSkill)
	if err != nil {
		return "", fmt.Errorf("add skill %q: %w", name, err)
	}
	if i := slices.IndexFunc(own, func(s learning.Skill) bool { return strings.EqualFold(s.Name, name) }); i >= 0 {
		return own[i].ID, nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO custom_skills (profile_id, name) VALUES (?, ?)`, profileID, name)
	if err != nil {
		return "", fmt.Errorf("add skill %q: %w", name, err)
	}
	n, err := res.LastInsertId()
	if err != nil {
		return "", fmt.Errorf("add skill %q: %w", name, err)
	}
	return customSkillID(n), nil
}

// Complete marks a ready step as finished. Completing a step that is
// already finished succeeds without changing anything, whatever version
// the caller holds, so a repeated click is harmless.
func (s *Store) Complete(ctx context.Context, id, version int64, step learning.StepKey) (Snapshot, error) {
	return s.inTx(ctx, func(tx *sql.Tx) (Snapshot, error) {
		before, err := s.load(ctx, tx, id)
		if err != nil {
			return Snapshot{}, err
		}
		if before.Profile.Completed(step) {
			return before, nil
		}
		return s.revise(ctx, tx, before, version, func() (string, error) {
			st, ok := before.Plan.Step(step)
			if !ok || st.State != learning.StateReady {
				return "", fmt.Errorf("complete %s: %w", step, ErrNotReady)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO completions (profile_id, step_key, title, completed_at) VALUES (?, ?, ?, ?)`,
				id, step, st.Title, stamp(s.now())); err != nil {
				return "", fmt.Errorf("record completion: %w", err)
			}
			return fmt.Sprintf("Completed %q", st.Title), nil
		})
	})
}

// Reopen withdraws a completion. Reopening a step that is not finished
// succeeds without changing anything.
func (s *Store) Reopen(ctx context.Context, id, version int64, step learning.StepKey) (Snapshot, error) {
	return s.inTx(ctx, func(tx *sql.Tx) (Snapshot, error) {
		before, err := s.load(ctx, tx, id)
		if err != nil {
			return Snapshot{}, err
		}
		i := slices.IndexFunc(before.Profile.Completions, func(c Completion) bool { return c.Step == step })
		if i < 0 {
			return before, nil
		}
		return s.revise(ctx, tx, before, version, func() (string, error) {
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM completions WHERE profile_id = ? AND step_key = ?`, id, step); err != nil {
				return "", fmt.Errorf("withdraw completion: %w", err)
			}
			return fmt.Sprintf("Reopened %q", before.Profile.Completions[i].Title), nil
		})
	})
}

// AcceptAdvice stores advice the learner chose to apply to a ready step.
// It is refused when the step is no longer ready, because the plan may
// have changed since the advice was given. A step that was brought forward
// stays forward when later advice only rewrites its exercise.
func (s *Store) AcceptAdvice(ctx context.Context, id, version int64, advice Advice) (Snapshot, error) {
	advice.Exercise = strings.TrimSpace(advice.Exercise)
	advice.DoneWhen = strings.TrimSpace(advice.DoneWhen)
	advice.Reason = strings.TrimSpace(advice.Reason)
	for _, f := range []struct{ name, text string }{
		{"exercise", advice.Exercise},
		{"finish line", advice.DoneWhen},
		{"reason", advice.Reason},
	} {
		if err := checkText(f.name, f.text, maxAdviceText, true); err != nil {
			return Snapshot{}, err
		}
	}

	return s.edit(ctx, id, version, func(tx *sql.Tx, before Snapshot) (string, error) {
		st, ok := before.Plan.Step(advice.Step)
		if !ok || st.State != learning.StateReady {
			return "", fmt.Errorf("apply advice to %s: %w", advice.Step, ErrNotReady)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO advice (profile_id, step_key, promoted, exercise, done_when, reason, accepted_version)
			 VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (profile_id, step_key) DO UPDATE SET
			     promoted = max(promoted, excluded.promoted), exercise = excluded.exercise, done_when = excluded.done_when,
			     reason = excluded.reason, accepted_version = excluded.accepted_version`,
			id, advice.Step, advice.Promote, advice.Exercise, advice.DoneWhen, advice.Reason, version+1); err != nil {
			return "", fmt.Errorf("save advice: %w", err)
		}
		if advice.Promote {
			return fmt.Sprintf("Advisor moved %q forward", st.Title), nil
		}
		return fmt.Sprintf("Advisor tailored %q", st.Title), nil
	})
}

// edit loads the profile and revises it in one transaction.
func (s *Store) edit(ctx context.Context, id, version int64, apply func(tx *sql.Tx, before Snapshot) (string, error)) (Snapshot, error) {
	return s.inTx(ctx, func(tx *sql.Tx) (Snapshot, error) {
		before, err := s.load(ctx, tx, id)
		if err != nil {
			return Snapshot{}, err
		}
		return s.revise(ctx, tx, before, version, func() (string, error) { return apply(tx, before) })
	})
}

// revise is the one path by which a profile changes. It refuses a stale
// version, applies the change, moves the version on, recalculates the plan
// and records a revision when the plan differs. apply returns the reason
// to record. Any error leaves the profile untouched, including a change
// that would make the plan impossible to calculate.
func (s *Store) revise(ctx context.Context, tx *sql.Tx, before Snapshot, version int64, apply func() (string, error)) (Snapshot, error) {
	id := before.Profile.ID
	if before.Profile.Version != version {
		return Snapshot{}, fmt.Errorf("profile %d is at version %d, edit was made against %d: %w",
			id, before.Profile.Version, version, ErrConflict)
	}
	reason, err := apply()
	if err != nil {
		return Snapshot{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE profiles SET version = version + 1 WHERE id = ?`, id); err != nil {
		return Snapshot{}, fmt.Errorf("advance version: %w", err)
	}

	after, err := s.load(ctx, tx, id)
	if err != nil {
		return Snapshot{}, err
	}
	changes := learning.Diff(before.Plan, after.Plan)
	if changes.Empty() {
		return after, nil
	}

	rev := Revision{
		Version:          after.Profile.Version,
		At:               s.now().UTC().Round(0),
		Reason:           reason,
		Changes:          changes,
		RemainingMinutes: after.Plan.RemainingMinutes(),
	}
	encoded, err := json.Marshal(changes)
	if err != nil {
		return Snapshot{}, fmt.Errorf("encode changes: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO revisions (profile_id, version, created_at, reason, changes, remaining_minutes) VALUES (?, ?, ?, ?, ?, ?)`,
		id, rev.Version, stamp(rev.At), rev.Reason, string(encoded), rev.RemainingMinutes); err != nil {
		return Snapshot{}, fmt.Errorf("record revision: %w", err)
	}
	after.Revisions = slices.Insert(after.Revisions, 0, rev)
	if len(after.Revisions) > maxRevisions {
		after.Revisions = after.Revisions[:maxRevisions]
	}
	return after, nil
}

func checkText(field, text string, limit int, required bool) error {
	switch {
	case required && text == "":
		return &FieldError{field, "is required"}
	case utf8.RuneCountInString(text) > limit:
		return &FieldError{field, fmt.Sprintf("must be at most %d characters", limit)}
	}
	return nil
}

func checkTarget(target learning.Level) error {
	if target < learning.LevelGuided || !target.Valid() {
		return &FieldError{"target level", "must be Guided, Independent or Fluent"}
	}
	return nil
}
