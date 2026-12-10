package web

import "testing"

func TestReviewDemoCreationIsAtomic(t *testing.T) {
	s := newSite(t)
	// Simulate an embedded catalog update that retired a demo skill.
	original := demoSkills[0].skill
	defer func() { demoSkills[0].skill = original }()
	demoSkills[0].skill = "Retired fixture skill"
	s.post("/demo", nil).wantStatus(500)
	s.get("/profiles/1").wantStatus(404)
}
