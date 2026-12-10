package main

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type codexListening chan struct{}

func (c codexListening) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "msg=listening") {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	return len(p), nil
}

func TestReviewShutdownAndFlags(t *testing.T) {
	for _, args := range [][]string{{"-unknown"}, {"-advisor=missing"}, {"-advisor-timeout=-3s"}, {"-advisor-timeout=never"}, {"-demo-fault=1:disabled"}, {"-demo-fault=1:busy"}} {
		if err := run(t.Context(), args, io.Discard); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if err := run(t.Context(), []string{"-help"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	listening := make(codexListening, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"-advisor=off", "-listen=127.0.0.1:0", "-db", filepath.Join(t.TempDir(), "shutdown.db")}, listening)
	}()
	select {
	case <-listening:
	case err := <-done:
		t.Fatalf("startup: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("startup timeout")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(shutdownGrace + time.Second):
		t.Fatal("shutdown stuck")
	}
}
