package main

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestParseFlags(t *testing.T) {
	cfg, err := parseFlags([]string{"-db", "x.db", "-advisor", "off", "-advisor-timeout", "5s"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}
	if cfg.db != "x.db" || cfg.advisor != "off" || cfg.advisorTimeout != 5*time.Second {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.listen != "127.0.0.1:8080" || cfg.model != "haiku" || cfg.claudeBin != "claude" {
		t.Errorf("defaults = %+v", cfg)
	}

	if _, err := parseFlags([]string{"serve"}, io.Discard); err == nil {
		t.Error("a stray argument was accepted")
	}
}

func TestNewAdvisor(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	base := config{advisor: "claude", claudeBin: "claude", model: "haiku", advisorTimeout: time.Second}

	tests := []struct {
		name    string
		edit    func(*config)
		wantErr string
	}{
		{name: "claude", edit: func(*config) {}},
		{name: "off", edit: func(c *config) { c.advisor = "off" }},
		{name: "with a fault", edit: func(c *config) { c.demoFault = "2:timeout" }},
		{name: "unknown advisor", edit: func(c *config) { c.advisor = "gpt" }, wantErr: "-advisor must be claude or off"},
		{name: "bad fault", edit: func(c *config) { c.demoFault = "soon" }, wantErr: "-demo-fault"},
		{name: "no time allowed", edit: func(c *config) { c.advisorTimeout = 0 }, wantErr: "-advisor-timeout must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			tt.edit(&cfg)
			svc, err := newAdvisor(cfg, logger)
			if tt.wantErr == "" {
				if err != nil || svc == nil {
					t.Fatalf("newAdvisor: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}
