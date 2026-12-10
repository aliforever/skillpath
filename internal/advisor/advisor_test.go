package advisor

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aliforever/skillpath/internal/claudecli"
	"github.com/aliforever/skillpath/internal/learning"
)

var update = flag.Bool("update", false, "rewrite golden files")

const (
	stepPort    learning.StepKey = "go.basics.port-a-function.v1"
	stepServe   learning.StepKey = "go.http.fixed-json.v1"
	stepTable   learning.StepKey = "sqlite.table.create-and-query.v1"
	stepPersist learning.StepKey = "sqlite.go.persist-a-task.v1"
)

// flagshipRequest is the demo situation: a learner with REST experience
// building a Go API backed by SQLite, 20 minutes at a time. Three steps
// are ready: porting a function (the plan's pick), serving an in-memory
// endpoint, and creating a SQLite table.
func flagshipRequest(t *testing.T, message string) Request {
	t.Helper()
	lib, err := learning.Default()
	if err != nil {
		t.Fatalf("load library: %v", err)
	}
	tpl, _ := lib.Template("go-api-sqlite")
	rest, _ := lib.Catalog().ByName("REST API")
	in := learning.PlanInput{
		Assessments:    []learning.Assessment{{Skill: rest.ID, Level: learning.LevelIndependent, Experience: "Two years of Express APIs."}},
		SessionMinutes: 20,
	}
	for _, r := range tpl.Requirements {
		in.Requirements = append(in.Requirements, learning.Requirement{Skill: r.Skill, Target: r.Target})
	}
	plan, err := lib.Build(in)
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}
	name := func(id learning.SkillID) string {
		s, _ := lib.Catalog().Skill(id)
		return s.Name
	}
	req, err := NewRequest(plan, tpl.Kind, tpl.Title, in.Assessments, name, message)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	return req
}

// proposerFunc adapts a function to the Proposer interface.
type proposerFunc func(context.Context, Request) (Proposal, error)

func (f proposerFunc) Propose(ctx context.Context, req Request) (Proposal, error) { return f(ctx, req) }

func answering(p Proposal) Proposer {
	return proposerFunc(func(context.Context, Request) (Proposal, error) { return p, nil })
}

func failing(err error) Proposer {
	return proposerFunc(func(context.Context, Request) (Proposal, error) { return Proposal{}, err })
}

