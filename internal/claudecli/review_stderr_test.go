package claudecli

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func init() {
	if os.Getenv("SKILLPATH_CODEX_STDERR") == "1" {
		fmt.Fprint(os.Stderr, strings.Repeat("diagnostic\n", maxStderr))
		fmt.Print(`{"type":"result","is_error":false,"structured_output":{"ok":true}}`)
		os.Exit(0)
	}
}
func TestReviewNoisySuccess(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{Bin: exe, extraEnv: []string{"SKILLPATH_CODEX_STDERR=1"}}
	got, err := client.Ask[map[string]bool](t.Context(), testPrompt)
	if err != nil || !got["ok"] {
		t.Fatal(got, err)
	}
}
