// Package claudecli runs the local claude command-line tool in headless
// mode and decodes its structured answer.
package claudecli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
)

func (k Kind) String() string {
	switch k {
	case KindMalformed:
		return "malformed"
	case KindAPI:
		return "api"
	case KindNoAnswer:
		return "no_answer"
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
		return nil, &Error{Kind: KindMalformed, Detail: fmt.Sprintf("unexpected type %q", env.Type)}
	}
	if env.IsError {
		return nil, &Error{Kind: KindAPI, Status: env.APIErrorStatus, Detail: truncate(env.Result, maxDetail)}
	}
	if len(env.StructuredOutput) == 0 || bytes.Equal(env.StructuredOutput, []byte("null")) {
		return nil, &Error{Kind: KindNoAnswer}
	}
	return env.StructuredOutput, nil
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
