package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestReviewMalformedForm(t *testing.T) {
	s := newSite(t)
	resp, err := http.Post(s.url+"/profiles", "application/x-www-form-urlencoded", strings.NewReader("label=%"))
	if err != nil {
		t.Fatal(err)
	}
	s.read(resp).wantStatus(http.StatusBadRequest)
}

func TestReviewUnknownGoalAction(t *testing.T) {
	s := newSite(t)
	p := s.post("/demo", nil).wantStatus(200)
	s.post("/profiles/1/goal", url.Values{
		"version": {p.version()}, "kind": {"project"}, "action": {"typo"},
	}).wantStatus(http.StatusBadRequest)
}
