package learning

import (
	"errors"
	"fmt"
	"iter"
	"slices"
	"strings"
)

// GoalKind is what the learner is aiming at.
type GoalKind string

const (
	GoalRole    GoalKind = "role"
	GoalProject GoalKind = "project"
	GoalStack   GoalKind = "stack"
)

// Valid reports whether k is one of the defined kinds.
func (k GoalKind) Valid() bool {
	return k == GoalRole || k == GoalProject || k == GoalStack
}

// StepKey identifies an exercise for good. It stays the same when the
// exercise is reworded or reordered, so completion records survive
// re-planning. It changes only when the objective itself changes.
type StepKey string

// Exercise is one unit of practice with an observable finish line.
type Exercise struct {
	Key   StepKey
	Skill SkillID
	// Reaches is the level this exercise works towards. A learner already
	// at or above it skips the exercise.
	Reaches   Level
	Title     string
	Objective string
	Task      string
	DoneWhen  string
	Minutes   int
	// Needs lists exercises that must be finished first.
	Needs []StepKey
}

// TemplateRequirement is a skill a goal template asks for, and why.
type TemplateRequirement struct {
	Skill  SkillID
	Target Level
	Why    string
}

// Template is a starting set of requirements for a common goal. The
// learner edits the set after choosing it.
type Template struct {
	Key          string
	Kind         GoalKind
	Title        string
	Summary      string
	Requirements []TemplateRequirement
}

// Library is the catalog together with the authored exercises and goal
// templates. It is read-only after loading.
type Library struct {
	catalog   *Catalog
	exercises []Exercise // authored order, which is the default study order
	templates []Template
}

type rawLibrary struct {
	Templates []rawTemplate `json:"templates"`
	Exercises []rawExercise `json:"exercises"`
}

type rawTemplate struct {
	Key          string           `json:"key"`
	Kind         GoalKind         `json:"kind"`
	Title        string           `json:"title"`
	Summary      string           `json:"summary"`
	Requirements []rawRequirement `json:"requirements"`
}

type rawRequirement struct {
	Skill  string `json:"skill"`
	Target Level  `json:"target"`
	Why    string `json:"why"`
}

type rawExercise struct {
	Key       StepKey   `json:"key"`
	Skill     string    `json:"skill"`
	Reaches   Level     `json:"reaches"`
	Title     string    `json:"title"`
	Objective string    `json:"objective"`
	Task      string    `json:"task"`
	DoneWhen  string    `json:"done_when"`
	Minutes   int       `json:"minutes"`
	Needs     []StepKey `json:"needs"`
}

// Bounds on an authored exercise. A step longer than maxMinutes should be
// split, because the point is a path that fits short sessions.
const (
	minMinutes = 5
	maxMinutes = 60
)

// Default loads the skill graph and library that ship with the service.
func Default() (*Library, error) {
	catalog, err := LoadCatalog(skillsJSON)
	if err != nil {
		return nil, err
	}
	return LoadLibrary(catalog, libraryJSON)
}

// LoadLibrary decodes authored exercises and templates and checks them
// against the catalog. Skills are referred to by name in the data.
func LoadLibrary(catalog *Catalog, data []byte) (*Library, error) {
	raw, err := decodeStrict[rawLibrary](data)
	if err != nil {
		return nil, fmt.Errorf("decode library: %w", err)
	}

	lib := &Library{catalog: catalog}
	for _, r := range raw.Exercises {
		ex, err := lib.exercise(r)
		if err != nil {
			return nil, fmt.Errorf("exercise %q: %w", r.Key, err)
		}
		lib.exercises = append(lib.exercises, ex)
	}
	if err := lib.checkNeeds(); err != nil {
		return nil, err
	}

	for _, r := range raw.Templates {
		tpl, err := lib.template(r)
		if err != nil {
			return nil, fmt.Errorf("template %q: %w", r.Key, err)
		}
		lib.templates = append(lib.templates, tpl)
	}
	return lib, nil
}

