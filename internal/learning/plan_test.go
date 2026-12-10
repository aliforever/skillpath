package learning

import (
	"errors"
	"slices"
	"testing"
)

const (
	stepPort    StepKey = "go.basics.port-a-function.v1"
	stepErrors  StepKey = "go.errors.return-and-wrap.v1"
	stepServe   StepKey = "go.http.fixed-json.v1"
	stepTest    StepKey = "go.http.test-a-handler.v1"
	stepAccept  StepKey = "go.http.accept-json.v1"
	stepSketch  StepKey = "rest.design.resource-table.v1"
	stepShape   StepKey = "rest.errors.one-shape.v1"
	stepTable   StepKey = "sqlite.table.create-and-query.v1"
	stepPersist StepKey = "sqlite.go.persist-a-task.v1"
	stepImage   StepKey = "docker.image.small-service.v1"
)

func skillID(t *testing.T, lib *Library, name string) SkillID {
	t.Helper()
	s, ok := lib.Catalog().ByName(name)
	if !ok {
		t.Fatalf("skill %q is not in the catalog", name)
	}
	return s.ID
}

// flagship is the input used in the demo: someone with REST experience
// who wants to build a Go API backed by SQLite.
func flagship(t *testing.T, lib *Library) PlanInput {
	t.Helper()
	tpl, ok := lib.Template("go-api-sqlite")
	if !ok {
		t.Fatal("template go-api-sqlite is missing")
	}
	in := PlanInput{
		Assessments:    []Assessment{{Skill: skillID(t, lib, "REST API"), Level: LevelIndependent}},
		SessionMinutes: 20,
	}
	for _, r := range tpl.Requirements {
		in.Requirements = append(in.Requirements, Requirement{Skill: r.Skill, Target: r.Target})
	}
	return in
}

func mustBuild(t *testing.T, lib *Library, in PlanInput) Plan {
	t.Helper()
	plan, err := lib.Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return plan
}

func stepKeys(steps []Step) []StepKey {
	keys := make([]StepKey, len(steps))
	for i, s := range steps {
		keys[i] = s.Key
	}
	return keys
}

func TestBuildFlagshipPlan(t *testing.T) {
	lib := defaultLibrary(t)
	plan := mustBuild(t, lib, flagship(t, lib))

	wantGaps := []Gap{
		{Have: LevelNew, Want: LevelIndependent},         // Golang
		{Have: LevelIndependent, Want: LevelIndependent}, // REST API
		{Have: LevelNew, Want: LevelIndependent},         // SQLite
	}
	if len(plan.Gaps) != len(wantGaps) {
		t.Fatalf("got %d gaps, want %d", len(plan.Gaps), len(wantGaps))
	}
	for i, want := range wantGaps {
		got := plan.Gaps[i]
		if got.Have != want.Have || got.Want != want.Want {
			t.Errorf("gap for %s = %v to %v, want %v to %v", got.Skill.Name, got.Have, got.Want, want.Have, want.Want)
		}
	}
	if plan.Gaps[1].Missing() {
		t.Error("REST API is reported missing although the learner is at the target")
	}

	wantSteps := []StepKey{stepPort, stepErrors, stepServe, stepTest, stepAccept, stepTable, stepPersist}
	if got := stepKeys(plan.Steps); !slices.Equal(got, wantSteps) {
		t.Errorf("steps = %v\nwant    %v", got, wantSteps)
	}

	// REST exercises are skipped outright, not discounted.
	var skipped []StepKey
	for _, s := range plan.Skipped {
		skipped = append(skipped, s.Exercise.Key)
	}
	if want := []StepKey{stepSketch, stepShape}; !slices.Equal(skipped, want) {
		t.Errorf("skipped = %v, want %v", skipped, want)
	}

	var ready []StepKey
	for s := range plan.Ready() {
		ready = append(ready, s.Key)
	}
	if want := []StepKey{stepPort, stepServe, stepTable}; !slices.Equal(ready, want) {
		t.Errorf("ready = %v, want %v", ready, want)
	}

	persist, ok := plan.Step(stepPersist)
	if !ok {
		t.Fatal("persist step is missing")
	}
	if persist.State != StateBlocked || !slices.Equal(persist.BlockedBy, []StepKey{stepServe, stepTable}) {
		t.Errorf("persist is %s by %v, want blocked by the endpoint and the table", persist.State, persist.BlockedBy)
	}

	if got, want := plan.RemainingMinutes(), 150; got != want {
		t.Errorf("RemainingMinutes() = %d, want %d", got, want)
	}
}

