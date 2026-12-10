package claudecli

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeEnv, when set in the environment, turns this test binary into a
// stand-in for the claude CLI. Its value picks the behaviour.
const fakeEnv = "SKILLPATH_FAKE_CLAUDE"

var (
	//go:embed testdata/api_error.json
	apiErrorEnvelope []byte
	//go:embed testdata/no_credential.json
	noCredentialEnvelope []byte
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeEnv); mode != "" {
		os.Exit(fakeClaude(mode))
	}
	os.Exit(m.Run())
}

// fakeClaude behaves like the CLI in one particular way and returns the
// exit code.
func fakeClaude(mode string) int {
	switch mode {
	case "echo":
		// Answer with what was received, so the test can check the
		// arguments and stdin that reached the process.
		stdin, _ := io.ReadAll(os.Stdin)
		answer, _ := json.Marshal(echo{Args: os.Args[1:], Stdin: string(stdin)})
		fmt.Printf(`{"type":"result","is_error":false,"structured_output":%s}`, answer)
		return 0
	case "wrong-shape":
		fmt.Print(`{"type":"result","is_error":false,"structured_output":{"unexpected":true}}`)
		return 0
	case "api-error":
		os.Stdout.Write(apiErrorEnvelope)
		return 1
	case "no-credential":
		os.Stdout.Write(noCredentialEnvelope)
		return 1
	case "garbage":
		fmt.Print("Segmentation fault")
		return 0
	case "flood":
		chunk := strings.Repeat("x", 64<<10)
		for range 2 * maxStdout / len(chunk) {
			fmt.Print(chunk)
		}
		return 0
	case "crash":
		fmt.Fprint(os.Stderr, "fatal: something broke\n")
		return 3
	case "hang":
		time.Sleep(time.Minute)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown fake mode %q\n", mode)
		return 2
	}
}

type echo struct {
	Args  []string `json:"args"`
	Stdin string   `json:"stdin"`
}

func fakeClient(t *testing.T, mode string) *Client {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return &Client{Bin: exe, Model: "test-model", extraEnv: []string{fakeEnv + "=" + mode}}
}

var testPrompt = Prompt{
	System: "You are a test.",
	User:   "learner text with \"quotes\" and --flags",
	Schema: json.RawMessage(`{"type":"object"}`),
}

func TestAskPassesPromptToTheProcess(t *testing.T) {
	got, err := fakeClient(t, "echo").Ask[echo](t.Context(), testPrompt)
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}

	if got.Stdin != testPrompt.User {
		t.Errorf("stdin = %q, want the user prompt", got.Stdin)
	}
	if slices.Contains(got.Args, testPrompt.User) {
		t.Error("learner text was passed as an argument")
	}
	// Each flag must be followed by its value, including the empty ones.
	for flag, want := range map[string]string{
		"--output-format":   "json",
		"--model":           "test-model",
		"--tools":           "",
		"--setting-sources": "",
		"--system-prompt":   testPrompt.System,
		"--json-schema":     string(testPrompt.Schema),
	} {
		i := slices.Index(got.Args, flag)
		if i < 0 || i+1 >= len(got.Args) {
			t.Errorf("flag %s is missing", flag)
			continue
		}
		if got.Args[i+1] != want {
			t.Errorf("%s = %q, want %q", flag, got.Args[i+1], want)
		}
	}
}

func TestAskFailures(t *testing.T) {
	tests := []struct {
		mode       string
		wantKind   Kind
		wantStatus int
		wantDetail string
	}{
		{mode: "wrong-shape", wantKind: KindMalformed, wantDetail: "expected shape"},
		{mode: "api-error", wantKind: KindAPI, wantStatus: 404},
		{mode: "no-credential", wantKind: KindAuth},
		{mode: "garbage", wantKind: KindMalformed},
		{mode: "flood", wantKind: KindMalformed, wantDetail: "exceeded"},
		{mode: "crash", wantKind: KindExit, wantDetail: "exit code 3: fatal: something broke"},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			_, err := fakeClient(t, tt.mode).Ask[echo](t.Context(), testPrompt)

			var cliErr *Error
			if !errors.As(err, &cliErr) {
				t.Fatalf("error = %v, want a *Error", err)
			}
			if cliErr.Kind != tt.wantKind || cliErr.Status != tt.wantStatus {
				t.Errorf("got %v with status %d, want %v with status %d", cliErr.Kind, cliErr.Status, tt.wantKind, tt.wantStatus)
			}
			if !strings.Contains(cliErr.Detail, tt.wantDetail) {
				t.Errorf("detail = %q, want it to contain %q", cliErr.Detail, tt.wantDetail)
			}
		})
	}
}

