package web

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/aliforever/skillpath/internal/advisor"
	"github.com/aliforever/skillpath/internal/claudecli"
)

var (
	stepField  = regexp.MustCompile(`name="step" value="([^"]+)"`)
	stepsLeft  = regexp.MustCompile(`(\d+) steps? left`)
	openSteps  = regexp.MustCompile(`<li class="step[ "]`)
	markupTxt  = `<script>alert(1)</script> "quoted" 'single' & ünïcödé`
	hostileTxt = markupTxt + " \x00\x1f"
)

// anyAnswer makes the scripted model answer with something plausible,
// something illegal or a failure, chosen by r.
func anyAnswer(r *rand.Rand) func(advisor.Request) (advisor.Proposal, error) {
	n, pick := r.IntN(8), r.IntN(1000)
	return func(req advisor.Request) (advisor.Proposal, error) {
		p := advisor.Proposal{Action: advisor.ActionPromote, Reason: "r " + markupTxt, Exercise: "e " + markupTxt, DoneWhen: "d"}
		switch {
		case n < 3 && len(req.Ready) > 0:
			p.Step = req.Ready[pick%len(req.Ready)].Key
		case n == 3:
			p.Action, p.Step = advisor.ActionKeep, req.Current
		case n == 4 && len(req.Waiting) > 0:
			p.Step = "sqlite.go.persist-a-task.v1" // usually not ready: illegal
		case n == 5 && pick%2 == 0:
			p.Step, p.Reason = "no.such.step.v1", strings.Repeat("x", 5000)
		case n == 5 && len(req.Ready) > 0:
			p.Step, p.Exercise = req.Ready[0].Key, hostileTxt // unprintable: refused
		case n == 6:
			return p, &claudecli.Error{Kind: claudecli.Kind(pick % 11), Detail: hostileTxt}
		default:
			p.Action = "delete everything"
		}
		return p, nil
	}
}

// click performs one random learner action against profile 1 and returns
// the resulting page. old is a page the action may be based on.
func (s *site) click(r *rand.Rand, old page) page {
	s.t.Helper()
	version := "0"
	if m := versionField.FindStringSubmatch(old.body); m != nil {
		version = m[1]
	}
	if r.IntN(12) == 0 {
		version = []string{"", "-1", "abc", "99999999999999999999", "1"}[r.IntN(5)]
	}
	keys := []string{"no.such.step.v1", "", hostileTxt}
	for _, m := range stepField.FindAllStringSubmatch(old.body, -1) {
		keys = append(keys, m[1])
	}
	key := keys[r.IntN(len(keys))]
	catalog := slices.Collect(s.lib.Catalog().All())
	skill := func() string {
		if r.IntN(15) == 0 {
			return []string{"s:0", "c:nope", hostileTxt, ""}[r.IntN(4)]
		}
		return string(catalog[r.IntN(len(catalog))].ID)
	}
	level := func() string { return []string{"0", "1", "2", "3", "3", "2", "7", "x"}[r.IntN(8)] }

	switch r.IntN(9) {
	case 0:
		form := url.Values{"version": {version}, "label": {"Sam " + hostileTxt[:r.IntN(20)]}, "session_minutes": {[]string{"0", "20", "45", "-5", "9999", "x"}[r.IntN(6)]}}
		for range r.IntN(6) {
			form.Add("skill", skill())
			form.Add("level", level())
			form.Add("experience", hostileTxt)
		}
		return s.post("/profiles/1/profile", form)
	case 1:
		templates := slices.Collect(s.lib.Templates())
		return s.post("/profiles/1/goal", url.Values{"version": {version}, "kind": {"project"}, "action": {actionUseTemplate},
			"template_choice": {templates[r.IntN(len(templates))].Key}})
	case 2:
		form := url.Values{"version": {version}, "kind": {[]string{"project", "role", "stack", "nonsense"}[r.IntN(4)]}, "text": {"Build " + hostileTxt}, "action": {actionSave}}
		for range r.IntN(6) {
			id := skill()
			form.Add("req_skill", id)
			form.Add("req_target", level())
			if r.IntN(4) == 0 {
				form.Add("remove", id)
			}
		}
		if r.IntN(3) == 0 {
			form.Set("new_skill", "Own "+hostileTxt[:r.IntN(len(hostileTxt))])
			form.Set("new_target", level())
		}
		return s.post("/profiles/1/goal", form)
	case 3, 4, 5:
		return s.post("/profiles/1/complete", url.Values{"version": {version}, "step": {key}})
	case 6:
		return s.post("/profiles/1/reopen", url.Values{"version": {version}, "step": {key}})
	case 7:
		s.model.queue(anyAnswer(r))
		return s.post("/profiles/1/advice", url.Values{"message": {hostileTxt}})
	default:
		token := "nope"
		if m := tokenField.FindStringSubmatch(old.body); m != nil {
			token = m[1]
		}
		return s.post("/profiles/1/advice/apply", url.Values{"token": {token}})
	}
}

