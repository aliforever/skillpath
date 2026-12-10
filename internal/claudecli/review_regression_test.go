package claudecli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

func init() {
	if os.Getenv("SKILLPATH_CODEX_EXIT7") == "1" {
		fmt.Fprint(os.Stdout, `{"type":"result","is_error":false,"structured_output":{"ok":true}}`)
		os.Exit(7)
	}
}

func TestReviewExitAfterAnswer(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{Bin: exe, extraEnv: []string{"SKILLPATH_CODEX_EXIT7=1"}}
	got, err := c.Ask[map[string]bool](t.Context(), testPrompt)
	var failure *Error
	if !errors.As(err, &failure) || failure.Kind != KindExit {
		t.Fatalf("answer=%v error=%v", got, err)
	}
}

func TestReviewEnvelopeDetailLimit(t *testing.T) {
	data := []byte(`{"type":"` + strings.Repeat("x", 4096) + `"}`)
	_, err := decodeEnvelope(data)
	var failure *Error
	if !errors.As(err, &failure) {
		t.Fatal(err)
	}
	if n := len(failure.Detail); n > maxDetail {
		t.Fatalf("detail is %d bytes", n)
	}
}
