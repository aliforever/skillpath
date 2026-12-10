package web

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/aliforever/skillpath/internal/advisor"
	"github.com/aliforever/skillpath/internal/learning"
	"github.com/aliforever/skillpath/internal/store"
)

// The types in this file are what the templates see. Everything is worked
// out here, so the templates only lay values out.

type indexData struct {
	Title    string
	Profiles []store.Summary
}

// pageOptions are the parts of the profile page that depend on the
// request and not on the stored profile.
type pageOptions struct {
	flash        string
	flashIsError bool
	// advice is the advisor's answer to show, with the learner's message
	// and the token that applies it.
	advice  *advisor.Advice
	message string
	token   string
}

type profileData struct {
	Title        string
	ID           int64
	Version      int64
	Flash        string
	FlashIsError bool

	Label          string
	SessionMinutes int
	Skills         []skillRow
	Catalog        []option
	Levels         []levelOption
	Targets        []levelOption

	Goal     goalView
	Gaps     []gapRow
	Skipped  []skipRow
	Path     pathView
	Advisor  advisorView
	Done     []doneRow
	Earlier  []doneRow
	Revision []revisionRow
}

type option struct {
	Value string
	Name  string
}

type levelOption struct {
	Value  int
	Name   string
	Anchor string
}

// skillRow is one line of the skill profile.
type skillRow struct {
	ID         string
	Name       string
	Level      int
	Experience string
	// Required marks a skill the goal asks for.
	Required bool
}

type goalView struct {
	Kind      string
	Text      string
	Template  string
	Kinds     []option
	Templates []templateOption
	Reqs      []requirementRow
	// Suggested are catalog skills named in the goal text that the goal
	// does not require yet.
	Suggested []option
}

type templateOption struct {
	Key     string
	Title   string
	Summary string
}

type requirementRow struct {
	ID     string
	Name   string
	Target int
	Custom bool
}

// gapRow is one line of the gap analysis.
type gapRow struct {
	Name    string
	Group   string // where the skill sits in the catalog, for orientation
	Have    string
	Want    string
	Missing bool
	Why     string
}

type skipRow struct {
	Title string
	Skill string
	Have  string
}

type pathView struct {
	HasGoal          bool
	Steps            []stepView
	RemainingMinutes int
	SessionMinutes   int
	DoneCount        int
}

type stepView struct {
	Number    int
	Key       string
	Title     string
	Skill     string
	Minutes   int
	Objective string
	Task      string
	DoneWhen  string
	Ready     bool
	// Next marks the step to do now.
	Next bool
	// OverSession marks a ready step longer than the learner's session.
	OverSession bool
	WaitsFor    []string
	Generic     bool
	// Tailored marks a step whose task was rewritten by the advisor and
	// accepted by the learner. TailorReason is the advisor's explanation.
	Tailored     bool
	TailorReason string
}

type advisorView struct {
	CanAsk  bool
	Message string
	Result  *adviceView
}

type adviceView struct {
	FromModel bool
	Promote   bool
	StepTitle string
	// InsteadOf is the step the plan recommended, when the advisor chose
	// another.
	InsteadOf string
	Minutes   int
	Objective string
	Reason    string
	Exercise  string
	DoneWhen  string
	Token     string

	Failure   string
	Remedy    string
	Retryable bool
}

type doneRow struct {
	Key   string
	Title string
	When  string
}

type revisionRow struct {
	When      string
	Reason    string
	Added     []string
	Removed   []string
	Completed []string
	Reopened  []string
	Reordered bool
	Remaining int
}

const timeLayout = "2 Jan 15:04"

func (s *Server) renderProfile(w http.ResponseWriter, r *http.Request, status int, snap store.Snapshot, opts pageOptions) {
	s.render(w, r, status, s.profilePage, s.profileData(snap, opts))
}

