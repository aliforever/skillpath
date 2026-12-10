package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aliforever/skillpath/internal/advisor"
	"github.com/aliforever/skillpath/internal/claudecli"
	"github.com/aliforever/skillpath/internal/learning"
	"github.com/aliforever/skillpath/internal/store"
)

const (
	stepServe = "go.http.fixed-json.v1"
	stepTable = "sqlite.table.create-and-query.v1"
)

// scripted is a model whose answers are queued by the test.
type scripted struct {
	mu      sync.Mutex
	answers []func(advisor.Request) (advisor.Proposal, error)
}

func (s *scripted) Propose(_ context.Context, req advisor.Request) (advisor.Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.answers) == 0 {
		return advisor.Proposal{}, &claudecli.Error{Kind: claudecli.KindExit, Detail: "the test queued no answer"}
	}
	next := s.answers[0]
	s.answers = s.answers[1:]
	return next(req)
}

func (s *scripted) queue(answer func(advisor.Request) (advisor.Proposal, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, answer)
}

// site is the whole service behind a test HTTP server: the real store on
// a temporary database file, the real advisor service, a scripted model.
type site struct {
	t     *testing.T
	url   string
	model *scripted
	lib   *learning.Library
}

func newSite(t *testing.T) *site {
	t.Helper()
	lib, err := learning.Default()
	if err != nil {
		t.Fatalf("load library: %v", err)
	}
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "skillpath.db"), lib)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	model := &scripted{}
	server, err := New(st, lib, advisor.New(model, time.Second, logger), logger)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return &site{t: t, url: ts.URL, model: model, lib: lib}
}

// page is a response as the learner would see it.
type page struct {
	t      *testing.T
	status int
	body   string
}

func (s *site) get(path string) page {
	s.t.Helper()
	resp, err := http.Get(s.url + path)
	if err != nil {
		s.t.Errorf("GET %s: %v", path, err)
		return page{t: s.t}
	}
	return s.read(resp)
}

// get and post report a failed request with Errorf and return an empty
// page, because they are also called from goroutines that must not stop
// the test themselves.

// post submits a form and follows the redirect, as a browser does.
func (s *site) post(path string, form url.Values) page {
	s.t.Helper()
	resp, err := http.PostForm(s.url+path, form)
	if err != nil {
		s.t.Errorf("POST %s: %v", path, err)
		return page{t: s.t}
	}
	return s.read(resp)
}

func (s *site) read(resp *http.Response) page {
	s.t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Errorf("read response: %v", err)
	}
	return page{t: s.t, status: resp.StatusCode, body: string(body)}
}

func (s *site) skill(name string) string {
	s.t.Helper()
	sk, ok := s.lib.Catalog().ByName(name)
	if !ok {
		s.t.Fatalf("skill %q is not in the catalog", name)
	}
	return string(sk.ID)
}

func (p page) wantStatus(status int) page {
	p.t.Helper()
	if p.status != status {
		p.t.Fatalf("status = %d, want %d\n%s", p.status, status, p.excerpt())
	}
	return p
}

func (p page) has(texts ...string) page {
	p.t.Helper()
	for _, text := range texts {
		if !strings.Contains(p.body, text) {
			p.t.Errorf("page does not contain %q\n%s", text, p.excerpt())
		}
	}
	return p
}

func (p page) lacks(texts ...string) page {
	p.t.Helper()
	for _, text := range texts {
		if strings.Contains(p.body, text) {
			p.t.Errorf("page contains %q, which it should not", text)
		}
	}
	return p
}

// excerpt is the visible text of the page's main part, for failure output.
func (p page) excerpt() string {
	_, main, _ := strings.Cut(p.body, "<main>")
	text := regexp.MustCompile(`<[^>]*>|\s+`).ReplaceAllString(main, " ")
	if len(text) > 600 {
		text = text[:600] + "…"
	}
	return text
}

var (
	versionField = regexp.MustCompile(`name="version" value="(\d+)"`)
	tokenField   = regexp.MustCompile(`name="token" value="([^"]+)"`)
	firstStep    = regexp.MustCompile(`(?s)<li class="step next[^"]*">.*?<span class="step-title">([^<]+)</span>`)
)

func (p page) field(re *regexp.Regexp) string {
	p.t.Helper()
	m := re.FindStringSubmatch(p.body)
	if m == nil {
		p.t.Fatalf("page has no match for %s\n%s", re, p.excerpt())
	}
	return m[1]
}

