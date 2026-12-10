// Package advisor is the agent feature. A learner says what they want
// from their next session; a model answers by choosing among the steps
// the plan allows and tailoring the exercise to the learner's experience.
//
// The model never decides what is allowed. The server offers the ready
// steps, checks the answer against them, and has a built-in answer ready
// before the model is asked, so every failure still ends with an exercise
// the learner can do.
package advisor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aliforever/skillpath/internal/learning"
)

// ErrNothingReady reports that the plan has no step to advise on.
var ErrNothingReady = errors.New("no step is ready")

// Action is what the advisor proposes to do with the plan.
type Action string

const (
	// ActionKeep stays on the step the plan recommends.
	ActionKeep Action = "keep"
	// ActionPromote brings a different ready step forward.
	ActionPromote Action = "promote"
)

// Candidate is a ready step the advisor may choose.
type Candidate struct {
	Key       learning.StepKey
	Skill     string
	Title     string
	Objective string
	Task      string
	DoneWhen  string
	Minutes   int
}

// Waiting is a step that cannot be chosen yet, and what it waits for.
type Waiting struct {
	Title    string
	WaitsFor []string
}

// Experience is what the learner said about one skill.
type Experience struct {
	Skill string
	Level string
	Note  string
}

// Request is one question to the advisor: the learner's situation, their
// message, and the moves that are allowed.
type Request struct {
	GoalKind       learning.GoalKind
	Goal           string
	Experience     []Experience
	Message        string
	SessionMinutes int
	// Current is the ready step the plan recommends.
	Current learning.StepKey
	Ready   []Candidate
	Waiting []Waiting
}

// maxWaiting bounds how many blocked steps are described to the model.
const maxWaiting = 8

// NewRequest describes a plan to the advisor. skillName resolves the
// skills named in assessments. It returns ErrNothingReady when the plan
// has no ready step.
func NewRequest(plan learning.Plan, goalKind learning.GoalKind, goal string, assessments []learning.Assessment,
	skillName func(learning.SkillID) string, message string) (Request, error) {
	next, ok := plan.Next()
	if !ok {
		return Request{}, ErrNothingReady
	}
	req := Request{
		GoalKind:       goalKind,
		Goal:           goal,
		Message:        message,
		SessionMinutes: plan.SessionMinutes(),
		Current:        next.Key,
	}
	for _, a := range assessments {
		if a.Level == learning.LevelNew && a.Experience == "" {
			continue
		}
		req.Experience = append(req.Experience, Experience{Skill: skillName(a.Skill), Level: a.Level.String(), Note: a.Experience})
	}

	titles := make(map[learning.StepKey]string, len(plan.Steps))
	for _, s := range plan.Steps {
		titles[s.Key] = s.Title
	}
	for _, s := range plan.Steps {
		switch {
		case s.State == learning.StateReady:
			req.Ready = append(req.Ready, Candidate{
				Key: s.Key, Skill: s.SkillName, Title: s.Title, Objective: s.Objective,
				Task: s.Task, DoneWhen: s.DoneWhen, Minutes: s.Minutes,
			})
		case len(req.Waiting) < maxWaiting:
			w := Waiting{Title: s.Title}
			for _, k := range s.BlockedBy {
				w.WaitsFor = append(w.WaitsFor, titles[k])
			}
			req.Waiting = append(req.Waiting, w)
		}
	}
	return req, nil
}

// candidate returns the ready step with the given key.
func (r Request) candidate(key learning.StepKey) (Candidate, bool) {
	for _, c := range r.Ready {
		if c.Key == key {
			return c, true
		}
	}
	return Candidate{}, false
}

// fits reports whether the candidate can be done in the learner's session.
func (r Request) fits(c Candidate) bool {
	return r.SessionMinutes <= 0 || c.Minutes <= r.SessionMinutes
}

// Proposal is an answer to a Request.
type Proposal struct {
	Action Action
	Step   learning.StepKey
	// Reason explains the choice to the learner.
	Reason string
	// Exercise is what to do in this session.
	Exercise string
	// DoneWhen is how the learner can tell they finished.
	DoneWhen string

	// simulated marks an answer produced by fault injection.
	simulated bool
}