func (s *Server) profileData(snap store.Snapshot, opts pageOptions) profileData {
	p := snap.Profile
	name := s.skillNamer(p)

	data := profileData{
		Title:          p.Label + " · Skillpath",
		ID:             p.ID,
		Version:        p.Version,
		Flash:          opts.flash,
		FlashIsError:   opts.flashIsError,
		Label:          p.Label,
		SessionMinutes: p.SessionMinutes,
		Skills:         skillRows(p, name),
		Levels:         levelOptions(learning.LevelNew),
		Targets:        levelOptions(learning.LevelGuided),
		Goal:           s.goalView(p, name),
		Path:           pathSteps(snap),
		Advisor:        advisorView{Message: opts.message},
	}
	for skill := range s.lib.Catalog().All() {
		data.Catalog = append(data.Catalog, option{Value: string(skill.ID), Name: skill.Name})
	}

	reasons := make(map[learning.SkillID]string)
	if tpl, ok := s.lib.Template(p.Goal.Template); ok {
		for _, r := range tpl.Requirements {
			reasons[r.Skill] = r.Why
		}
	}
	for _, g := range snap.Plan.Gaps {
		row := gapRow{Name: g.Skill.Name, Have: g.Have.String(), Want: g.Want.String(), Missing: g.Missing(), Why: reasons[g.Skill.ID]}
		if trail := s.lib.Catalog().Trail(g.Skill.ID); len(trail) > 1 {
			parents := make([]string, len(trail)-1)
			for i, t := range trail[:len(trail)-1] {
				parents[i] = t.Name
			}
			row.Group = strings.Join(parents, " › ")
		}
		data.Gaps = append(data.Gaps, row)
	}
	for _, sk := range snap.Plan.Skipped {
		data.Skipped = append(data.Skipped, skipRow{Title: sk.Exercise.Title, Skill: sk.SkillName, Have: sk.Have.String()})
	}

	_, data.Advisor.CanAsk = snap.Plan.Next()
	if opts.advice != nil {
		data.Advisor.Result = adviceResult(snap, *opts.advice, opts.token)
	}

	inPlan := make(map[learning.StepKey]bool, len(snap.Plan.Done))
	for _, d := range snap.Plan.Done {
		inPlan[d.Key] = true
	}
	for _, c := range slices.Backward(p.Completions) {
		row := doneRow{Key: string(c.Step), Title: c.Title, When: c.At.Local().Format(timeLayout)}
		if inPlan[c.Step] {
			data.Done = append(data.Done, row)
		} else {
			data.Earlier = append(data.Earlier, row)
		}
	}
	for _, rev := range snap.Revisions {
		data.Revision = append(data.Revision, revisionRow{
			When:      rev.At.Local().Format(timeLayout),
			Reason:    rev.Reason,
			Added:     titles(rev.Changes.Added),
			Removed:   titles(rev.Changes.Removed),
			Completed: titles(rev.Changes.Completed),
			Reopened:  titles(rev.Changes.Reopened),
			Reordered: rev.Changes.Reordered,
			Remaining: rev.RemainingMinutes,
		})
	}
	return data
}

// skillNamer returns a lookup from skill ID to name that knows both the
// catalog and the learner's own skills.
func (s *Server) skillNamer(p store.Profile) func(learning.SkillID) string {
	return func(id learning.SkillID) string {
		if skill, ok := s.lib.Catalog().Skill(id); ok {
			return skill.Name
		}
		for _, c := range p.Custom {
			if c.ID == id {
				return c.Name
			}
		}
		return string(id)
	}
}