func (p page) version() string { return p.field(versionField) }

// promote answers with a promotion of the given step.
func promote(step learning.StepKey) func(advisor.Request) (advisor.Proposal, error) {
	return func(advisor.Request) (advisor.Proposal, error) {
		return advisor.Proposal{
			Action:   advisor.ActionPromote,
			Step:     step,
			Reason:   "You asked for the database first, and this step is ready.",
			Exercise: "Create tasks.db with the sqlite3 shell <and> read two rows back.",
			DoneWhen: "The rows survive reopening the file.",
		}, nil
	}
}

// TestJourney walks through all five capabilities the way a learner
// would, including one advisor failure in the middle.
func TestJourney(t *testing.T) {
	s := newSite(t)

	s.get("/").wantStatus(http.StatusOK).has("Create profile", "Load the demo learner")

	// 1. Skill profile.
	p := s.post("/profiles", url.Values{"label": {"Ada"}}).wantStatus(http.StatusOK).has("Profile created")
	p = s.post("/profiles/1/profile", url.Values{
		"version":         {p.version()},
		"label":           {"Ada"},
		"session_minutes": {"20"},
		"skill":           {s.skill("REST API"), ""},
		"level":           {"2", "2"},
		"experience":      {"Two years of Express APIs.", ""},
	}).wantStatus(http.StatusOK).has("Profile saved", "Two years of Express APIs.")

	// 2. Goal and 3. gap analysis, starting from a template.
	p = s.post("/profiles/1/goal", url.Values{
		"version":         {p.version()},
		"kind":            {"project"},
		"text":            {""},
		"action":          {actionUseTemplate},
		"template_choice": {"go-api-sqlite"},
	}).wantStatus(http.StatusOK).has(
		"Goal saved and path recalculated",
		"Build a Go API backed by SQLite",
		`<span class="badge ok">covered</span>`,     // REST API
		"Skipped, because you already know it",      // what to skip
		"<s>Sketch the tasks resource</s>",          // a skipped exercise
		"7 steps left · about 150 minutes · 0 done", // 4. learning path with durations
		"Waits for: Serve an in-memory endpoint, Create and query a SQLite table",
	)
	if got := p.field(firstStep); got != "Port a function you know to Go" {
		t.Errorf("first step = %q, want the port exercise", got)
	}

	// 5. Agent feature: the model moves the SQLite step forward.
	s.model.queue(promote(stepTable))
	p = s.post("/profiles/1/advice", url.Values{"message": {"Database first, please."}}).wantStatus(http.StatusOK).has(
		"from Claude",
		"Do <strong>Create and query a SQLite table</strong> now, ahead of Port a function you know to Go.",
		"Create tasks.db with the sqlite3 shell &lt;and&gt; read two rows back.", // model text is escaped
		"Apply to my path",
		"Database first, please.",
	)
	if got := p.field(firstStep); got != "Port a function you know to Go" {
		t.Errorf("first step = %q before applying; advice must not change the path by itself", got)
	}
	token := p.field(tokenField)

	p = s.post("/profiles/1/advice/apply", url.Values{"token": {token}}).wantStatus(http.StatusOK).has(
		"Suggestion applied", "tailored by the advisor", "Advisor moved", "order changed",
	)
	if got := p.field(firstStep); got != "Create and query a SQLite table" {
		t.Errorf("first step = %q after applying, want the SQLite table step", got)
	}
	s.post("/profiles/1/advice/apply", url.Values{"token": {token}}).wantStatus(http.StatusConflict).has("That suggestion has expired")

	// 4. Progress check: finish the step, see what is next.
	stale := p.version()
	p = s.post("/profiles/1/complete", url.Values{"version": {stale}, "step": {stepTable}}).wantStatus(http.StatusOK).has(
		"Step completed", "6 steps left · about 130 minutes · 1 done", "✓ Create and query a SQLite table",
	)
	if got := p.field(firstStep); got != "Port a function you know to Go" {
		t.Errorf("next step = %q after completing the table step", got)
	}
	// The same click again, from the page as it was, changes nothing.
	s.post("/profiles/1/complete", url.Values{"version": {stale}, "step": {stepTable}}).wantStatus(http.StatusOK).has("1 done")
	// A different edit from that old page is refused, and says so.
	s.post("/profiles/1/complete", url.Values{"version": {stale}, "step": {stepServe}}).wantStatus(http.StatusConflict).has(
		"This page was out of date", "6 steps left",
	)

	// The agent feature when the model call fails: the learner is told
	// why, still gets an exercise, and can still make progress.
	s.model.queue(func(advisor.Request) (advisor.Proposal, error) {
		return advisor.Proposal{}, &claudecli.Error{Kind: claudecli.KindAuth}
	})
	p = s.post("/profiles/1/advice", url.Values{"message": {"Anything shorter?"}}).wantStatus(http.StatusOK).has(
		"Claude is not signed in on this machine.",
		"Run claude in a terminal and sign in, then ask again.",
		"built-in exercise",
		"Next: <strong>Port a function you know to Go</strong>",
		"go test passes with at least three cases",
		"Mark done",
	).lacks("Apply to my path", "from Claude", "Try the advisor again")

	// A failure that may pass offers another try.
	s.model.queue(func(advisor.Request) (advisor.Proposal, error) {
		return advisor.Proposal{}, &claudecli.Error{Kind: claudecli.KindMalformed}
	})
	s.post("/profiles/1/advice", url.Values{"message": {"Anything shorter?"}}).wantStatus(http.StatusOK).has(
		"The advisor&#39;s answer could not be read.", "Try the advisor again",
	)

	// Illegal advice is rejected by the server, not shown as advice.
	s.model.queue(promote("sqlite.go.persist-a-task.v1"))
	s.post("/profiles/1/advice", url.Values{"message": {"Persist now."}}).wantStatus(http.StatusOK).has(
		"suggested something your path does not allow: it chose a step that is not ready yet.", "built-in exercise",
	).lacks("Apply to my path")

	// What happens when the path changes: drop SQLite from the goal.
	p = s.post("/profiles/1/goal", url.Values{
		"version":    {p.version()},
		"kind":       {"project"},
		"text":       {"Build a Go API"},
		"template":   {"go-api-sqlite"},
		"action":     {actionSave},
		"req_skill":  {s.skill("Golang"), s.skill("REST API"), s.skill("SQLite")},
		"req_target": {"2", "2", "2"},
		"remove":     {s.skill("SQLite")},
		"add_skill":  {""},
		"add_target": {"2"},
		"new_skill":  {"Event sourcing"},
		"new_target": {"1"},
	}).wantStatus(http.StatusOK).has(
		"Goal saved and path recalculated",
		"Done earlier, not part of the current goal",
		"counts again if the goal needs it",
		"Get something running with Event sourcing",
		`<span class="tag">yours</span>`,
		"− Persist a task from your endpoint",
		"+ Get something running with Event sourcing",
	)

	// Undo a completion.
	p = s.post("/profiles/1/goal", url.Values{
		"version": {p.version()}, "action": {actionUseTemplate}, "template_choice": {"go-api-sqlite"}, "kind": {"project"}, "text": {"x"},
	}).wantStatus(http.StatusOK).has("1 done")
	s.post("/profiles/1/reopen", url.Values{"version": {p.version()}, "step": {stepTable}}).wantStatus(http.StatusOK).has(
		"Step reopened", "0 done", "↺ Create and query a SQLite table",
	)
}

