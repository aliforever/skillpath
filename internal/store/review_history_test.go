package store

import (
	"testing"
	"time"

	"github.com/aliforever/skillpath/internal/learning"
)

func TestReviewCompletionChronology(t *testing.T) {
	f, s := newFixture(t)
	clock := time.Unix(100, 0)
	f.now = func() time.Time { clock = clock.Add(time.Millisecond); return clock }
	// Actual completion order is the reverse of step-key order.
	for _, key := range []learning.StepKey{stepTable, stepPort} {
		var err error
		s, err = f.Complete(t.Context(), f.id, s.Profile.Version, key)
		if err != nil {
			t.Fatal(err)
		}
	}
	if s.Profile.Completions[0].Step != stepTable {
		t.Fatalf("first completion = %s", s.Profile.Completions[0].Step)
	}
}
