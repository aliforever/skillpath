package claudecli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func init() {
	marker := os.Getenv("SKILLPATH_CODEX_TREE_MARKER")
	switch os.Getenv("SKILLPATH_CODEX_TREE_ROLE") {
	case "child":
		exe, err := os.Executable()
		if err != nil {
			os.Exit(2)
		}
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), "SKILLPATH_CODEX_TREE_ROLE=grandchild")
		if err := cmd.Run(); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	case "grandchild":
		if err := os.WriteFile(marker, nil, 0600); err != nil {
			os.Exit(2)
		}
		// Finite lifetime even if the parent fails to clean up.
		time.Sleep(time.Second)
		if err := os.WriteFile(marker+".finished", nil, 0600); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
}

func TestReviewCancelStopsProcessTree(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "started")
	c := Client{Bin: exe, extraEnv: []string{"SKILLPATH_CODEX_TREE_MARKER=" + marker, "SKILLPATH_CODEX_TREE_ROLE=child"}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.Ask[echo](ctx, testPrompt); done <- err }()
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("grandchild failed to start: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker + ".finished"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid timing: %v", err)
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := os.Stat(marker + ".finished"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("descendant finished work after cancellation: %v", err)
	}
}
