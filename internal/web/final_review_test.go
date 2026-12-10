package web

import (
	"html"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/aliforever/skillpath/internal/advisor"
)

// TestAdviceForAnOlderPathIsDropped changes the path while the model is
// still answering, as a second browser tab would.
func TestAdviceForAnOlderPathIsDropped(t *testing.T) {
	s := newSite(t)
	demo := s.post("/demo", nil).wantStatus(http.StatusOK)
	s.model.queue(func(req advisor.Request) (advisor.Proposal, error) {
		s.post("/profiles/1/complete", url.Values{"version": {demo.version()}, "step": {string(req.Current)}}).wantStatus(http.StatusOK)
		return advisor.Proposal{Action: advisor.ActionKeep, Step: req.Current, Reason: "r", Exercise: "e", DoneWhen: "d"}, nil
	})

	got := s.post("/profiles/1/advice", url.Values{"message": {"what next?"}})
	got.wantStatus(http.StatusConflict).has("Your path changed while the advisor was working")
	if tokenField.MatchString(got.body) {
		t.Error("the page still offers to apply advice about the older path")
	}
	if got.version() == demo.version() {
		t.Error("the page shows the path as it was before the change")
	}
}

func TestBodyThatIsNotAFormIsRefused(t *testing.T) {
	s := newSite(t)
	resp, err := http.Post(s.url+"/demo", "text/plain", strings.NewReader("anything"))
	if err != nil {
		t.Fatal(err)
	}
	s.read(resp).wantStatus(http.StatusBadRequest)
	s.get("/profiles/1").wantStatus(http.StatusNotFound)
}

// TestSwitchingTemplatesReplacesTheFilledInTitle checks that a title a
// template wrote follows the template, and one the learner wrote stays.
func TestSwitchingTemplatesReplacesTheFilledInTitle(t *testing.T) {
	s := newSite(t)
	templates := slices.Collect(s.lib.Templates())
	if len(templates) < 2 {
		t.Skip("needs two templates")
	}
	first, second := templates[0], templates[1]
	use := func(p page, key, text string) page {
		return s.post("/profiles/1/goal", url.Values{
			"version": {p.version()}, "action": {actionUseTemplate}, "template_choice": {key}, "kind": {"project"}, "text": {text},
		}).wantStatus(http.StatusOK)
	}
	goalText := func(title string) string { return `value="` + html.EscapeString(title) + `"` }

	p := s.post("/profiles", url.Values{"label": {"Learner"}}).wantStatus(http.StatusOK)
	p = use(p, first.Key, "").has(goalText(first.Title))
	p = use(p, second.Key, first.Title).has(goalText(second.Title))
	use(p, first.Key, "My own words").has(goalText("My own words"))
}
