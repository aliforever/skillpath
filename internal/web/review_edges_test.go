package web

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aliforever/skillpath/internal/advisor"
	"github.com/aliforever/skillpath/internal/learning"
	"github.com/aliforever/skillpath/internal/store"
)

func codexServer(t *testing.T, model advisor.Proposer) *Server {
	t.Helper()
	lib, err := learning.Default()
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"), lib)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	logger := slog.New(slog.DiscardHandler)
	s, err := New(st, lib, advisor.New(model, time.Second, logger), logger)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func codexForm(s *Server, method, path string, form url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestReviewRoutesAndDisabledAdvisor(t *testing.T) {
	s := codexServer(t, nil)
	if got := codexForm(s, "POST", "/profiles", url.Values{"label": {"名"}}).Code; got != 303 {
		t.Fatal(got)
	}
	w := codexForm(s, "POST", "/profiles/1/advice", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "no open step") {
		t.Fatal("no-goal request", w.Code)
	}
	if got := codexForm(s, "POST", "/demo", nil).Code; got != 303 {
		t.Fatal(got)
	}
	w = codexForm(s, "POST", "/profiles/2/advice", url.Values{"message": {strings.Repeat("猫", 500)}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "switched off") || !strings.Contains(w.Body.String(), "built-in exercise") || strings.Contains(w.Body.String(), "Apply to my path") {
		t.Fatal("disabled fallback", w.Code)
	}
	if got := codexForm(s, "POST", "/profiles/2/advice", url.Values{"message": {strings.Repeat("猫", 501)}}).Code; got != 400 {
		t.Fatal(got)
	}
	for _, route := range []struct {
		method, path string
		code         int
	}{
		{"DELETE", "/profiles/1", 405}, {"GET", "/demo", 405}, {"POST", "/static/style.css", 405},
		{"GET", "/static/templates/profile.html", 404}, {"GET", "/static/%2e%2e/templates/layout.html", 404},
	} {
		if got := codexForm(s, route.method, route.path, nil).Code; got != route.code {
			t.Errorf("%s %s: %d", route.method, route.path, got)
		}
	}
	r := httptest.NewRequest("POST", "/demo", nil)
	r.Header.Set("Origin", "https://different.invalid")
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
}

func TestReviewEscaping(t *testing.T) {
	const marker = `<review-mark title="'&">`
	model := &scripted{}
	model.queue(func(r advisor.Request) (advisor.Proposal, error) {
		return advisor.Proposal{Action: advisor.ActionKeep, Step: r.Current, Exercise: marker + "exercise", DoneWhen: marker + "done", Reason: marker + "reason"}, nil
	})
	s := codexServer(t, model)
	for _, v := range []struct {
		path string
		form url.Values
	}{
		{"/profiles", url.Values{"label": {marker + "label"}}},
		{"/profiles/1/goal", url.Values{"version": {"1"}, "kind": {"project"}, "action": {"save"}, "text": {marker + "goal"}, "new_skill": {marker + "skill"}, "new_target": {"2"}}},
		{"/profiles/1/profile", url.Values{"version": {"2"}, "label": {marker + "label"}, "session_minutes": {"30"}, "skill": {"c:1"}, "level": {"0"}, "experience": {marker + "experience"}}},
	} {
		if w := codexForm(s, "POST", v.path, v.form); w.Code != 303 {
			t.Fatal(v.path, w.Code)
		}
	}
	check := func(body string, suffixes ...string) {
		t.Helper()
		if strings.Contains(body, "<review-mark") {
			t.Fatal("raw marker rendered")
		}
		for _, key := range suffixes {
			if !strings.Contains(body, "&lt;review-mark title=&#34;&#39;&amp;&#34;&gt;"+key) {
				t.Errorf("missing escaped %q", key)
			}
		}
	}
	w := codexForm(s, "POST", "/profiles/1/advice", url.Values{"message": {marker + "message"}})
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	check(w.Body.String(), "label", "goal", "experience", "skill", "message", "reason", "exercise", "done")
	token := tokenField.FindStringSubmatch(w.Body.String())
	if len(token) != 2 {
		t.Fatal("missing token")
	}
	if w := codexForm(s, "POST", "/profiles/1/advice/apply", url.Values{"token": {token[1]}}); w.Code != 303 {
		t.Fatal(w.Code)
	}
	check(codexForm(s, "GET", "/profiles/1", nil).Body.String(), "reason", "exercise", "done")
	check(codexForm(s, "GET", "/", nil).Body.String(), "label", "goal")
}
