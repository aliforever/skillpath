package store

import (
	"errors"
	"testing"
)

func TestReviewBlockedKeep(t *testing.T) {
	f, s := newFixture(t)
	_, err := f.AcceptAdvice(t.Context(), f.id, s.Profile.Version, Advice{
		Step: stepPersist, Exercise: "Build it.", DoneWhen: "It runs.", Reason: "Practice.",
	})
	if !errors.Is(err, ErrNotReady) {
		t.Fatalf("blocked keep: %v", err)
	}
}

func TestReviewLabelRoundTrip(t *testing.T) {
	f, _ := newFixture(t)
	const label = "one\x00two"
	s, err := f.Create(t.Context(), label)
	var field *FieldError
	if errors.As(err, &field) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if s.Profile.Label != label {
		t.Fatalf("saved label as %q", s.Profile.Label)
	}
}