func TestDemoLearner(t *testing.T) {
	s := newSite(t)

	s.post("/demo", nil).wantStatus(http.StatusOK).has(
		"Demo learner created", "Sam (demo)", "Shipped Express APIs and wrote middleware.",
		"7 steps left", "Your goal mentions:",
	)
	s.get("/").has(`<a href="/profiles/1">Sam (demo)</a>`)
}

func TestRejectedRequests(t *testing.T) {
	s := newSite(t)
	p := s.post("/demo", nil).wantStatus(http.StatusOK)
	v := p.version()

	tests := []struct {
		name       string
		path       string
		form       url.Values
		wantStatus int
		wantText   string
	}{
		{"empty profile name", "/profiles", url.Values{"label": {" "}}, http.StatusBadRequest, "Not saved: name is required."},
		{"session not a number", "/profiles/1/profile", url.Values{"version": {v}, "label": {"Sam"}, "session_minutes": {"soon"}},
			http.StatusBadRequest, "Not saved: session length must be a number of minutes."},
		{"level out of range", "/profiles/1/profile", url.Values{"version": {v}, "label": {"Sam"}, "session_minutes": {"20"},
			"skill": {s.skill("Golang")}, "level": {"9"}, "experience": {""}}, http.StatusBadRequest, "Not saved: level is not one of the four levels."},
		{"mismatched rows", "/profiles/1/profile", url.Values{"version": {v}, "label": {"Sam"}, "session_minutes": {"20"},
			"skill": {s.skill("Golang")}, "level": {"1", "2"}, "experience": {""}}, http.StatusBadRequest, "Not saved: form is incomplete."},
		{"unknown skill", "/profiles/1/goal", url.Values{"version": {v}, "kind": {"project"}, "action": {actionSave},
			"req_skill": {"s:0"}, "req_target": {"2"}}, http.StatusBadRequest, "named a skill or level that does not exist"},
		{"template not chosen", "/profiles/1/goal", url.Values{"version": {v}, "kind": {"project"}, "action": {actionUseTemplate}},
			http.StatusBadRequest, "Not saved: template must be chosen first."},
		{"missing version", "/profiles/1/complete", url.Values{"step": {stepServe}}, http.StatusBadRequest, "Not saved: form is missing its version."},
		{"blocked step", "/profiles/1/complete", url.Values{"version": {v}, "step": {"sqlite.go.persist-a-task.v1"}},
			http.StatusConflict, "That step is not ready any more"},
		{"long message", "/profiles/1/advice", url.Values{"message": {strings.Repeat("a", maxMessage+1)}},
			http.StatusBadRequest, "Not saved: message must be at most 500 characters."},
		{"unknown token", "/profiles/1/advice/apply", url.Values{"token": {"nope"}}, http.StatusConflict, "That suggestion has expired"},
		{"unknown profile", "/profiles/99/complete", url.Values{"version": {v}, "step": {stepServe}}, http.StatusNotFound, "There is no such profile."},
		{"profile id is not a number", "/profiles/abc/complete", url.Values{"version": {v}, "step": {stepServe}}, http.StatusNotFound, "There is no such profile."},
		{"oversized form", "/profiles/1/profile", url.Values{"version": {v}, "label": {strings.Repeat("a", maxBody)}},
			http.StatusRequestEntityTooLarge, "the form was too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s.post(tt.path, tt.form).wantStatus(tt.wantStatus).has(tt.wantText)
		})
	}

	// None of the rejected requests changed the profile.
	if got := s.get("/profiles/1").version(); got != v {
		t.Errorf("version = %s after rejected requests, want %s", got, v)
	}
	s.get("/profiles/99").wantStatus(http.StatusNotFound)
}

