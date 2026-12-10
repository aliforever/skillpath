package advisor

import "testing"

func TestReviewInvisibleExercise(t *testing.T) {
	p := promoteTable()
	p.Exercise = "\x00"
	got, err := newService(answering(p)).Recommend(t.Context(), flagshipRequest(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if got.FromModel || got.Failure == nil || got.Failure.Kind != KindInvalidAdvice {
		t.Fatalf("fromModel=%t exercise=%q failure=%v", got.FromModel, got.Exercise, got.Failure)
	}
}