// sane fails the test when a page shows a server fault or leaks markup.
func (p page) sane(what string) {
	p.t.Helper()
	switch p.status {
	case http.StatusOK, http.StatusBadRequest, http.StatusConflict:
	default:
		p.t.Fatalf("%s: status %d\n%s", what, p.status, p.excerpt())
	}
	if !strings.HasSuffix(strings.TrimSpace(p.body), "</html>") {
		p.t.Fatalf("%s: the page is cut short", what)
	}
	if strings.Contains(p.body, "<script>alert(1)") || strings.Contains(p.body, `"quoted" 'single'`) {
		p.t.Fatalf("%s: submitted text reached the page unescaped", what)
	}
	if m := stepsLeft.FindStringSubmatch(p.body); m != nil {
		if got := len(openSteps.FindAllString(p.body, -1)); fmt.Sprint(got) != m[1] {
			p.t.Fatalf("%s: the summary says %s steps left, the path lists %d", what, m[1], got)
		}
	}
}

// TestRandomClicks sends long random sequences of valid, stale and
// hostile submissions. Whatever is sent, the server answers with a whole
// page, never a fault, and the stored profile stays loadable.
func TestRandomClicks(t *testing.T) {
	applied := 0
	for seed := range uint64(12) {
		s := newSite(t)
		r := rand.New(rand.NewPCG(seed, 7))
		current := s.post("/demo", nil).wantStatus(http.StatusOK)
		stale := current
		for i := range 120 {
			based := current
			if r.IntN(6) == 0 {
				based = stale
			}
			got := s.click(r, based)
			got.sane(fmt.Sprintf("seed %d, click %d", seed, i))
			if got.status == http.StatusOK && strings.Contains(got.body, notices["advice"]) {
				applied++
			}
			if r.IntN(10) == 0 {
				stale = current
			}
			if got.status == http.StatusOK && versionField.MatchString(got.body) {
				current = got
			}
			fresh := s.get("/profiles/1").wantStatus(http.StatusOK)
			fresh.sane(fmt.Sprintf("seed %d, reload after click %d", seed, i))
			if tokenField.MatchString(got.body) && got.status == http.StatusOK {
				current = got // keep the page that carries the suggestion
			} else {
				current = fresh
			}
		}
	}
	if applied == 0 {
		t.Error("no suggestion was ever applied, so the sequences never reached that path")
	}
}

// TestConcurrentClicks lets several browsers edit one profile at once.
// Each edit either lands or is refused as stale; none corrupts the profile.
func TestConcurrentClicks(t *testing.T) {
	s := newSite(t)
	s.post("/demo", nil).wantStatus(http.StatusOK)

	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(uint64(worker), 99))
			for i := range 40 {
				current := s.get("/profiles/1")
				if current.status != http.StatusOK {
					t.Errorf("worker %d: reload status %d", worker, current.status)
					return
				}
				got := s.click(r, current)
				switch got.status {
				case http.StatusOK, http.StatusBadRequest, http.StatusConflict:
				default:
					t.Errorf("worker %d, click %d: status %d\n%s", worker, i, got.status, got.excerpt())
					return
				}
			}
		})
	}
	wg.Wait()
	s.get("/profiles/1").wantStatus(http.StatusOK).sane("after concurrent edits")
}