func TestBuildIgnoresGraphParents(t *testing.T) {
	lib := defaultLibrary(t)
	kotlin := skillID(t, lib, "Kotlin")

	plan := mustBuild(t, lib, PlanInput{Requirements: []Requirement{{Skill: kotlin, Target: LevelGuided}}})

	if len(plan.Gaps) != 1 {
		t.Errorf("got %d gaps, want only Kotlin", len(plan.Gaps))
	}
	for _, s := range plan.Steps {
		if s.Skill != kotlin {
			t.Errorf("step %q is for %s; Kotlin's graph parent must not add work", s.Title, s.SkillName)
		}
	}
}

func TestBuildPartialLevelSkipsWhatIsKnown(t *testing.T) {
	lib := defaultLibrary(t)
	in := flagship(t, lib)
	in.Assessments = append(in.Assessments, Assessment{Skill: skillID(t, lib, "Golang"), Level: LevelGuided})

	plan := mustBuild(t, lib, in)

	want := []StepKey{stepTest, stepAccept, stepTable, stepPersist}
	if got := stepKeys(plan.Steps); !slices.Equal(got, want) {
		t.Errorf("steps = %v, want %v", got, want)
	}
	// The endpoint exercise is skipped, so it no longer blocks anything.
	if s, _ := plan.Step(stepTest); s.State != StateReady {
		t.Errorf("handler test is %s, want ready", s.State)
	}
	if s, _ := plan.Step(stepPersist); !slices.Equal(s.BlockedBy, []StepKey{stepTable}) {
		t.Errorf("persist blocked by %v, want only the table", s.BlockedBy)
	}
}

func TestBuildGenericSteps(t *testing.T) {
	lib := defaultLibrary(t)
	events := Skill{ID: CustomID("event-sourcing"), Name: "Event sourcing"}

	plan := mustBuild(t, lib, PlanInput{
		Custom: []Skill{events},
		Requirements: []Requirement{
			{Skill: skillID(t, lib, "Docker"), Target: LevelIndependent},
			{Skill: events.ID, Target: LevelIndependent},
		},
	})

	wantKeys := []StepKey{stepImage, "generic.s:13.l2.v1", "generic.c:event-sourcing.l1.v1", "generic.c:event-sourcing.l2.v1"}
	if got := stepKeys(plan.Steps); !slices.Equal(got, wantKeys) {
		t.Fatalf("steps = %v\nwant    %v", got, wantKeys)
	}

	docker2 := plan.Steps[1]
	if !docker2.Generic || !slices.Equal(docker2.BlockedBy, []StepKey{stepImage}) {
		t.Errorf("generic Docker step: generic=%v blocked by %v, want it to follow the authored exercise", docker2.Generic, docker2.BlockedBy)
	}
	if plan.Steps[0].Generic {
		t.Error("authored Docker exercise is marked generic")
	}
	for _, s := range plan.Steps {
		if s.Title == "" || s.Task == "" || s.DoneWhen == "" || s.Minutes == 0 {
			t.Errorf("step %s is missing text or minutes", s.Key)
		}
	}
}

