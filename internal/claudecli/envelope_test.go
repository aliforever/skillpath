package claudecli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDecodeEnvelopeSuccess(t *testing.T) {
	got, err := decodeEnvelope(readFixture(t, "success.json"))
	if err != nil {
		t.Fatalf("decodeEnvelope: %v", err)
	}

	var answer struct {
		Action  string `json:"action"`
		StepKey string `json:"step_key"`
	}
	if err := json.Unmarshal(got, &answer); err != nil {
		t.Fatalf("structured output is not JSON: %v", err)
	}
	if answer.Action != "promote" || answer.StepKey != "go.http.fixed-json" {
		t.Errorf("answer = %+v, want promote of go.http.fixed-json", answer)
	}
}

func TestDecodeEnvelopeFailures(t *testing.T) {
	tests := []struct {
		name       string
		stdout     []byte
		wantKind   Kind
		wantStatus int
	}{
		{
			name:       "api error reported with exit envelope",
			stdout:     readFixture(t, "api_error.json"),
			wantKind:   KindAPI,
			wantStatus: 404,
		},
		{
			name:     "no login",
			stdout:   readFixture(t, "no_credential.json"),
			wantKind: KindAuth,
		},
		{
			name:       "rate limited",
			stdout:     []byte(`{"type":"result","is_error":true,"api_error_status":429,"api_error_type":"rate_limit_error","result":"limit"}`),
			wantKind:   KindRateLimited,
			wantStatus: 429,
		},
		{
			name:     "empty output",
			stdout:   nil,
			wantKind: KindMalformed,
		},
		{
			name:     "plain text",
			stdout:   []byte("Not logged in"),
			wantKind: KindMalformed,
		},
		{
			name:     "truncated object",
			stdout:   []byte(`{"type":"result","is_error":false,"structured_out`),
			wantKind: KindMalformed,
		},
		{
			name:     "trailing data",
			stdout:   []byte(`{"type":"result","structured_output":{"a":1}} {"type":"result"}`),
			wantKind: KindMalformed,
		},
		{
			name:     "not a result object",
			stdout:   []byte(`{"type":"system","structured_output":{"a":1}}`),
			wantKind: KindMalformed,
		},
		{
			name:     "structured output missing",
			stdout:   []byte(`{"type":"result","is_error":false,"result":"I can't help with that."}`),
			wantKind: KindNoAnswer,
		},
		{
			name:     "structured output null",
			stdout:   []byte(`{"type":"result","is_error":false,"structured_output":null}`),
			wantKind: KindNoAnswer,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeEnvelope(tt.stdout)
			if err == nil {
				t.Fatalf("decodeEnvelope succeeded with %s, want an error", got)
			}
			var cliErr *Error
			if !errors.As(err, &cliErr) {
				t.Fatalf("error %v is not a *Error", err)
			}
			if cliErr.Kind != tt.wantKind {
				t.Errorf("kind = %v, want %v", cliErr.Kind, tt.wantKind)
			}
			if cliErr.Status != tt.wantStatus {
				t.Errorf("status = %d, want %d", cliErr.Status, tt.wantStatus)
			}
		})
	}
}

func TestDecodeEnvelopeBoundsDetail(t *testing.T) {
	long := strings.Repeat("é", 500)
	stdout, err := json.Marshal(map[string]any{"type": "result", "is_error": true, "result": long})
	if err != nil {
		t.Fatal(err)
	}

	_, err = decodeEnvelope(stdout)
	var cliErr *Error
	if !errors.As(err, &cliErr) {
		t.Fatalf("error %v is not a *Error", err)
	}
	if len(cliErr.Detail) > maxDetail {
		t.Errorf("detail is %d bytes, want at most %d", len(cliErr.Detail), maxDetail)
	}
	if !utf8.ValidString(cliErr.Detail) {
		t.Error("detail was cut in the middle of a character")
	}
}

func FuzzDecodeEnvelope(f *testing.F) {
	f.Add([]byte(`{"type":"result","structured_output":{"a":1}}`))
	f.Add([]byte(`{"type":"result","is_error":true,"api_error_status":429,"result":"slow down"}`))
	f.Add([]byte(`[]`))

	f.Fuzz(func(t *testing.T, stdout []byte) {
		got, err := decodeEnvelope(stdout)
		if err != nil {
			var cliErr *Error
			if !errors.As(err, &cliErr) {
				t.Fatalf("error %v is not a *Error", err)
			}
			return
		}
		if !json.Valid(got) {
			t.Fatalf("accepted answer is not valid JSON: %q", got)
		}
	})
}
