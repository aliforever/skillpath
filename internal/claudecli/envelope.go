// Package claudecli runs the local claude command-line tool in headless
// mode and decodes its structured answer.
package claudecli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Kind classifies why a call to the CLI produced no usable answer.
type Kind int

const (
	// KindUnknown is a failure that fits no other kind.
	KindUnknown Kind = iota
	// KindMalformed means stdout was not the single JSON result object
	// the CLI documents.
	KindMalformed
	// KindAPI means the CLI ran but reported that the model call failed.
	KindAPI
	// KindNoAnswer means the call succeeded but carried no structured
	// output, which happens when the model declines to answer.
	KindNoAnswer
	// KindAuth means the CLI has no usable login.
	KindAuth
	// KindRateLimited means the account's usage limit was reached.
	KindRateLimited
	// KindNotInstalled means the executable could not be found or is not
	// something this package can run.
	KindNotInstalled
	// KindStart means the executable was found but could not be started.
	KindStart
	// KindExit means the CLI exited with a failure and explained nothing
	// on stdout.
	KindExit
	// KindTimeout means the caller's deadline passed first.
	KindTimeout
	// KindCanceled means the caller gave up first.
	KindCanceled
)

func (k Kind) String() string {
	switch k {
	case KindMalformed:
		return "malformed"
	case KindAPI:
		return "api"
	case KindNoAnswer:
		return "no_answer"
	case KindAuth:
		return "auth"
	case KindRateLimited:
		return "rate_limited"
	case KindNotInstalled:
		return "not_installed"
	case KindStart:
		return "start"
	case KindExit:
		return "exit"
	case KindTimeout:
		return "timeout"
	case KindCanceled:
		return "canceled"
	default:
		return "unknown"
	}
}

// Error is returned for every failed call. Detail is bounded and meant for
// logs; it is never shown to the learner.
type Error struct {
	Kind Kind
	// Status is the HTTP status the CLI reported for the model call, or
	// zero when it reported none.
	Status int
	Detail string
	Err    error
}

func (e *Error) Error() string {
	msg := "claude cli: " + e.Kind.String()
	if e.Status != 0 {
		msg += fmt.Sprintf(" (status %d)", e.Status)
	}
	if e.Detail != "" {
		msg += ": " + e.Detail
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

// maxDetail bounds how much CLI-authored text is kept in an Error.
const maxDetail = 200

// envelope is the part of the CLI's result object this package relies on.
// The CLI adds fields between versions, so unknown fields are ignored.
type envelope struct {
	Type             string          `json:"type"`
	IsError          bool            `json:"is_error"`
	APIErrorStatus   int             `json:"api_error_status"`
	APIError         string          `json:"api_error"`
	APIErrorType     string          `json:"api_error_type"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

// decodeEnvelope extracts the schema-validated answer from the CLI's
// stdout. The answer is in structured_output; the result field holds the
// same content as text and is only used to describe failures.
func decodeEnvelope(stdout []byte) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(stdout))

	var env envelope
	if err := dec.Decode(&env); err != nil {
		return nil, &Error{Kind: KindMalformed, Err: err}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, &Error{Kind: KindMalformed, Detail: "data after the result object"}
	}
	if env.Type != "result" {
		return nil, &Error{Kind: KindMalformed, Detail: truncate(fmt.Sprintf("unexpected type %q", env.Type), maxDetail)}
	}
	if env.IsError {
		return nil, &Error{Kind: env.failureKind(), Status: env.APIErrorStatus, Detail: truncate(env.Result, maxDetail)}
	}
	if len(env.StructuredOutput) == 0 || bytes.Equal(env.StructuredOutput, []byte("null")) {
		return nil, &Error{Kind: KindNoAnswer}
	}
	return env.StructuredOutput, nil
}

// failureKind classifies a failed call from the structured fields the CLI
// reports. The human-readable result text is never parsed.
func (e envelope) failureKind() Kind {
	switch {
	case e.APIError == "no_credential",
		e.APIErrorType == "authentication_error",
		e.APIErrorStatus == http.StatusUnauthorized:
		return KindAuth
	case e.APIErrorType == "rate_limit_error",
		e.APIErrorStatus == http.StatusTooManyRequests:
		return KindRateLimited
	default:
		return KindAPI
	}
}

// truncate shortens s to at most n bytes without splitting a rune.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !isRuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
