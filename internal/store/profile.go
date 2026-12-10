package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/aliforever/skillpath/internal/learning"
)

// Goal is what the learner is working towards, in their words.
type Goal struct {
	Kind learning.GoalKind
	Text string
	// Template is the key of the goal template the requirements started
	// from, or empty when the learner started from nothing.
	Template string
}

// Completion records a finished step.
type Completion struct {
	Step  learning.StepKey
	Title string
	At    time.Time
}

// Advice is a suggestion the learner accepted for one step.
type Advice struct {
	Step learning.StepKey
	// Promote asks for the step to be brought forward in the plan.
	Promote  bool
	Exercise string
	DoneWhen string
	Reason   string
	// Version is the profile version the advice was accepted at. It is
	// set by the store.
	Version int64
}

// Revision records one edit that changed the plan.
type Revision struct {
	Version          int64
	At               time.Time
	Reason           string
	Changes          learning.Changes
	RemainingMinutes int
}

// Profile is everything stored about one learner.
type Profile struct {
	ID             int64
	Version        int64
	Label          string
	Goal           Goal
	SessionMinutes int
	Assessments    []learning.Assessment
	Requirements   []learning.Requirement
	Custom         []learning.Skill
	// Completions are in the order the steps were finished. They include
	// steps that are no longer part of the plan.
	Completions []Completion
	// Advice is ordered newest first.
	Advice []Advice
}

// PlanInput returns the profile as input to the plan calculation.
func (p Profile) PlanInput() learning.PlanInput {
	in := learning.PlanInput{
		Assessments:    p.Assessments,
		Requirements:   p.Requirements,
		Custom:         p.Custom,
		SessionMinutes: p.SessionMinutes,
	}
	for _, c := range p.Completions {
		in.Completed = append(in.Completed, c.Step)
	}
	for _, a := range p.Advice {
		if a.Promote {
			in.Promoted = append(in.Promoted, a.Step)
		}
	}
	return in
}

// AdviceFor returns the advice the learner accepted for a step.
func (p Profile) AdviceFor(step learning.StepKey) (Advice, bool) {
	i := slices.IndexFunc(p.Advice, func(a Advice) bool { return a.Step == step })
	if i < 0 {
		return Advice{}, false
	}
	return p.Advice[i], true
}

// Completed reports whether the learner finished the step.
func (p Profile) Completed(step learning.StepKey) bool {
	return slices.ContainsFunc(p.Completions, func(c Completion) bool { return c.Step == step })
}

// Snapshot is a profile with the plan calculated from it and its most
// recent revisions, newest first.
type Snapshot struct {
	Profile   Profile
	Plan      learning.Plan
	Revisions []Revision
}

// Summary identifies a profile in a list.
type Summary struct {
	ID       int64
	Label    string
	GoalText string
}

// maxRevisions is how many revisions a snapshot carries.
const maxRevisions = 20

// Load returns the profile with the given ID.
func (s *Store) Load(ctx context.Context, id int64) (Snapshot, error) {
	return s.inTx(ctx, func(tx *sql.Tx) (Snapshot, error) {
		return s.load(ctx, tx, id)
	})
}

// Profiles lists all profiles, oldest first.
func (s *Store) Profiles(ctx context.Context) ([]Summary, error) {
	return s.inTx(ctx, func(tx *sql.Tx) ([]Summary, error) {
		return queryAll(ctx, tx, `SELECT id, label, goal_text FROM profiles ORDER BY id`, nil,
			func(rows *sql.Rows) (Summary, error) {
				var sum Summary
				err := rows.Scan(&sum.ID, &sum.Label, &sum.GoalText)
				return sum, err
			})
	})
}

