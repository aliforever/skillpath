package advisor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aliforever/skillpath/internal/claudecli"
)

func TestReviewEveryCLIKind(t *testing.T) {
	req := flagshipRequest(t, "")
	want, _ := Builtin(req)
	for k, kind := range map[claudecli.Kind]Kind{
		claudecli.KindUnknown: KindProviderError, claudecli.KindAPI: KindProviderError, claudecli.KindExit: KindProviderError, claudecli.KindStart: KindProviderError, claudecli.KindCanceled: KindProviderError,
		claudecli.KindNoAnswer: KindNoAnswer, claudecli.KindAuth: KindNotLoggedIn, claudecli.KindRateLimited: KindRateLimited, claudecli.KindNotInstalled: KindNotInstalled, claudecli.KindTimeout: KindTimeout, claudecli.KindMalformed: KindUnreadable,
	} {
		err := fmt.Errorf("wrapper: %w", &claudecli.Error{Kind: k})
		got, e := newService(failing(err)).Recommend(t.Context(), req)
		if e != nil || got.Proposal != want || got.FromModel || got.Failure == nil || got.Failure.Kind != kind || !errors.Is(got.Failure, err) {
			t.Errorf("%v: %+v %v", k, got, e)
		}
	}
}

func TestReviewFaultKinds(t *testing.T) {
	req := flagshipRequest(t, "")
	want, _ := Builtin(req)
	for _, k := range kinds {
		fault, err := ParseFault("1:" + string(k))
		if k == KindBusy || k == KindDisabled {
			if err == nil {
				t.Fatal(k)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		svc := newService(WithFault(answering(promoteTable()), fault))
		svc.timeout = 10 * time.Millisecond
		got, err := svc.Recommend(t.Context(), req)
		if err != nil || got.Proposal != want || got.Failure == nil || got.Failure.Kind != k || !got.Failure.Simulated {
			t.Fatalf("%s: %+v %v", k, got, err)
		}
		next, err := svc.Recommend(t.Context(), req)
		if err != nil || !next.FromModel {
			t.Fatal("slot or fault did not reset", k, err)
		}
	}
}

func TestReviewSlotAfterPanicAndCancellation(t *testing.T) {
	req := flagshipRequest(t, "")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	svc := newService(proposerFunc(func(context.Context, Request) (Proposal, error) {
		calls++
		switch calls {
		case 1:
			panic("model")
		case 2:
			cancel()
			return Proposal{}, ctx.Err()
		}
		return promoteTable(), nil
	}))
	func() { defer func() { recover() }(); svc.Recommend(t.Context(), req) }()
	if _, err := svc.Recommend(ctx, req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if got, err := svc.Recommend(t.Context(), req); err != nil || !got.FromModel {
		t.Fatal("slot stayed occupied", err)
	}
}

func TestReviewIllegalTextAndCompleted(t *testing.T) {
	req := flagshipRequest(t, "")
	for _, edit := range []func(*Proposal){
		func(p *Proposal) { p.DoneWhen = " \t\n" }, func(p *Proposal) { p.Exercise = strings.Repeat("本", maxExercise+1) }, func(p *Proposal) { p.DoneWhen = strings.Repeat("本", maxDoneWhen+1) }, func(p *Proposal) { p.Action = "" }, func(p *Proposal) { p.Step = "" }, func(p *Proposal) { p.Step = stepPersist },
	} {
		p := promoteTable()
		edit(&p)
		if _, err := Validate(req, p); err == nil {
			t.Fatalf("accepted %+v", p)
		}
	}
	req.Ready = req.Ready[:1] // just the current step remains available
	if _, err := Validate(req, promoteTable()); err == nil {
		t.Fatal("accepted a step no longer offered")
	}
}