// skillRows lists every skill the learner rated and every skill the goal
// requires, so a missing rating is one click away.
func skillRows(p store.Profile, name func(learning.SkillID) string) []skillRow {
	rows := make(map[learning.SkillID]*skillRow)
	for _, a := range p.Assessments {
		rows[a.Skill] = &skillRow{ID: string(a.Skill), Name: name(a.Skill), Level: int(a.Level), Experience: a.Experience}
	}
	for _, r := range p.Requirements {
		if rows[r.Skill] == nil {
			rows[r.Skill] = &skillRow{ID: string(r.Skill), Name: name(r.Skill)}
		}
		rows[r.Skill].Required = true
	}

	out := make([]skillRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b skillRow) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func levelOptions(from learning.Level) []levelOption {
	var opts []levelOption
	for l := from; l <= learning.MaxLevel; l++ {
		opts = append(opts, levelOption{Value: int(l), Name: l.String(), Anchor: l.Anchor()})
	}
	return opts
}

func (s *Server) goalView(p store.Profile, name func(learning.SkillID) string) goalView {
	g := goalView{
		Kind:     string(p.Goal.Kind),
		Text:     p.Goal.Text,
		Template: p.Goal.Template,
		Kinds: []option{
			{Value: string(learning.GoalProject), Name: "A project"},
			{Value: string(learning.GoalRole), Name: "A role"},
			{Value: string(learning.GoalStack), Name: "A new stack"},
		},
	}
	for tpl := range s.lib.Templates() {
		g.Templates = append(g.Templates, templateOption{Key: tpl.Key, Title: tpl.Title, Summary: tpl.Summary})
	}

	required := make(map[learning.SkillID]bool, len(p.Requirements))
	for _, r := range p.Requirements {
		required[r.Skill] = true
		g.Reqs = append(g.Reqs, requirementRow{ID: string(r.Skill), Name: name(r.Skill), Target: int(r.Target), Custom: r.Skill.Custom()})
	}
	slices.SortFunc(g.Reqs, func(a, b requirementRow) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	for _, skill := range s.lib.Catalog().Match(p.Goal.Text) {
		if !required[skill.ID] {
			g.Suggested = append(g.Suggested, option{Value: string(skill.ID), Name: skill.Name})
		}
	}
	return g
}

func pathSteps(snap store.Snapshot) pathView {
	plan := snap.Plan
	view := pathView{
		HasGoal:          len(plan.Gaps) > 0,
		RemainingMinutes: plan.RemainingMinutes(),
		SessionMinutes:   plan.SessionMinutes(),
		DoneCount:        len(plan.Done),
	}
	stepTitles := make(map[learning.StepKey]string, len(plan.Steps))
	for _, st := range plan.Steps {
		stepTitles[st.Key] = st.Title
	}
	next, _ := plan.Next()

	for i, st := range plan.Steps {
		row := stepView{
			Number:      i + 1,
			Key:         string(st.Key),
			Title:       st.Title,
			Skill:       st.SkillName,
			Minutes:     st.Minutes,
			Objective:   st.Objective,
			Task:        st.Task,
			DoneWhen:    st.DoneWhen,
			Ready:       st.State == learning.StateReady,
			Next:        st.Key == next.Key,
			OverSession: st.State == learning.StateReady && !st.Fits(plan.SessionMinutes()),
			Generic:     st.Generic,
		}
		for _, k := range st.BlockedBy {
			row.WaitsFor = append(row.WaitsFor, stepTitles[k])
		}
		if advice, ok := snap.Profile.AdviceFor(st.Key); ok {
			row.Tailored, row.TailorReason = true, advice.Reason
			row.Task, row.DoneWhen = advice.Exercise, advice.DoneWhen
		}
		view.Steps = append(view.Steps, row)
	}
	return view
}

func adviceResult(snap store.Snapshot, advice advisor.Advice, token string) *adviceView {
	view := &adviceView{
		FromModel: advice.FromModel,
		Promote:   advice.Action == advisor.ActionPromote,
		Reason:    advice.Reason,
		Exercise:  advice.Exercise,
		DoneWhen:  advice.DoneWhen,
		Token:     token,
	}
	if st, ok := snap.Plan.Step(advice.Step); ok {
		view.StepTitle, view.Minutes, view.Objective = st.Title, st.Minutes, st.Objective
	}
	if next, ok := snap.Plan.Next(); ok && view.Promote {
		view.InsteadOf = next.Title
	}
	if f := advice.Failure; f != nil {
		view.Failure, view.Remedy, view.Retryable = f.Message(), f.Remedy(), f.Retryable()
	}
	return view
}

func titles(refs []learning.StepRef) []string {
	if len(refs) == 0 {
		return nil
	}
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.Title
	}
	return out
}
