package web

import (
	"net/http"
	"strings"
	"testing"
)

func TestReviewOversizedDemo(t *testing.T) {
	s := newSite(t)
	body := strings.NewReader("x=" + strings.Repeat("a", maxBody))
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Post(s.url+"/demo", "application/x-www-form-urlencoded", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("POST /demo: %d", resp.StatusCode)
	}
	s.get("/profiles/1").wantStatus(404)
}