func (l *Library) exercise(r rawExercise) (Exercise, error) {
	skill, ok := l.catalog.ByName(r.Skill)
	switch {
	case r.Key == "":
		return Exercise{}, errors.New("key is empty")
	case !ok:
		return Exercise{}, fmt.Errorf("skill %q: %w", r.Skill, ErrUnknownSkill)
	case r.Reaches < LevelGuided || !r.Reaches.Valid():
		return Exercise{}, fmt.Errorf("reaches %d: %w", r.Reaches, ErrInvalidLevel)
	case r.Minutes < minMinutes || r.Minutes > maxMinutes:
		return Exercise{}, fmt.Errorf("minutes %d outside %d to %d", r.Minutes, minMinutes, maxMinutes)
	case blank(r.Title, r.Objective, r.Task, r.DoneWhen):
		return Exercise{}, errors.New("title, objective, task and done_when are all required")
	}
	if _, dup := l.Exercise(r.Key); dup {
		return Exercise{}, errors.New("key is used twice")
	}
	return Exercise{
		Key:       r.Key,
		Skill:     skill.ID,
		Reaches:   r.Reaches,
		Title:     r.Title,
		Objective: r.Objective,
		Task:      r.Task,
		DoneWhen:  r.DoneWhen,
		Minutes:   r.Minutes,
		Needs:     r.Needs,
	}, nil
}

// checkNeeds verifies that every prerequisite exists and that the
// prerequisites can be satisfied in some order.
func (l *Library) checkNeeds() error {
	keys := make([]StepKey, len(l.exercises))
	needs := make(map[StepKey][]StepKey, len(l.exercises))
	for i, ex := range l.exercises {
		keys[i] = ex.Key
		needs[ex.Key] = ex.Needs
	}
	for _, ex := range l.exercises {
		for _, need := range ex.Needs {
			if _, ok := needs[need]; !ok {
				return fmt.Errorf("exercise %q needs unknown exercise %q", ex.Key, need)
			}
		}
	}
	if _, err := orderByDeps(keys, func(k StepKey) []StepKey { return needs[k] }); err != nil {
		return fmt.Errorf("exercise prerequisites: %w", err)
	}
	return nil
}

func (l *Library) template(r rawTemplate) (Template, error) {
	switch {
	case r.Key == "":
		return Template{}, errors.New("key is empty")
	case !r.Kind.Valid():
		return Template{}, fmt.Errorf("kind %q is not role, project or stack", r.Kind)
	case blank(r.Title, r.Summary):
		return Template{}, errors.New("title and summary are required")
	case len(r.Requirements) == 0:
		return Template{}, errors.New("no requirements")
	}
	if _, dup := l.Template(r.Key); dup {
		return Template{}, errors.New("key is used twice")
	}

	tpl := Template{Key: r.Key, Kind: r.Kind, Title: r.Title, Summary: r.Summary}
	for _, req := range r.Requirements {
		skill, ok := l.catalog.ByName(req.Skill)
		switch {
		case !ok:
			return Template{}, fmt.Errorf("skill %q: %w", req.Skill, ErrUnknownSkill)
		case req.Target < LevelGuided || !req.Target.Valid():
			return Template{}, fmt.Errorf("skill %q target %d: %w", req.Skill, req.Target, ErrInvalidLevel)
		case blank(req.Why):
			return Template{}, fmt.Errorf("skill %q has no reason", req.Skill)
		}
		if slices.ContainsFunc(tpl.Requirements, func(t TemplateRequirement) bool { return t.Skill == skill.ID }) {
			return Template{}, fmt.Errorf("skill %q is required twice", req.Skill)
		}
		tpl.Requirements = append(tpl.Requirements, TemplateRequirement{Skill: skill.ID, Target: req.Target, Why: req.Why})
	}
	return tpl, nil
}

func blank(fields ...string) bool {
	return slices.ContainsFunc(fields, func(s string) bool { return strings.TrimSpace(s) == "" })
}

// Catalog returns the skill graph the library was loaded against.
func (l *Library) Catalog() *Catalog { return l.catalog }

// Templates iterates over the goal templates in authored order.
func (l *Library) Templates() iter.Seq[Template] {
	return func(yield func(Template) bool) {
		for _, t := range l.templates {
			if !yield(t.clone()) {
				return
			}
		}
	}
}

// clone returns a copy that shares no memory with the library.
func (t Template) clone() Template {
	t.Requirements = slices.Clone(t.Requirements)
	return t
}

// Template returns the goal template with the given key.
func (l *Library) Template(key string) (Template, bool) {
	i := slices.IndexFunc(l.templates, func(t Template) bool { return t.Key == key })
	if i < 0 {
		return Template{}, false
	}
	return l.templates[i].clone(), true
}

// Exercise returns the authored exercise with the given key.
func (l *Library) Exercise(key StepKey) (Exercise, bool) {
	i := slices.IndexFunc(l.exercises, func(e Exercise) bool { return e.Key == key })
	if i < 0 {
		return Exercise{}, false
	}
	ex := l.exercises[i]
	ex.Needs = slices.Clone(ex.Needs)
	return ex, true
}
