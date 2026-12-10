package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Limits on what is kept of the CLI's output. Anything beyond them is
// read and thrown away, so the child never blocks on a full pipe.
const (
	maxStdout = 256 << 10
	maxStderr = 8 << 10
)

// killGrace is how long Run waits for the child's pipes to close after
// the process was killed, in case a descendant still holds them.
const killGrace = 2 * time.Second

// Client runs the claude CLI in headless mode. The zero value is not
// usable; set Bin and Model.
type Client struct {
	// Bin is the executable: a name to look up on PATH, or a path. It is
	// resolved on every call, so installing the CLI needs no restart.
	Bin string
	// Model is the model alias or ID passed to the CLI.
	Model string

	// extraEnv is added to the child's environment. Tests use it to turn
	// the test binary into a stand-in for the CLI.
	extraEnv []string
}

// Prompt is one question for the model.
type Prompt struct {
	// System replaces the CLI's own system prompt.
	System string
	// User is sent on stdin, so learner text never becomes an argument.
	User string
	// Schema is the JSON Schema the answer must satisfy.
	Schema json.RawMessage
}

// Ask sends the prompt and decodes the schema-validated answer into a T.
// Every failure is a *Error. A cancelled or expired ctx kills the CLI.
func (c *Client) Ask[T any](ctx context.Context, p Prompt) (T, error) {
	var answer T
	raw, err := c.run(ctx, p)
	if err != nil {
		return answer, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&answer); err != nil {
		var zero T
		return zero, &Error{Kind: KindMalformed, Detail: "answer does not have the expected shape", Err: err}
	}
	return answer, nil
}

func (c *Client) run(ctx context.Context, p Prompt) (json.RawMessage, error) {
	path, err := c.resolve()
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, path, c.args(p)...)
	// Run outside any project so the CLI finds no local instructions.
	cmd.Dir = os.TempDir()
	cmd.Stdin = strings.NewReader(p.User)
	stdout := &capped{limit: maxStdout}
	stderr := &capped{limit: maxStderr}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = killGrace
	if len(c.extraEnv) > 0 {
		cmd.Env = append(os.Environ(), c.extraEnv...)
	}

	runErr := runTree(cmd)
	if runErr != nil {
		// A deadline or cancellation kills the child, which then looks
		// like any other failed exit. The context tells them apart.
		switch ctxErr := ctx.Err(); {
		case errors.Is(ctxErr, context.DeadlineExceeded):
			return nil, &Error{Kind: KindTimeout, Err: ctxErr}
		case ctxErr != nil:
			return nil, &Error{Kind: KindCanceled, Err: ctxErr}
		}
	}
	if stdout.overflowed {
		return nil, &Error{Kind: KindMalformed, Detail: fmt.Sprintf("output exceeded %d bytes", maxStdout)}
	}

	answer, envErr := decodeEnvelope(stdout.buf.Bytes())
	if runErr == nil {
		return answer, envErr
	}

	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) {
		return nil, &Error{Kind: KindStart, Err: runErr}
	}
	// The CLI exits non-zero when the model call fails, and still prints
	// an envelope that says why. Prefer that explanation.
	var cliErr *Error
	if errors.As(envErr, &cliErr) && cliErr.Kind != KindMalformed {
		return nil, cliErr
	}
	// Anything else is a failed run, even when an answer was printed: a
	// process that reports failure is not taken at its word about success.
	detail := fmt.Sprintf("exit code %d", exitErr.ExitCode())
	if said := strings.TrimSpace(stderr.buf.String()); said != "" {
		detail += ": " + said
	} else if envErr == nil {
		detail += " after printing an answer"
	}
	return nil, &Error{Kind: KindExit, Detail: truncate(detail, maxDetail)}
}

// scriptExtensions are launchers that cannot be started as a process
// directly on Windows, such as the shims some package managers install.
var scriptExtensions = []string{".cmd", ".bat", ".ps1"}

func (c *Client) resolve() (string, error) {
	path, err := exec.LookPath(c.Bin)
	if err != nil {
		return "", &Error{Kind: KindNotInstalled, Err: err}
	}
	if ext := strings.ToLower(filepath.Ext(path)); slices.Contains(scriptExtensions, ext) {
		return "", &Error{Kind: KindNotInstalled, Detail: "found a " + ext + " script instead of the native executable"}
	}
	// The call runs in another directory, so a path relative to this
	// one would no longer point at the executable.
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", &Error{Kind: KindNotInstalled, Err: err}
	}
	return abs, nil
}

// args builds the headless invocation: one answer as JSON, no tools, no
// MCP servers, no settings or instructions from disk, nothing saved.
func (c *Client) args(p Prompt) []string {
	return []string{
		"--print",
		"--output-format", "json",
		"--model", c.Model,
		"--tools", "",
		"--strict-mcp-config",
		"--setting-sources", "",
		"--no-session-persistence",
		"--disable-slash-commands",
		"--system-prompt", p.System,
		"--json-schema", string(p.Schema),
	}
}

// capped is a writer that keeps the first limit bytes and discards the
// rest without reporting an error.
type capped struct {
	buf        bytes.Buffer
	limit      int
	overflowed bool
}

var _ io.Writer = (*capped)(nil)

func (w *capped) Write(p []byte) (int, error) {
	if room := w.limit - w.buf.Len(); len(p) > room {
		w.overflowed = true
		w.buf.Write(p[:room])
	} else {
		w.buf.Write(p)
	}
	return len(p), nil
}
