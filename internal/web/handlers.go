package web

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/aliforever/skillpath/internal/advisor"
	"github.com/aliforever/skillpath/internal/learning"
	"github.com/aliforever/skillpath/internal/store"
)

// notices are the confirmations shown after a redirect. The URL carries
// only the key, so the page never displays text taken from a link.
var notices = map[string]string{
	"created":  "Profile created. Rate your skills, then choose a goal.",
	"demo":     "Demo learner created. The path below was calculated from the profile and goal.",
	"profile":  "Profile saved.",
	"goal":     "Goal saved and path recalculated.",
	"done":     "Step completed.",
	"reopened": "Step reopened.",
	"advice":   "Suggestion applied.",
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) error {
	profiles, err := s.store.Profiles(r.Context())
	if err != nil {
		return err
	}
	s.render(w, r, http.StatusOK, s.indexPage, indexData{Title: "Skillpath", Profiles: profiles})
	return nil
}

func (s *Server) createProfile(w http.ResponseWriter, r *http.Request) error {
	snap, err := s.store.Create(r.Context(), r.PostForm.Get("label"))
	if err != nil {
		return err
	}
	redirect(w, r, snap.Profile.ID, "created", "")
	return nil
}

func (s *Server) showProfile(w http.ResponseWriter, r *http.Request) error {
	id, err := profileID(r)
	if err != nil {
		return err
	}
	snap, err := s.store.Load(r.Context(), id)
	if err != nil {
		return err
	}
	s.renderProfile(w, r, http.StatusOK, snap, pageOptions{flash: notices[r.URL.Query().Get("notice")]})
	return nil
}

func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request) error {
	id, version, err := editTarget(r)
	if err != nil {
		return err
	}
	edit, err := decodeProfileEdit(r.PostForm)
	if err != nil {
		return err
	}
	if _, err := s.store.SaveProfile(r.Context(), id, version, edit); err != nil {
		return err
	}
	redirect(w, r, id, "profile", "gaps")
	return nil
}

func (s *Server) saveGoal(w http.ResponseWriter, r *http.Request) error {
	id, version, err := editTarget(r)
	if err != nil {
		return err
	}
	edit, err := s.decodeGoalEdit(r.PostForm)
	if err != nil {
		return err
	}
	if _, err := s.store.SaveGoal(r.Context(), id, version, edit); err != nil {
		return err
	}
	redirect(w, r, id, "goal", "gaps")
	return nil
}

func (s *Server) completeStep(w http.ResponseWriter, r *http.Request) error {
	id, version, err := editTarget(r)
	if err != nil {
		return err
	}
	if _, err := s.store.Complete(r.Context(), id, version, learning.StepKey(r.PostForm.Get("step"))); err != nil {
		return err
	}
	redirect(w, r, id, "done", "path")
	return nil
}

func (s *Server) reopenStep(w http.ResponseWriter, r *http.Request) error {
	id, version, err := editTarget(r)
	if err != nil {
		return err
	}
	if _, err := s.store.Reopen(r.Context(), id, version, learning.StepKey(r.PostForm.Get("step"))); err != nil {
		return err
	}
	redirect(w, r, id, "reopened", "path")
	return nil
}

// askAdvice runs the advisor and shows its suggestion next to the path.
// Nothing is stored: the learner decides whether to apply it. The model
// call happens here, outside any database transaction.
func (s *Server) askAdvice(w http.ResponseWriter, r *http.Request) error {
	id, err := profileID(r)
	if err != nil {
		return err
	}
	message, err := decodeMessage(r.PostForm)
	if err != nil {
		return err
	}
	snap, err := s.store.Load(r.Context(), id)
	if err != nil {
		return err
	}

	p := snap.Profile
	req, err := advisor.NewRequest(snap.Plan, p.Goal.Kind, p.Goal.Text, p.Assessments, s.skillNamer(p), message)
	if errors.Is(err, advisor.ErrNothingReady) {
		s.renderProfile(w, r, http.StatusOK, snap, pageOptions{flash: "There is no open step to ask about. Choose a goal first.", flashIsError: true})
		return nil
	}
	if err != nil {
		return err
	}
	advice, err := s.advisor.Recommend(r.Context(), req)
	if err != nil {
		return fmt.Errorf("advice for profile %d: %w", id, err)
	}

	// The call took seconds, and the learner may have changed the path
	// in another tab meanwhile. Advice about an older path is not shown.
	if snap, err = s.store.Load(r.Context(), id); err != nil {
		return err
	}
	if snap.Profile.Version != p.Version {
		s.renderProfile(w, r, http.StatusConflict, snap, pageOptions{message: message, flashIsError: true,
			flash: "Your path changed while the advisor was working, so its answer was dropped. Ask again."})
		return nil
	}

	opts := pageOptions{advice: &advice, message: message}
	if advice.FromModel {
		opts.token = s.pending.put(id, p.Version, store.Advice{
			Step:     advice.Step,
			Promote:  advice.Action == advisor.ActionPromote,
			Exercise: advice.Exercise,
			DoneWhen: advice.DoneWhen,
			Reason:   advice.Reason,
		})
	}
	s.renderProfile(w, r, http.StatusOK, snap, opts)
	return nil
}