func TestCrossOriginPostIsRefused(t *testing.T) {
	s := newSite(t)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	s.read(resp).wantStatus(http.StatusForbidden)

	s.get("/").lacks("Sam (demo)")
}

func TestStaticAssets(t *testing.T) {
	s := newSite(t)
	s.get("/static/style.css").wantStatus(http.StatusOK).has(".step.next")
	s.get("/static/app.js").wantStatus(http.StatusOK).has("aria-busy")
	s.get("/nothing-here").wantStatus(http.StatusNotFound)
}

func TestPendingAdvice(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	p := newPendingAdvice(func() time.Time { return now })
	advice := store.Advice{Step: stepTable, Exercise: "e", DoneWhen: "d", Reason: "r"}

	token := p.put(1, 5, advice)
	if _, ok := p.take(token, 2); ok {
		t.Error("a token was redeemed for another profile")
	}
	item, ok := p.take(token, 1)
	if !ok || item.version != 5 || item.advice != advice {
		t.Errorf("take = %+v, %v", item, ok)
	}
	if _, ok := p.take(token, 1); ok {
		t.Error("a token was redeemed twice")
	}

	expired := p.put(1, 5, advice)
	now = now.Add(pendingTTL)
	if _, ok := p.take(expired, 1); ok {
		t.Error("an expired token was redeemed")
	}

	first := p.put(1, 5, advice)
	for range maxPending {
		now = now.Add(time.Second)
		p.put(1, 5, advice)
	}
	if len(p.items) != maxPending {
		t.Errorf("holding %d suggestions, want at most %d", len(p.items), maxPending)
	}
	if _, ok := p.take(first, 1); ok {
		t.Error("the oldest suggestion was kept when the store was full")
	}
}
