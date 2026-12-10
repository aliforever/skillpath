package main

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestReviewWriteDeadlineFits(t *testing.T) {
	cfg, err := parseFlags([]string{"-advisor-timeout=2562047h47m16s"}, io.Discard)
	if err != nil {
		return
	}
	_, err = newAdvisor(cfg, slog.New(slog.DiscardHandler))
	if err == nil && cfg.advisorTimeout+15*time.Second <= 0 {
		t.Fatalf("accepted timeout yields %v write deadline", cfg.advisorTimeout+15*time.Second)
	}
}
