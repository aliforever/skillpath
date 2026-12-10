package learning

import (
	"cmp"
	"fmt"
	"iter"
	"slices"
	"strings"
)

// Assessment is the learner's own rating of one skill.
type Assessment struct {
	Skill SkillID
	Level Level
	// Experience is a short note in the learner's words, such as "two
	// years of Express APIs". The plan ignores it; the advisor reads it.
	Experience string
}

// Requirement is a skill the goal needs, and the level it needs it at.
type Requirement struct {
	Skill  SkillID
	Target Level
}

// PlanInput is everything a plan is calculated from.
type PlanInput struct {
	Assessments  []Assessment
	Requirements []Requirement
	// Custom holds skills the learner defined, which requirements and
	// assessments may refer to alongside catalog skills.
	Custom []Skill
	// Completed lists finished steps. Keys that are not part of the plan
	// are ignored, so credit survives a requirement being removed and
	// later restored.
	Completed []StepKey
	// Promoted lists steps the learner chose to bring forward, most
	// important first. A promoted step still follows its prerequisites,
	// which are brought forward with it.
	Promoted []StepKey
	// SessionMinutes is how long the learner has for one sitting. Zero
	// means no limit.
	SessionMinutes int
}

// Gap compares what the learner has with what the goal needs for one skill.
type Gap struct {
	Skill Skill
	Have  Level
	Want  Level
}

// Missing reports whether the learner is below the level the goal needs.
func (g Gap) Missing() bool { return g.Have < g.Want }

// State says where a step stands.
type State string

const (
	// StateReady means the step can be started now.
	StateReady State = "ready"
	// StateBlocked means an unfinished prerequisite comes first.
	StateBlocked State = "blocked"
	// StateDone means the learner finished the step.
	StateDone State = "done"
)

// Step is an exercise placed in a plan.
type Step struct {
	Exercise
	SkillName string
	// Generic marks a step generated for a skill and level that has no
	// authored exercise.
	Generic bool
	State   State
	// BlockedBy lists the unfinished prerequisites of a blocked step.
	BlockedBy []StepKey
}

// Skip is an exercise left out because the learner is already past it.
type Skip struct {
	Exercise  Exercise
	SkillName string
	Have      Level
}

// Plan is the outcome of comparing a learner with a goal.
type Plan struct {
	// Gaps has one entry per requirement, in skill-name order.
	Gaps []Gap
	// Steps are the unfinished steps in the order to do them.
	Steps []Step
	// Done are the finished steps that still belong to the goal.
	Done []Step
	// Skipped are exercises the learner's own level makes unnecessary.
	Skipped []Skip

	sessionMinutes int
}

// Build calculates the plan for a learner. The result depends only on the
// input: the same input always gives the same steps in the same order.
func (l *Library) Build(in PlanInput) (Plan, error) {
	have, err := l.levels(in)
	if err != nil {
		return Plan{}, err
	}
	gaps, err := l.gaps(in, have)
	if err != nil {
		return Plan{}, err
	}

	plan := Plan{Gaps: gaps, sessionMinutes: in.SessionMinutes}
	want := make(map[SkillID]Gap, len(gaps))
	for _, g := range gaps {
		want[g.Skill.ID] = g
	}

	// Authored exercises come first, in library order, so that the
	// default study order is the one the author intended.
	var steps []Step
	for _, ex := range l.exercises {
		ex.Needs = slices.Clone(ex.Needs) // the plan owns its copy
		g, required := want[ex.Skill]
		switch {
		case !required || ex.Reaches > g.Want:
			continue
		case ex.Reaches <= g.Have:
			plan.Skipped = append(plan.Skipped, Skip{Exercise: ex, SkillName: g.Skill.Name, Have: g.Have})
		default:
			steps = append(steps, Step{Exercise: ex, SkillName: g.Skill.Name})
		}
	}
	for _, g := range gaps {
		for lvl := g.Have + 1; lvl <= g.Want; lvl++ {
			if l.authored(g.Skill.ID, lvl) {
				continue
			}
			ex := genericExercise(g.Skill, lvl)
			for _, s := range steps {
				if s.Skill == g.Skill.ID && s.Reaches < lvl {
					ex.Needs = append(ex.Needs, s.Key)
				}
			}
			steps = append(steps, Step{Exercise: ex, SkillName: g.Skill.Name, Generic: true})
		}
	}

	byKey := make(map[StepKey]Step, len(steps))
	open := make(map[StepKey]bool, len(steps))
	for _, s := range steps {
		byKey[s.Key] = s
		open[s.Key] = !slices.Contains(in.Completed, s.Key)
	}

	// Preference order: each promoted step with the prerequisites it is
	// still waiting for, then everything else as listed.
	var preferred []StepKey
	queued := make(map[StepKey]bool, len(steps))
	var prefer func(StepKey)
	prefer = func(k StepKey) {
		if !open[k] || queued[k] {
			return
		}
		queued[k] = true
		for _, need := range byKey[k].Needs {
			prefer(need)
		}
		preferred = append(preferred, k)
	}
	for _, k := range in.Promoted {
		prefer(k)
	}
	for _, s := range steps {
		if open[s.Key] && !queued[s.Key] {
			preferred = append(preferred, s.Key)
		}
	}
	ordered, err := orderByDeps(preferred, func(k StepKey) []StepKey { return byKey[k].Needs })
	if err != nil {
		return Plan{}, fmt.Errorf("order steps: %w", err)
	}

	for _, k := range ordered {
		s := byKey[k]
		s.State = StateReady
		for _, need := range s.Needs {
			if open[need] {
				s.State = StateBlocked
				s.BlockedBy = append(s.BlockedBy, need)
			}
		}
		plan.Steps = append(plan.Steps, s)
	}
	for _, s := range steps {
		if !open[s.Key] {
			s.State = StateDone
			plan.Done = append(plan.Done, s)
		}
	}
	return plan, nil
}

