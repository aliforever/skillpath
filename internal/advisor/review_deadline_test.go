package advisor

import (
	"context"
	"testing"
	"time"
)

func TestReviewAnswerAfterDeadline(t *testing.T) {
	svc := newService(proposerFunc(func(ctx context.Context, _ Request) (Proposal, error) {
		<-ctx.Done()
		return promoteTable(), nil
	}))
	svc.timeout = time.Millisecond
	got, err := svc.Recommend(t.Context(), flagshipRequest(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if got.FromModel || got.Failure == nil || got.Failure.Kind != KindTimeout {
		t.Fatalf("fromModel=%t failure=%v", got.FromModel, got.Failure)
	}
}
