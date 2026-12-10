package web

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/aliforever/skillpath/internal/learning"
	"github.com/aliforever/skillpath/internal/store"
)

// maxMessage bounds what a learner can say to the advisor, in characters.
const maxMessage = 500

// Values of the goal form's submit buttons.
const (
	actionSave        = "save"
	actionUseTemplate = "use-template"
)

func formVersion(form url.Values) (int64, error) {
	v, err := strconv.ParseInt(form.Get("version"), 10, 64)
	if err != nil {
		return 0, &store.FieldError{Field: "form", Problem: "is missing its version"}
	}
	return v, nil
}

func parseLevel(s string) (learning.Level, error) {
	n, err := strconv.ParseUint(s, 10, 8)
	if err != nil || !learning.Level(n).Valid() {
		return 0, &store.FieldError{Field: "level", Problem: "is not one of the four levels"}
	}
	return learning.Level(n), nil
}

// decodeProfileEdit reads the profile form. Skills, levels and notes
// arrive as three parallel lists, one entry per row of the table.
func decodeProfileEdit(form url.Values) (store.ProfileEdit, error) {
	minutes, err := strconv.Atoi(form.Get("session_minutes"))
	if err != nil {
		return store.ProfileEdit{}, &store.FieldError{Field: "session length", Problem: "must be a number of minutes"}
	}
	edit := store.ProfileEdit{Label: form.Get("label"), SessionMinutes: minutes}

	skills, levels, notes := form["skill"], form["level"], form["experience"]
	if len(skills) != len(levels) || len(skills) != len(notes) {
		return store.ProfileEdit{}, &store.FieldError{Field: "form", Problem: "is incomplete"}
	}
	for i, skill := range skills {
		if skill == "" {
			continue // an unused "add a skill" row
		}
		level, err := parseLevel(levels[i])
		if err != nil {
			return store.ProfileEdit{}, err
		}
		edit.Assessments = append(edit.Assessments, learning.Assessment{
			Skill: learning.SkillID(skill), Level: level, Experience: notes[i],
		})
	}
	return edit, nil
}

// decodeGoalEdit reads the goal form: the goal itself, the requirements
// kept from the page, and the ways to add one (pick from the catalog,
// tick a suggestion, or name a new skill).
func (s *Server) decodeGoalEdit(form url.Values) (store.GoalEdit, error) {
	edit := store.GoalEdit{Goal: store.Goal{
		Kind:     learning.GoalKind(form.Get("kind")),
		Text:     form.Get("text"),
		Template: form.Get("template"),
	}}

	switch form.Get("action") {
	case actionSave:
	case actionUseTemplate:
		tpl, ok := s.lib.Template(form.Get("template_choice"))
		if !ok {
			return store.GoalEdit{}, &store.FieldError{Field: "template", Problem: "must be chosen first"}
		}
		// A template replaces the requirements; the learner edits from there.
		edit.Goal.Template, edit.Goal.Kind = tpl.Key, tpl.Kind
		// Text the learner wrote is kept; a title left over from an
		// earlier template is not.
		if text := strings.TrimSpace(edit.Goal.Text); text == "" || s.isTemplateTitle(text) {
			edit.Goal.Text = tpl.Title
		}
		for _, r := range tpl.Requirements {
			edit.Requirements = append(edit.Requirements, learning.Requirement{Skill: r.Skill, Target: r.Target})
		}
		return edit, nil
	default:
		// An unknown button must not fall through to Save, which would
		// replace the requirements with whatever the form happened to carry.
		return store.GoalEdit{}, &store.FieldError{Field: "form", Problem: "has an unknown action"}
	}

	var err error
	if edit.Requirements, err = decodeRequirements(form["req_skill"], form["req_target"], form["remove"]); err != nil {
		return store.GoalEdit{}, err
	}
	added, err := decodeRequirements(form["add_skill"], form["add_target"], nil)
	if err != nil {
		return store.GoalEdit{}, err
	}
	edit.Requirements = append(edit.Requirements, added...)
	for _, skill := range form["suggested"] {
		edit.Requirements = append(edit.Requirements, learning.Requirement{Skill: learning.SkillID(skill), Target: learning.LevelIndependent})
	}

	if name := strings.TrimSpace(form.Get("new_skill")); name != "" {
		target, err := parseLevel(form.Get("new_target"))
		if err != nil {
			return store.GoalEdit{}, err
		}
		edit.NewSkills = append(edit.NewSkills, store.NewSkill{Name: name, Target: target})
	}
	return edit, nil
}

// decodeRequirements pairs skills with targets, leaving out blank rows and
// the skills marked for removal.
func decodeRequirements(skills, targets, remove []string) ([]learning.Requirement, error) {
	if len(skills) != len(targets) {
		return nil, &store.FieldError{Field: "form", Problem: "is incomplete"}
	}
	var reqs []learning.Requirement
	for i, skill := range skills {
		if skill == "" || slices.Contains(remove, skill) {
			continue
		}
		target, err := parseLevel(targets[i])
		if err != nil {
			return nil, err
		}
		reqs = append(reqs, learning.Requirement{Skill: learning.SkillID(skill), Target: target})
	}
	return reqs, nil
}

func decodeMessage(form url.Values) (string, error) {
	message := strings.TrimSpace(form.Get("message"))
	if utf8.RuneCountInString(message) > maxMessage {
		return "", &store.FieldError{Field: "message", Problem: "must be at most " + strconv.Itoa(maxMessage) + " characters"}
	}
	return message, nil
}

// isTemplateTitle reports whether text is the title some template fills in.
func (s *Server) isTemplateTitle(text string) bool {
	for tpl := range s.lib.Templates() {
		if tpl.Title == text {
			return true
		}
	}
	return false
}
