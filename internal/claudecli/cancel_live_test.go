package claudecli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

// TestLiveClaudeDeadline cuts a real call short and checks that Ask
// returns promptly with a timeout. Whether the CLI left a process behind
// cannot be asserted portably here; it was checked by hand against the
// process list (work log, D9).
func TestLiveClaudeDeadline(t *testing.T) {
	if os.Getenv("SKILLPATH_LIVE") != "1" {
		t.Skip("set SKILLPATH_LIVE=1 to call the real claude CLI")
	}
	c := &Client{Bin: "claude", Model: "haiku"}
	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := c.Ask[map[string]any](ctx, Prompt{
		System: "Answer only through the structured output.",
		User:   "Write a long story.",
		Schema: json.RawMessage(`{"type":"object","properties":{"story":{"type":"string"}},"required":["story"]}`),
	})
	elapsed := time.Since(start)

	var cliErr *Error
	if !errors.As(err, &cliErr) || cliErr.Kind != KindTimeout {
		t.Fatalf("error = %v, want KindTimeout", err)
	}
	if elapsed > 400*time.Millisecond+killGrace+time.Second {
		t.Errorf("Ask took %v after a 400ms deadline", elapsed)
	}
	t.Logf("returned after %v", elapsed)
}