func (s *Store) load(ctx context.Context, tx *sql.Tx, id int64) (Snapshot, error) {
	p := Profile{ID: id}
	err := tx.QueryRowContext(ctx,
		`SELECT version, label, goal_kind, goal_text, template_key, session_minutes FROM profiles WHERE id = ?`, id,
	).Scan(&p.Version, &p.Label, &p.Goal.Kind, &p.Goal.Text, &p.Goal.Template, &p.SessionMinutes)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, fmt.Errorf("profile %d: %w", id, ErrNotFound)
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("load profile %d: %w", id, err)
	}

	args := []any{id}
	p.Assessments, err = queryAll(ctx, tx,
		`SELECT skill_id, level, experience FROM assessments WHERE profile_id = ? ORDER BY skill_id`, args,
		func(rows *sql.Rows) (a learning.Assessment, err error) {
			err = rows.Scan(&a.Skill, &a.Level, &a.Experience)
			return a, err
		})
	if err != nil {
		return Snapshot{}, fmt.Errorf("load assessments: %w", err)
	}
	p.Requirements, err = queryAll(ctx, tx,
		`SELECT skill_id, target FROM requirements WHERE profile_id = ? ORDER BY skill_id`, args,
		func(rows *sql.Rows) (r learning.Requirement, err error) {
			err = rows.Scan(&r.Skill, &r.Target)
			return r, err
		})
	if err != nil {
		return Snapshot{}, fmt.Errorf("load requirements: %w", err)
	}
	p.Custom, err = queryAll(ctx, tx,
		`SELECT id, name FROM custom_skills WHERE profile_id = ? ORDER BY id`, args, scanCustomSkill)
	if err != nil {
		return Snapshot{}, fmt.Errorf("load custom skills: %w", err)
	}
	p.Completions, err = queryAll(ctx, tx,
		`SELECT step_key, title, completed_at FROM completions WHERE profile_id = ? ORDER BY completed_at, step_key`, args,
		func(rows *sql.Rows) (c Completion, err error) {
			var at string
			if err := rows.Scan(&c.Step, &c.Title, &at); err != nil {
				return c, err
			}
			c.At, err = time.Parse(time.RFC3339, at)
			return c, err
		})
	if err != nil {
		return Snapshot{}, fmt.Errorf("load completions: %w", err)
	}
	p.Advice, err = queryAll(ctx, tx,
		`SELECT step_key, promoted, exercise, done_when, reason, accepted_version FROM advice
		 WHERE profile_id = ? ORDER BY accepted_version DESC, step_key`, args,
		func(rows *sql.Rows) (a Advice, err error) {
			err = rows.Scan(&a.Step, &a.Promote, &a.Exercise, &a.DoneWhen, &a.Reason, &a.Version)
			return a, err
		})
	if err != nil {
		return Snapshot{}, fmt.Errorf("load advice: %w", err)
	}
	revisions, err := queryAll(ctx, tx,
		`SELECT version, created_at, reason, changes, remaining_minutes FROM revisions
		 WHERE profile_id = ? ORDER BY version DESC LIMIT ?`, []any{id, maxRevisions},
		func(rows *sql.Rows) (r Revision, err error) {
			var at, changes string
			if err := rows.Scan(&r.Version, &at, &r.Reason, &changes, &r.RemainingMinutes); err != nil {
				return r, err
			}
			if r.At, err = time.Parse(time.RFC3339, at); err != nil {
				return r, err
			}
			err = json.Unmarshal([]byte(changes), &r.Changes)
			return r, err
		})
	if err != nil {
		return Snapshot{}, fmt.Errorf("load revisions: %w", err)
	}

	plan, err := s.lib.Build(p.PlanInput())
	if err != nil {
		return Snapshot{}, fmt.Errorf("plan for profile %d: %w", id, err)
	}
	return Snapshot{Profile: p, Plan: plan, Revisions: revisions}, nil
}

// scanCustomSkill reads one learner-defined skill from an id, name row.
func scanCustomSkill(rows *sql.Rows) (learning.Skill, error) {
	var (
		n    int64
		name string
	)
	err := rows.Scan(&n, &name)
	return learning.Skill{ID: customSkillID(n), Name: name}, err
}

// queryAll runs a query and collects one T per row.
func queryAll[T any](ctx context.Context, tx *sql.Tx, query string, args []any, scan func(*sql.Rows) (T, error)) ([]T, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func customSkillID(n int64) learning.SkillID {
	return learning.CustomID(strconv.FormatInt(n, 10))
}