func TestBuildPromotion(t *testing.T) {
	lib := defaultLibrary(t)

	tests := []struct {
		name     string
		promoted []StepKey
		want     []StepKey
	}{
		{
			name:     "ready step moves to the front",
			promoted: []StepKey{stepTable},
			want:     []StepKey{stepTable, stepPort, stepErrors, stepServe, stepTest, stepAccept, stepPersist},
		},
		{
			name:     "blocked step brings its prerequisites along",
			promoted: []StepKey{stepPersist},
			want:     []StepKey{stepServe, stepTable, stepPersist, stepPort, stepErrors, stepTest, stepAccept},
		},
		{
			name:     "unknown and repeated keys are ignored",
			promoted: []StepKey{"no.such.step.v1", stepTable, stepTable},
			want:     []StepKey{stepTable, stepPort, stepErrors, stepServe, stepTest, stepAccept, stepPersist},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := flagship(t, lib)
			in.Promoted = tt.promoted
			if got := stepKeys(mustBuild(t, lib, in).Steps); !slices.Equal(got, tt.want) {
				t.Errorf("steps = %v\nwant    %v", got, tt.want)
			}
		})
	}
}

func TestPlanNext(t *testing.T) {
	lib := defaultLibrary(t)

	tests := []struct {
		name    string
		edit    func(*PlanInput)
		want    StepKey
		wantNot bool
	}{
		{name: "first ready step that fits", edit: func(*PlanInput) {}, want: stepPort},
		{
			name: "a shorter ready step wins when the first does not fit",
			edit: func(in *PlanInput) {
				in.Assessments = nil // REST API is now a gap with a 15-minute first step
				in.SessionMinutes = 15
			},
			want: stepSketch,
		},
		{
			name: "nothing fits, so the first ready step is offered at its real length",
			edit: func(in *PlanInput) { in.SessionMinutes = 10 },
			want: stepPort,
		},
		{
			name: "no session limit",
			edit: func(in *PlanInput) { in.SessionMinutes = 0 },
			want: stepPort,
		},
		{
			name:    "nothing left",
			edit:    func(in *PlanInput) { in.Requirements = nil },
			wantNot: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := flagship(t, lib)
			tt.edit(&in)
			got, ok := mustBuild(t, lib, in).Next()
			if ok == tt.wantNot {
				t.Fatalf("Next() ok = %v, want %v", ok, !tt.wantNot)
			}
			if got.Key != tt.want {
				t.Errorf("Next() = %q, want %q", got.Key, tt.want)
			}
		})
	}
}

func TestBuildCompletionCreditSurvivesReplanning(t *testing.T) {
	lib := defaultLibrary(t)
	in := flagship(t, lib)
	in.Completed = []StepKey{stepTable, "left.over.from.an.old.goal.v1"}

	plan := mustBuild(t, lib, in)
	if got := stepKeys(plan.Done); !slices.Equal(got, []StepKey{stepTable}) {
		t.Fatalf("done = %v, want only the table step", got)
	}
	if s, _ := plan.Step(stepPersist); !slices.Equal(s.BlockedBy, []StepKey{stepServe}) {
		t.Errorf("persist blocked by %v, want only the endpoint", s.BlockedBy)
	}

	// Drop SQLite from the goal, then bring it back.
	sqlite := skillID(t, lib, "SQLite")
	without := in
	without.Requirements = slices.DeleteFunc(slices.Clone(in.Requirements), func(r Requirement) bool { return r.Skill == sqlite })

	removed := mustBuild(t, lib, without)
	if len(removed.Done) != 0 {
		t.Errorf("done = %v after removing SQLite, want none", stepKeys(removed.Done))
	}
	if _, ok := removed.Step(stepPersist); ok {
		t.Error("persist step remains after SQLite was removed from the goal")
	}

	restored := mustBuild(t, lib, in)
	if got := stepKeys(restored.Done); !slices.Equal(got, []StepKey{stepTable}) {
		t.Errorf("done = %v after restoring SQLite, want the table step back", got)
	}
}

func TestBuildIsIndependentOfInputOrder(t *testing.T) {
	lib := defaultLibrary(t)
	in := flagship(t, lib)
	want := stepKeys(mustBuild(t, lib, in).Steps)

	slices.Reverse(in.Requirements)
	if got := stepKeys(mustBuild(t, lib, in).Steps); !slices.Equal(got, want) {
		t.Errorf("steps changed with requirement order:\n got %v\nwant %v", got, want)
	}
}