// levels returns the learner's assessed level per skill.
func (l *Library) levels(in PlanInput) (map[SkillID]Level, error) {
	have := make(map[SkillID]Level, len(in.Assessments))
	for _, a := range in.Assessments {
		skill, err := l.resolve(a.Skill, in.Custom)
		if err != nil {
			return nil, fmt.Errorf("assessment: %w", err)
		}
		if !a.Level.Valid() {
			return nil, fmt.Errorf("assessment of %s at %d: %w", skill.Name, a.Level, ErrInvalidLevel)
		}
		if _, dup := have[a.Skill]; dup {
			return nil, fmt.Errorf("assessment of %s: %w", skill.Name, ErrDuplicateSkill)
		}
		have[a.Skill] = a.Level
	}
	return have, nil
}

// gaps returns one gap per requirement, in skill-name order.
func (l *Library) gaps(in PlanInput, have map[SkillID]Level) ([]Gap, error) {
	gaps := make([]Gap, 0, len(in.Requirements))
	seen := make(map[SkillID]bool, len(in.Requirements))
	for _, r := range in.Requirements {
		skill, err := l.resolve(r.Skill, in.Custom)
		if err != nil {
			return nil, fmt.Errorf("requirement: %w", err)
		}
		if r.Target < LevelGuided || !r.Target.Valid() {
			return nil, fmt.Errorf("requirement for %s at %d: %w", skill.Name, r.Target, ErrInvalidLevel)
		}
		if seen[r.Skill] {
			return nil, fmt.Errorf("requirement for %s: %w", skill.Name, ErrDuplicateSkill)
		}
		seen[r.Skill] = true
		gaps = append(gaps, Gap{Skill: skill, Have: have[r.Skill], Want: r.Target})
	}
	slices.SortFunc(gaps, func(a, b Gap) int { return compareSkills(a.Skill, b.Skill) })
	return gaps, nil
}

// resolve finds a skill in the catalog or among the learner's own.
func (l *Library) resolve(id SkillID, custom []Skill) (Skill, error) {
	if s, ok := l.catalog.Skill(id); ok {
		return s, nil
	}
	if i := slices.IndexFunc(custom, func(s Skill) bool { return s.ID == id }); i >= 0 {
		return custom[i], nil
	}
	return Skill{}, fmt.Errorf("%s: %w", id, ErrUnknownSkill)
}

// authored reports whether the library has an exercise that takes the
// skill to exactly this level.
func (l *Library) authored(skill SkillID, lvl Level) bool {
	return slices.ContainsFunc(l.exercises, func(e Exercise) bool {
		return e.Skill == skill && e.Reaches == lvl
	})
}

// genericExercise is the fallback for a skill and level nobody has written
// an exercise for. It names a concrete deliverable so that "done" is still
// something the learner can check.
func genericExercise(skill Skill, lvl Level) Exercise {
	ex := Exercise{
		Key:     StepKey(fmt.Sprintf("generic.%s.l%d.v1", skill.ID, lvl)),
		Skill:   skill.ID,
		Reaches: lvl,
	}
	switch lvl {
	case LevelGuided:
		ex.Title = "Get something running with " + skill.Name
		ex.Objective = "Finish one scoped task in " + skill.Name + " with a guide open."
		ex.Task = "Follow the official getting-started guide for " + skill.Name + " until you have something running. Write down three things that differ from tools you already know."
		ex.DoneWhen = "You ran the result yourself and have the three differences written down."
		ex.Minutes = 30
	case LevelIndependent:
		ex.Title = "Use " + skill.Name + " without a guide"
		ex.Objective = "Build with " + skill.Name + " from reference documentation alone."
		ex.Task = "Close the tutorials and build one small feature for your goal with " + skill.Name + ". Look things up only in reference documentation."
		ex.DoneWhen = "The feature works and you can explain every part of it without notes."
		ex.Minutes = 45
	default:
		ex.Title = "Diagnose and adapt " + skill.Name
		ex.Objective = "Find faults in " + skill.Name + " from their symptoms and weigh a design change."
		ex.Task = "Break your " + skill.Name + " work on purpose in two different ways and find each cause from the symptoms alone. Then change one design choice and note what it costs."
		ex.DoneWhen = "Both faults are fixed and the trade-off of your change is written down."
		ex.Minutes = 60
	}
	return ex
}

