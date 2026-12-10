package store

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

func TestReviewKeepAfterPromotion(t *testing.T) {
	f, snap := newFixture(t)
	a := Advice{Step: stepTable, Promote: true, Exercise: "Build it.", DoneWhen: "It runs.", Reason: "Practice."}
	for _, promote := range []bool{true, false} {
		a.Promote = promote
		next, err := f.AcceptAdvice(t.Context(), f.id, snap.Profile.Version, a)
		if err != nil {
			t.Fatal(err)
		}
		snap = next
		step, _ := snap.Plan.Next()
		if step.Key != stepTable {
			t.Fatalf("promote=%t: next = %s", promote, step.Key)
		}
	}
}

func TestReviewPanicReleasesTransaction(t *testing.T) {
	f, _ := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	func() {
		defer func() { recover() }()
		f.inTx(ctx, func(*sql.Tx) (int, error) { panic("callback") })
	}()
	probe, stop := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer stop()
	if _, err := f.Load(probe, f.id); err != nil {
		t.Fatal(err)
	}
}