func TestBuildRejectsBadInput(t *testing.T) {
	lib := defaultLibrary(t)
	golang := skillID(t, lib, "Golang")

	tests := []struct {
		name string
		in   PlanInput
		want error
	}{
		{"unknown required skill", PlanInput{Requirements: []Requirement{{Skill: "s:0", Target: 1}}}, ErrUnknownSkill},
		{"undeclared custom skill", PlanInput{Requirements: []Requirement{{Skill: CustomID("x"), Target: 1}}}, ErrUnknownSkill},
		{"target zero", PlanInput{Requirements: []Requirement{{Skill: golang, Target: 0}}}, ErrInvalidLevel},
		{"target too high", PlanInput{Requirements: []Requirement{{Skill: golang, Target: 4}}}, ErrInvalidLevel},
		{"skill required twice", PlanInput{Requirements: []Requirement{{Skill: golang, Target: 1}, {Skill: golang, Target: 2}}}, ErrDuplicateSkill},
		{"unknown assessed skill", PlanInput{Assessments: []Assessment{{Skill: "s:0", Level: 1}}}, ErrUnknownSkill},
		{"assessed level too high", PlanInput{Assessments: []Assessment{{Skill: golang, Level: 9}}}, ErrInvalidLevel},
		{"skill assessed twice", PlanInput{Assessments: []Assessment{{Skill: golang, Level: 1}, {Skill: golang, Level: 2}}}, ErrDuplicateSkill},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := lib.Build(tt.in); !errors.Is(err, tt.want) {
				t.Errorf("Build error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestDiff(t *testing.T) {
	lib := defaultLibrary(t)
	base := flagship(t, lib)
	before := mustBuild(t, lib, base)

	titles := func(refs []StepRef) []StepKey {
		keys := make([]StepKey, len(refs))
		for i, r := range refs {
			keys[i] = r.Key
		}
		return keys
	}

	t.Run("identical plans", func(t *testing.T) {
		if c := Diff(before, mustBuild(t, lib, base)); !c.Empty() {
			t.Errorf("Diff of equal plans = %+v, want empty", c)
		}
	})

	t.Run("completion, removal and addition", func(t *testing.T) {
		in := base
		in.Completed = []StepKey{stepPort}
		sqlite := skillID(t, lib, "SQLite")
		in.Requirements = slices.DeleteFunc(slices.Clone(base.Requirements), func(r Requirement) bool { return r.Skill == sqlite })
		in.Requirements = append(in.Requirements, Requirement{Skill: skillID(t, lib, "Docker"), Target: LevelGuided})

		c := Diff(before, mustBuild(t, lib, in))

		if got := titles(c.Completed); !slices.Equal(got, []StepKey{stepPort}) {
			t.Errorf("completed = %v", got)
		}
		if got := titles(c.Removed); !slices.Equal(got, []StepKey{stepTable, stepPersist}) {
			t.Errorf("removed = %v", got)
		}
		if got := titles(c.Added); !slices.Equal(got, []StepKey{stepImage}) {
			t.Errorf("added = %v", got)
		}
		if c.Reordered {
			t.Error("reordered = true, but the surviving steps kept their order")
		}
	})

	t.Run("reopening a finished step", func(t *testing.T) {
		in := base
		in.Completed = []StepKey{stepPort}
		finished := mustBuild(t, lib, in)

		c := Diff(finished, before)

		if got := titles(c.Reopened); !slices.Equal(got, []StepKey{stepPort}) {
			t.Errorf("reopened = %v", got)
		}
		if len(c.Added)+len(c.Removed)+len(c.Completed) != 0 || c.Reordered {
			t.Errorf("Diff = %+v, want only a reopened step", c)
		}
	})

	t.Run("promotion only reorders", func(t *testing.T) {
		in := base
		in.Promoted = []StepKey{stepTable}

		c := Diff(before, mustBuild(t, lib, in))

		if !c.Reordered || len(c.Added)+len(c.Removed)+len(c.Completed)+len(c.Reopened) != 0 {
			t.Errorf("Diff = %+v, want a pure reorder", c)
		}
	})
}