// Proposer answers a Request. The real implementation asks a model; tests
// and the demo fault switch substitute their own.
type Proposer interface {
	Propose(ctx context.Context, req Request) (Proposal, error)
}

// Advice is what the learner is shown: a proposal that is valid for their
// plan, and where it came from.
type Advice struct {
	Proposal
	// FromModel reports whether the model wrote the proposal. When it is
	// false the proposal is the built-in one and Failure says why.
	FromModel bool
	Failure   *Failure
}

// Service answers requests with a model's proposal when there is a valid
// one and with the built-in proposal otherwise.
type Service struct {
	model   Proposer
	timeout time.Duration
	log     *slog.Logger
	// slot admits one model call at a time. A local, single-learner
	// service gains nothing from parallel calls, and a second request
	// should get an answer now instead of queueing behind the first.
	slot chan struct{}
}

// New returns a Service. A nil model means the advisor is switched off:
// every request gets the built-in proposal.
func New(model Proposer, timeout time.Duration, log *slog.Logger) *Service {
	return &Service{model: model, timeout: timeout, log: log, slot: make(chan struct{}, 1)}
}

// Recommend answers the request. A model failure of any kind is not an
// error: the result is then the built-in proposal with the failure
// attached. Errors are reserved for requests that cannot be answered at
// all: nothing is ready, or the caller went away.
func (s *Service) Recommend(ctx context.Context, req Request) (Advice, error) {
	// Work out the built-in answer before asking anyone, so no failure
	// below can leave the learner without one.
	builtin, err := Builtin(req)
	if err != nil {
		return Advice{}, err
	}
	fallback := func(f *Failure) (Advice, error) {
		return Advice{Proposal: builtin, Failure: f}, nil
	}

	if s.model == nil {
		return fallback(&Failure{Kind: KindDisabled})
	}
	select {
	case s.slot <- struct{}{}:
		defer func() { <-s.slot }()
	default:
		return fallback(&Failure{Kind: KindBusy})
	}

	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	start := time.Now()
	proposal, err := s.model.Propose(callCtx, req)
	elapsed := time.Since(start)
	if err == nil {
		// An answer that arrives after the deadline is late, however
		// good it is: the learner was promised an answer within it.
		err = callCtx.Err()
	}

	if err != nil {
		if ctx.Err() != nil {
			// The caller left; there is nobody to show a fallback to.
			return Advice{}, fmt.Errorf("advisor: %w", ctx.Err())
		}
		failure := classify(err)
		s.log.WarnContext(ctx, "advisor fell back", "kind", failure.Kind, "simulated", failure.Simulated, "elapsed", elapsed, "err", err)
		return fallback(failure)
	}

	valid, err := Validate(req, proposal)
	if err != nil {
		failure := &Failure{Kind: KindInvalidAdvice, Simulated: proposal.simulated, Err: err}
		var invalid *InvalidError
		if errors.As(err, &invalid) {
			failure.Detail = invalid.Problem
		}
		s.log.WarnContext(ctx, "advisor fell back", "kind", failure.Kind, "simulated", failure.Simulated, "elapsed", elapsed, "err", err)
		return fallback(failure)
	}
	s.log.InfoContext(ctx, "advisor answered", "action", valid.Action, "step", valid.Step, "elapsed", elapsed)
	return Advice{Proposal: valid, FromModel: true}, nil
}

// Builtin is the proposal the service can always make: stay on the step
// the plan recommends, with the exercise as its author wrote it.
func Builtin(req Request) (Proposal, error) {
	current, ok := req.candidate(req.Current)
	if !ok {
		return Proposal{}, ErrNothingReady
	}
	p := Proposal{
		Action:   ActionKeep,
		Step:     current.Key,
		Exercise: current.Task,
		DoneWhen: current.DoneWhen,
	}
	switch {
	case req.SessionMinutes <= 0:
		p.Reason = "It is the next ready step on your path."
	case req.fits(current):
		p.Reason = fmt.Sprintf("It is the next ready step and fits your %d-minute session.", req.SessionMinutes)
	default:
		p.Reason = fmt.Sprintf("No ready step fits %d minutes. This is the next one, at about %d minutes.", req.SessionMinutes, current.Minutes)
	}
	return p, nil
}