// Fits reports whether the step can be finished in a sitting of the given
// length. Zero minutes means no limit.
func (s Step) Fits(minutes int) bool { return minutes <= 0 || s.Minutes <= minutes }

// Ready iterates over the steps that can be started now, in plan order.
func (p Plan) Ready() iter.Seq[Step] {
	return func(yield func(Step) bool) {
		for _, s := range p.Steps {
			if s.State == StateReady && !yield(s) {
				return
			}
		}
	}
}

// Next returns the step to work on now: the first ready step that fits the
// learner's session, or the first ready step when none fits. It reports
// false when nothing is left to do.
func (p Plan) Next() (Step, bool) {
	var first Step
	found := false
	for s := range p.Ready() {
		if s.Fits(p.sessionMinutes) {
			return s, true
		}
		if !found {
			first, found = s, true
		}
	}
	return first, found
}

// Step returns the unfinished step with the given key.
func (p Plan) Step(key StepKey) (Step, bool) {
	i := slices.IndexFunc(p.Steps, func(s Step) bool { return s.Key == key })
	if i < 0 {
		return Step{}, false
	}
	return p.Steps[i], true
}

// SessionMinutes is the sitting length the plan was built for. Zero means
// no limit.
func (p Plan) SessionMinutes() int { return p.sessionMinutes }

// RemainingMinutes is the estimated effort of the unfinished steps.
func (p Plan) RemainingMinutes() int {
	total := 0
	for _, s := range p.Steps {
		total += s.Minutes
	}
	return total
}

// StepRef names a step in a change report.
type StepRef struct {
	Key   StepKey
	Title string
}

// Changes describes how a plan differs from the one before it.
type Changes struct {
	// Added are steps that are new to the learner.
	Added []StepRef
	// Removed are unfinished steps the goal no longer asks for.
	Removed []StepRef
	// Completed are steps that were open before and are done now.
	Completed []StepRef
	// Reopened are steps that were done before and are open again.
	Reopened []StepRef
	// Reordered reports that steps present in both plans changed order.
	Reordered bool
}

// Empty reports whether nothing changed.
func (c Changes) Empty() bool {
	return len(c.Added) == 0 && len(c.Removed) == 0 && len(c.Completed) == 0 && len(c.Reopened) == 0 && !c.Reordered
}

// Diff reports what changed between two plans of the same learner.
func Diff(before, after Plan) Changes {
	var c Changes

	wasOpen := make(map[StepKey]bool, len(before.Steps))
	for _, s := range before.Steps {
		wasOpen[s.Key] = true
	}
	wasDone := make(map[StepKey]bool, len(before.Done))
	for _, s := range before.Done {
		wasDone[s.Key] = true
	}
	isOpen := make(map[StepKey]bool, len(after.Steps))
	for _, s := range after.Steps {
		isOpen[s.Key] = true
		switch {
		case wasDone[s.Key]:
			c.Reopened = append(c.Reopened, StepRef{s.Key, s.Title})
		case !wasOpen[s.Key]:
			c.Added = append(c.Added, StepRef{s.Key, s.Title})
		}
	}
	isDone := make(map[StepKey]bool, len(after.Done))
	for _, s := range after.Done {
		isDone[s.Key] = true
	}

	var keptBefore, keptAfter []StepKey
	for _, s := range before.Steps {
		switch {
		case isOpen[s.Key]:
			keptBefore = append(keptBefore, s.Key)
		case isDone[s.Key]:
			c.Completed = append(c.Completed, StepRef{s.Key, s.Title})
		default:
			c.Removed = append(c.Removed, StepRef{s.Key, s.Title})
		}
	}
	for _, s := range after.Steps {
		if wasOpen[s.Key] {
			keptAfter = append(keptAfter, s.Key)
		}
	}
	c.Reordered = !slices.Equal(keptBefore, keptAfter)

	byTitle := func(a, b StepRef) int {
		return cmp.Or(strings.Compare(a.Title, b.Title), cmp.Compare(a.Key, b.Key))
	}
	slices.SortFunc(c.Added, byTitle)
	slices.SortFunc(c.Removed, byTitle)
	slices.SortFunc(c.Completed, byTitle)
	slices.SortFunc(c.Reopened, byTitle)
	return c
}