func newService(model Proposer) *Service {
	return New(model, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func promoteTable() Proposal {
	return Proposal{
		Action:   ActionPromote,
		Step:     stepTable,
		Reason:   "You asked to see data on disk first, and the table step is ready.",
		Exercise: "Create the tasks table with the sqlite3 shell and read two rows back.",
		DoneWhen: "The rows are still there after you reopen the file.",
	}
}

func TestNewRequest(t *testing.T) {
	req := flagshipRequest(t, "Database first, please.")

	if req.Current != stepPort {
		t.Errorf("current = %q, want the port step", req.Current)
	}
	var ready []learning.StepKey
	for _, c := range req.Ready {
		ready = append(ready, c.Key)
	}
	if want := []learning.StepKey{stepPort, stepServe, stepTable}; !slices.Equal(ready, want) {
		t.Errorf("ready = %v, want %v", ready, want)
	}
	if len(req.Experience) != 1 || req.Experience[0].Skill != "REST API" || req.Experience[0].Level != "Independent" {
		t.Errorf("experience = %+v", req.Experience)
	}

	var persist *Waiting
	for i, w := range req.Waiting {
		if w.Title == "Persist a task from your endpoint" {
			persist = &req.Waiting[i]
		}
	}
	if persist == nil || len(persist.WaitsFor) != 2 {
		t.Errorf("waiting steps = %+v, want the persist step waiting for two others", req.Waiting)
	}

	if _, err := NewRequest(learning.Plan{}, learning.GoalStack, "", nil, nil, ""); !errors.Is(err, ErrNothingReady) {
		t.Errorf("empty plan: error = %v, want ErrNothingReady", err)
	}
}

func TestRecommendUsesAValidProposal(t *testing.T) {
	req := flagshipRequest(t, "Database first, please.")

	tests := []struct {
		name       string
		proposal   Proposal
		wantAction Action
		wantStep   learning.StepKey
	}{
		{"promotion of another ready step", promoteTable(), ActionPromote, stepTable},
		{
			name: "a justified keep",
			proposal: Proposal{
				Action: ActionKeep, Step: stepPort,
				Reason: "The endpoint needs Go basics first.", Exercise: "Port your slug function.", DoneWhen: "go test passes.",
			},
			wantAction: ActionKeep, wantStep: stepPort,
		},
		{
			name: "promoting the current step is a keep",
			proposal: Proposal{
				Action: ActionPromote, Step: stepPort,
				Reason: "  Stay here.  ", Exercise: "Port your slug function.", DoneWhen: "go test passes.",
			},
			wantAction: ActionKeep, wantStep: stepPort,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newService(answering(tt.proposal)).Recommend(t.Context(), req)
			if err != nil {
				t.Fatalf("Recommend: %v", err)
			}
			if !got.FromModel || got.Failure != nil {
				t.Fatalf("advice came from the fallback: %v", got.Failure)
			}
			if got.Action != tt.wantAction || got.Step != tt.wantStep {
				t.Errorf("advice = %s %s, want %s %s", got.Action, got.Step, tt.wantAction, tt.wantStep)
			}
			if got.Reason != strings.TrimSpace(tt.proposal.Reason) {
				t.Errorf("reason = %q, want it trimmed", got.Reason)
			}
		})
	}
}

// TestRecommendFallsBack covers every way the model can let the learner
// down. In each one the learner must still get the built-in exercise.
func TestRecommendFallsBack(t *testing.T) {
	req := flagshipRequest(t, "Let me persist a task right away.")
	builtin, err := Builtin(req)
	if err != nil {
		t.Fatalf("Builtin: %v", err)
	}
	with := func(edit func(*Proposal)) Proposer {
		p := promoteTable()
		edit(&p)
		return answering(p)
	}

	tests := []struct {
		name       string
		model      Proposer
		wantKind   Kind
		wantDetail string
		wantRetry  bool
	}{
		{name: "advisor switched off", model: nil, wantKind: KindDisabled},
		{name: "cli missing", model: failing(&claudecli.Error{Kind: claudecli.KindNotInstalled}), wantKind: KindNotInstalled},
		{name: "not signed in", model: failing(&claudecli.Error{Kind: claudecli.KindAuth}), wantKind: KindNotLoggedIn},
		{name: "usage limit", model: failing(&claudecli.Error{Kind: claudecli.KindRateLimited, Status: 429}), wantKind: KindRateLimited, wantRetry: true},
		{name: "cli timeout", model: failing(&claudecli.Error{Kind: claudecli.KindTimeout, Err: context.DeadlineExceeded}), wantKind: KindTimeout, wantRetry: true},
		{name: "unreadable output", model: failing(&claudecli.Error{Kind: claudecli.KindMalformed}), wantKind: KindUnreadable, wantRetry: true},
		{name: "model declined", model: failing(&claudecli.Error{Kind: claudecli.KindNoAnswer}), wantKind: KindNoAnswer, wantRetry: true},
		{name: "server error", model: failing(&claudecli.Error{Kind: claudecli.KindAPI, Status: 529}), wantKind: KindProviderError, wantRetry: true},
		{name: "unexpected error", model: failing(errors.New("boom")), wantKind: KindProviderError, wantRetry: true},
		{
			name: "model slower than the deadline",
			model: proposerFunc(func(ctx context.Context, _ Request) (Proposal, error) {
				<-ctx.Done()
				return Proposal{}, ctx.Err()
			}),
			wantKind: KindTimeout, wantRetry: true,
		},
		{
			name:       "blocked step chosen",
			model:      with(func(p *Proposal) { p.Step = stepPersist }),
			wantKind:   KindInvalidAdvice,
			wantDetail: "not ready yet",
			wantRetry:  true,
		},
		{
			name:       "invented step",
			model:      with(func(p *Proposal) { p.Step = "go.generics.v9" }),
			wantKind:   KindInvalidAdvice,
			wantDetail: "not ready yet",
			wantRetry:  true,
		},
		{
			name:       "unknown action",
			model:      with(func(p *Proposal) { p.Action = "skip" }),
			wantKind:   KindInvalidAdvice,
			wantDetail: "action that does not exist",
			wantRetry:  true,
		},
		{
			name:       "keep that names another step",
			model:      with(func(p *Proposal) { p.Action = ActionKeep }),
			wantKind:   KindInvalidAdvice,
			wantDetail: "named a different one",
			wantRetry:  true,
		},
		{
			name:       "empty exercise",
			model:      with(func(p *Proposal) { p.Exercise = " \n" }),
			wantKind:   KindInvalidAdvice,
			wantDetail: "exercise empty",
			wantRetry:  true,
		},
		{
			name:       "essay instead of a reason",
			model:      with(func(p *Proposal) { p.Reason = strings.Repeat("é", maxReason+1) }),
			wantKind:   KindInvalidAdvice,
			wantDetail: "longer than 500 characters",
			wantRetry:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := New(tt.model, 50*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))

			got, err := svc.Recommend(t.Context(), req)
			if err != nil {
				t.Fatalf("Recommend returned an error instead of a fallback: %v", err)
			}
			if got.FromModel || got.Failure == nil {
				t.Fatal("advice claims to come from the model")
			}
			if got.Failure.Kind != tt.wantKind {
				t.Errorf("failure kind = %s, want %s", got.Failure.Kind, tt.wantKind)
			}
			if !strings.Contains(got.Failure.Detail, tt.wantDetail) {
				t.Errorf("detail = %q, want it to contain %q", got.Failure.Detail, tt.wantDetail)
			}
			if got.Failure.Retryable() != tt.wantRetry {
				t.Errorf("Retryable() = %v, want %v", got.Failure.Retryable(), tt.wantRetry)
			}
			if got.Failure.Message() == "" {
				t.Error("failure has no message for the learner")
			}
			if !tt.wantRetry && got.Failure.Remedy() == "" {
				t.Error("a failure the learner must fix has no remedy")
			}
			if got.Proposal != builtin {
				t.Errorf("fallback proposal = %+v\nwant the built-in %+v", got.Proposal, builtin)
			}
		})
	}
}

