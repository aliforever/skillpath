package advisor

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/aliforever/skillpath/internal/claudecli"
)

// Kind names a reason the built-in proposal was used instead of the
// model's. The values are stable codes for logs and tests.
type Kind string

const (
	KindDisabled      Kind = "disabled"
	KindNotInstalled  Kind = "not_installed"
	KindNotLoggedIn   Kind = "not_logged_in"
	KindBusy          Kind = "busy"
	KindRateLimited   Kind = "rate_limited"
	KindTimeout       Kind = "timeout"
	KindUnreadable    Kind = "unreadable"
	KindNoAnswer      Kind = "no_answer"
	KindInvalidAdvice Kind = "invalid_advice"
	KindProviderError Kind = "provider_error"
)

// kinds lists every Kind, for parsing.
var kinds = []Kind{
	KindDisabled, KindNotInstalled, KindNotLoggedIn, KindBusy, KindRateLimited,
	KindTimeout, KindUnreadable, KindNoAnswer, KindInvalidAdvice, KindProviderError,
}

// Failure explains why the model's proposal was not used.
type Failure struct {
	Kind Kind
	// Simulated reports that the failure was injected for a demonstration
	// and did not really happen.
	Simulated bool
	// Detail adds what was wrong with invalid advice, in words fit for
	// the learner.
	Detail string
	Err    error
}

func (f *Failure) Error() string {
	msg := "advisor: " + string(f.Kind)
	if f.Err != nil {
		msg += ": " + f.Err.Error()
	}
	return msg
}

func (f *Failure) Unwrap() error { return f.Err }

// Message tells the learner what happened.
func (f *Failure) Message() string {
	var msg string
	switch f.Kind {
	case KindDisabled:
		msg = "The advisor is switched off."
	case KindNotInstalled:
		msg = "The claude command was not found on this machine."
	case KindNotLoggedIn:
		msg = "Claude is not signed in on this machine."
	case KindBusy:
		msg = "The advisor is still answering another request."
	case KindRateLimited:
		msg = "Claude's usage limit has been reached."
	case KindTimeout:
		msg = "The advisor did not answer in time."
	case KindUnreadable:
		msg = "The advisor's answer could not be read."
	case KindNoAnswer:
		msg = "The advisor declined to answer."
	case KindInvalidAdvice:
		msg = "The advisor suggested something your path does not allow"
		if f.Detail != "" {
			msg += ": " + f.Detail
		}
		msg += "."
	default:
		msg = "The advisor could not be reached."
	}
	if f.Simulated {
		msg = "Simulated failure. " + msg
	}
	return msg
}

// Remedy tells the learner what to do about it, or is empty when trying
// again is all there is.
func (f *Failure) Remedy() string {
	switch f.Kind {
	case KindDisabled:
		return "Start skillpath without -advisor=off to get personal advice."
	case KindNotInstalled:
		return "Install Claude Code, or start skillpath with -claude-bin pointing at the claude executable."
	case KindNotLoggedIn:
		return "Run claude in a terminal and sign in, then ask again."
	default:
		return ""
	}
}

// Retryable reports whether asking again could succeed without the
// learner changing anything on the machine.
func (f *Failure) Retryable() bool {
	switch f.Kind {
	case KindDisabled, KindNotInstalled, KindNotLoggedIn:
		return false
	default:
		return true
	}
}

// classify turns any error from a Proposer into a Failure.
func classify(err error) *Failure {
	var failure *Failure
	if errors.As(err, &failure) {
		return failure
	}

	kind := KindProviderError
	var cliErr *claudecli.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		kind = KindTimeout
	case errors.As(err, &cliErr):
		switch cliErr.Kind {
		case claudecli.KindTimeout:
			kind = KindTimeout
		case claudecli.KindNotInstalled:
			kind = KindNotInstalled
		case claudecli.KindAuth:
			kind = KindNotLoggedIn
		case claudecli.KindRateLimited:
			kind = KindRateLimited
		case claudecli.KindMalformed:
			kind = KindUnreadable
		case claudecli.KindNoAnswer:
			kind = KindNoAnswer
		}
	}
	return &Failure{Kind: kind, Err: err}
}

// Fault describes one failure to inject, so that failure handling can be
// shown on demand and tested without breaking anything for real.
type Fault struct {
	// Call is which call to the model fails, counting from 1.
	Call int
	Kind Kind
}

// ParseFault reads a fault written as "call:kind", such as "2:timeout".
// The empty string means no fault.
func ParseFault(s string) (Fault, error) {
	if s == "" {
		return Fault{}, nil
	}
	call, kind, ok := strings.Cut(s, ":")
	n, err := strconv.Atoi(call)
	if !ok || err != nil || n < 1 {
		return Fault{}, fmt.Errorf("fault %q: want call:kind with call counted from 1, such as 2:timeout", s)
	}
	for _, k := range kinds {
		if string(k) == kind && k != KindDisabled && k != KindBusy {
			return Fault{Call: n, Kind: k}, nil
		}
	}
	return Fault{}, fmt.Errorf("fault %q: unknown failure kind %q", s, kind)
}

// simulatedDelay is how long a simulated timeout keeps the learner
// waiting: long enough to see the waiting state, short enough for a demo.
const simulatedDelay = 3 * time.Second

// WithFault wraps a Proposer so that one call fails in the given way.
// Every other call goes to next unchanged. A zero Fault returns next.
func WithFault(next Proposer, fault Fault) Proposer {
	if fault.Call == 0 {
		return next
	}
	return &faulty{next: next, fault: fault}
}

type faulty struct {
	next  Proposer
	fault Fault
	calls atomic.Int64
}

func (f *faulty) Propose(ctx context.Context, req Request) (Proposal, error) {
	if f.calls.Add(1) != int64(f.fault.Call) {
		return f.next.Propose(ctx, req)
	}
	switch f.fault.Kind {
	case KindTimeout:
		// Wait on a deadline as a slow model call would, then fail the
		// way a deadline fails.
		waitCtx, cancel := context.WithTimeout(ctx, simulatedDelay)
		defer cancel()
		<-waitCtx.Done()
		return Proposal{}, &Failure{Kind: KindTimeout, Simulated: true, Err: waitCtx.Err()}
	case KindInvalidAdvice:
		// A well-formed answer that names a step the plan does not offer,
		// so the ordinary validation is what rejects it.
		return Proposal{
			Action:    ActionPromote,
			Step:      "simulated.step-that-is-not-ready",
			Reason:    "Simulated.",
			Exercise:  "Simulated.",
			DoneWhen:  "Simulated.",
			simulated: true,
		}, nil
	default:
		return Proposal{}, &Failure{Kind: f.fault.Kind, Simulated: true}
	}
}