func TestAskStopsAHangingProcess(t *testing.T) {
	tests := []struct {
		name     string
		ctx      func(context.Context) (context.Context, context.CancelFunc)
		wantKind Kind
		wantIs   error
	}{
		{
			name: "deadline",
			ctx: func(ctx context.Context) (context.Context, context.CancelFunc) {
				return context.WithTimeout(ctx, 300*time.Millisecond)
			},
			wantKind: KindTimeout,
			wantIs:   context.DeadlineExceeded,
		},
		{
			name: "caller cancels",
			ctx: func(ctx context.Context) (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(ctx)
				time.AfterFunc(300*time.Millisecond, cancel)
				return ctx, cancel
			},
			wantKind: KindCanceled,
			wantIs:   context.Canceled,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := tt.ctx(t.Context())
			defer cancel()

			start := time.Now()
			_, err := fakeClient(t, "hang").Ask[echo](ctx, testPrompt)
			elapsed := time.Since(start)

			var cliErr *Error
			if !errors.As(err, &cliErr) || cliErr.Kind != tt.wantKind {
				t.Fatalf("error = %v, want kind %v", err, tt.wantKind)
			}
			if !errors.Is(err, tt.wantIs) {
				t.Errorf("error does not wrap %v", tt.wantIs)
			}
			// The child sleeps for a minute; returning promptly proves it
			// was killed and its pipes were released.
			if limit := 300*time.Millisecond + killGrace + 3*time.Second; elapsed > limit {
				t.Errorf("Ask took %v, want under %v", elapsed, limit)
			}
		})
	}
}

func TestAskExecutableProblems(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		c := &Client{Bin: "skillpath-no-such-claude", Model: "m"}
		_, err := c.Ask[echo](t.Context(), testPrompt)

		var cliErr *Error
		if !errors.As(err, &cliErr) || cliErr.Kind != KindNotInstalled {
			t.Fatalf("error = %v, want KindNotInstalled", err)
		}
	})

	t.Run("script shim", func(t *testing.T) {
		shim := filepath.Join(t.TempDir(), "claude.cmd")
		if err := os.WriteFile(shim, []byte("@echo off\r\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		c := &Client{Bin: shim, Model: "m"}
		_, err := c.Ask[echo](t.Context(), testPrompt)

		var cliErr *Error
		if !errors.As(err, &cliErr) || cliErr.Kind != KindNotInstalled {
			t.Fatalf("error = %v, want KindNotInstalled", err)
		}
		if !strings.Contains(cliErr.Detail, ".cmd") {
			t.Errorf("detail = %q, want it to name the script type", cliErr.Detail)
		}
	})
}

// TestLiveClaude calls the real CLI. It needs a signed-in installation, so
// it only runs when asked for: SKILLPATH_LIVE=1 go test ./internal/claudecli
func TestLiveClaude(t *testing.T) {
	if os.Getenv("SKILLPATH_LIVE") != "1" {
		t.Skip("set SKILLPATH_LIVE=1 to call the real claude CLI")
	}
	c := &Client{Bin: "claude", Model: "haiku"}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	type answer struct {
		Sum int `json:"sum"`
	}
	got, err := c.Ask[answer](ctx, Prompt{
		System: "Answer only through the structured output.",
		User:   "What is 19 + 23?",
		Schema: json.RawMessage(`{"type":"object","properties":{"sum":{"type":"integer"}},"required":["sum"],"additionalProperties":false}`),
	})
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if got.Sum != 42 {
		t.Errorf("sum = %d, want 42", got.Sum)
	}
}