func TestValidateSessionFit(t *testing.T) {
	req := flagshipRequest(t, "")
	// Both ready steps take 20 minutes. Make the table step too long.
	for i := range req.Ready {
		if req.Ready[i].Key == stepTable {
			req.Ready[i].Minutes = 45
		}
	}

	_, err := Validate(req, promoteTable())
	var invalid *InvalidError
	if !errors.As(err, &invalid) || !strings.Contains(invalid.Problem, "does not fit your 20-minute session") {
		t.Fatalf("error = %v, want a session-fit problem", err)
	}

	// With no session limit the same promotion is fine.
	req.SessionMinutes = 0
	if _, err := Validate(req, promoteTable()); err != nil {
		t.Errorf("Validate without a session limit: %v", err)
	}
}

func TestBuiltinReason(t *testing.T) {
	tests := []struct {
		name    string
		minutes int
		want    string
	}{
		{"fits", 20, "It is the next ready step and fits your 20-minute session."},
		{"nothing fits", 10, "No ready step fits 10 minutes. This is the next one, at about 20 minutes."},
		{"no limit", 0, "It is the next ready step on your path."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := flagshipRequest(t, "")
			req.SessionMinutes = tt.minutes
			got, err := Builtin(req)
			if err != nil {
				t.Fatalf("Builtin: %v", err)
			}
			if got.Reason != tt.want {
				t.Errorf("reason = %q, want %q", got.Reason, tt.want)
			}
			if got.Action != ActionKeep || got.Step != stepPort || got.Exercise == "" || got.DoneWhen == "" {
				t.Errorf("built-in proposal = %+v", got)
			}
		})
	}
}

func TestRecommendOneCallAtATime(t *testing.T) {
	req := flagshipRequest(t, "")
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	svc := newService(proposerFunc(func(context.Context, Request) (Proposal, error) {
		if calls.Add(1) == 1 { // only the first call is held up
			close(entered)
			<-release
		}
		return promoteTable(), nil
	}))

	first := make(chan Advice, 1)
	go func() {
		advice, err := svc.Recommend(t.Context(), req)
		if err != nil {
			t.Errorf("first Recommend: %v", err)
		}
		first <- advice
	}()
	<-entered

	second, err := svc.Recommend(t.Context(), req)
	if err != nil {
		t.Fatalf("second Recommend: %v", err)
	}
	if second.Failure == nil || second.Failure.Kind != KindBusy {
		t.Errorf("second request: failure = %v, want busy", second.Failure)
	}

	close(release)
	if advice := <-first; !advice.FromModel {
		t.Errorf("first request fell back: %v", advice.Failure)
	}

	// The slot is free again.
	third, err := svc.Recommend(t.Context(), req)
	if err != nil || !third.FromModel {
		t.Errorf("third request: advice from model = %v, err = %v", third.FromModel, err)
	}
}