// applyAdvice stores a suggestion the learner accepted. The store checks
// it against the plan again, because the plan may have changed since the
// suggestion was made.
func (s *Server) applyAdvice(w http.ResponseWriter, r *http.Request) error {
	id, err := profileID(r)
	if err != nil {
		return err
	}
	item, ok := s.pending.take(r.PostForm.Get("token"), id)
	if !ok {
		return errExpired
	}
	if _, err := s.store.AcceptAdvice(r.Context(), id, item.version, item.advice); err != nil {
		return err
	}
	redirect(w, r, id, "advice", "path")
	return nil
}

// editTarget reads the profile and the version an edit form was made
// against.
func editTarget(r *http.Request) (id, version int64, err error) {
	if id, err = profileID(r); err != nil {
		return 0, 0, err
	}
	if version, err = formVersion(r.PostForm); err != nil {
		return 0, 0, err
	}
	return id, version, nil
}

// redirect sends the browser back to the profile page after a change, so
// that reloading the page never repeats the change.
func redirect(w http.ResponseWriter, r *http.Request, id int64, notice, anchor string) {
	target := fmt.Sprintf("/profiles/%d?notice=%s", id, notice)
	if anchor != "" {
		target += "#" + anchor
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// createDemo adds a ready-made learner, so the service can be explored
// without typing a profile first.
func (s *Server) createDemo(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	tpl, ok := s.lib.Template(demoTemplate)
	if !ok {
		return fmt.Errorf("demo template %q is missing from the library", demoTemplate)
	}

	// Everything that can be wrong with the fixture is checked before the
	// profile is created, so a failure leaves nothing behind.
	edit := store.ProfileEdit{Label: "Sam (demo)", SessionMinutes: 20}
	for _, d := range demoSkills {
		skill, ok := s.lib.Catalog().ByName(d.skill)
		if !ok {
			return fmt.Errorf("demo skill %q is missing from the catalog", d.skill)
		}
		edit.Assessments = append(edit.Assessments, learning.Assessment{Skill: skill.ID, Level: d.level, Experience: d.note})
	}

	snap, err := s.store.Create(ctx, edit.Label)
	if err != nil {
		return err
	}
	if snap, err = s.store.SaveProfile(ctx, snap.Profile.ID, snap.Profile.Version, edit); err != nil {
		return err
	}

	goal := store.GoalEdit{Goal: store.Goal{Kind: tpl.Kind, Text: tpl.Title, Template: tpl.Key}}
	for _, req := range tpl.Requirements {
		goal.Requirements = append(goal.Requirements, learning.Requirement{Skill: req.Skill, Target: req.Target})
	}
	if _, err := s.store.SaveGoal(ctx, snap.Profile.ID, snap.Profile.Version, goal); err != nil {
		return err
	}
	redirect(w, r, snap.Profile.ID, "demo", "")
	return nil
}

const demoTemplate = "go-api-sqlite"

// demoSkills describe a made-up TypeScript developer moving to Go.
var demoSkills = []struct {
	skill string
	level learning.Level
	note  string
}{
	{"TypeScript", learning.LevelFluent, "Five years of TypeScript services."},
	{"Node.js", learning.LevelFluent, "Ran Node services in production."},
	{"Express.js", learning.LevelIndependent, "Shipped Express APIs and wrote middleware."},
	{"REST API", learning.LevelIndependent, "Designed and versioned public REST APIs."},
	{"SQL", learning.LevelGuided, "Mostly through an ORM."},
}