func TestRecommendCallerGone(t *testing.T) {
	req := flagshipRequest(t, "")
	ctx, cancel := context.WithCancel(t.Context())
	svc := newService(proposerFunc(func(ctx context.Context, _ Request) (Proposal, error) {
		cancel() // the browser disconnects while the model is thinking
		<-ctx.Done()
		return Proposal{}, ctx.Err()
	}))

	_, err := svc.Recommend(ctx, req)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestParseFault(t *testing.T) {
	tests := []struct {
		in      string
		want    Fault
		wantErr bool
	}{
		{in: "", want: Fault{}},
		{in: "2:timeout", want: Fault{Call: 2, Kind: KindTimeout}},
		{in: "1:invalid_advice", want: Fault{Call: 1, Kind: KindInvalidAdvice}},
		{in: "timeout", wantErr: true},
		{in: "0:timeout", wantErr: true},
		{in: "x:timeout", wantErr: true},
		{in: "2:explode", wantErr: true},
		{in: "2:busy", wantErr: true}, // busy is produced by the service, not the model
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseFault(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("fault = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestWithFault(t *testing.T) {
	req := flagshipRequest(t, "")

	for _, kind := range []Kind{KindUnreadable, KindNotLoggedIn, KindInvalidAdvice, KindTimeout} {
		t.Run(string(kind), func(t *testing.T) {
			svc := New(WithFault(answering(promoteTable()), Fault{Call: 2, Kind: kind}),
				100*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))

			for call := 1; call <= 3; call++ {
				got, err := svc.Recommend(t.Context(), req)
				if err != nil {
					t.Fatalf("call %d: %v", call, err)
				}
				if call != 2 {
					if !got.FromModel {
						t.Errorf("call %d fell back: %v", call, got.Failure)
					}
					continue
				}
				if got.Failure == nil || got.Failure.Kind != kind || !got.Failure.Simulated {
					t.Fatalf("call 2: failure = %+v, want a simulated %s", got.Failure, kind)
				}
				if !strings.HasPrefix(got.Failure.Message(), "Simulated failure.") {
					t.Errorf("message %q does not say the failure is simulated", got.Failure.Message())
				}
			}
		})
	}

	if p := answering(promoteTable()); WithFault(p, Fault{}) == nil {
		t.Error("WithFault with no fault returned nil")
	}
}

// TestBuildPromptGolden pins the exact text sent to the model, so a change
// to the prompt is always a visible change in review.
func TestBuildPromptGolden(t *testing.T) {
	prompt, err := buildPrompt(flagshipRequest(t, "I've shipped Express middleware. Can I get an endpoint working before standup?"))
	if err != nil {
		t.Fatalf("buildPrompt: %v", err)
	}
	var schema any
	if err := json.Unmarshal(prompt.Schema, &schema); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	prettySchema, err := json.MarshalIndent(schema, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("=== system ===\n%s\n\n=== user ===\n%s\n\n=== schema ===\n%s\n", prompt.System, prompt.User, prettySchema)

	golden := filepath.Join("testdata", "prompt.golden")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/advisor -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("prompt differs from %s; run go test ./internal/advisor -update and review the diff\n%s", golden, got)
	}
}

// TestLiveAdvisor asks the real model the three questions the demo relies
// on and prints the answers for a person to judge. A fake can prove that
// illegal advice is rejected; only this shows whether the advice is any
// good. Run it with: SKILLPATH_LIVE=1 go test ./internal/advisor -run Live -v
func TestLiveAdvisor(t *testing.T) {
	if os.Getenv("SKILLPATH_LIVE") != "1" {
		t.Skip("set SKILLPATH_LIVE=1 to call the real claude CLI")
	}
	svc := New(NewClaude(&claudecli.Client{Bin: "claude", Model: "haiku"}), 30*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))

	for _, message := range []string{
		"I've shipped Express middleware. Can I get an endpoint working before standup?",
		"Skip the small stuff. I want to persist a task in SQLite right now.",
		"I only have ten minutes today.",
	} {
		t.Run(message, func(t *testing.T) {
			got, err := svc.Recommend(t.Context(), flagshipRequest(t, message))
			if err != nil {
				t.Fatalf("Recommend: %v", err)
			}
			if !got.FromModel {
				t.Fatalf("fell back: %s", got.Failure.Message())
			}
			t.Logf("\naction:   %s %s\nreason:   %s\nexercise: %s\ndone:     %s", got.Action, got.Step, got.Reason, got.Exercise, got.DoneWhen)
		})
	}
}

func TestValidateRefusesTextNobodyCanSee(t *testing.T) {
	req := flagshipRequest(t, "")
	for _, invisible := range []string{"​", "​‍ ⁠", "‎"} {
		p := promoteTable()
		p.Exercise = invisible
		if _, err := Validate(req, p); err == nil {
			t.Errorf("accepted an exercise of %q", invisible)
		}
	}
}
