package claudecli

import (
	"bytes"
	"errors"
	"testing"
)

func TestReviewOddEnvelopes(t *testing.T) {
	for input, want := range map[string]Kind{
		"[]": KindMalformed, "null": KindMalformed, "": KindMalformed, "noise": KindMalformed,
		`{"type":"result","is_error":true}`:                                               KindAPI,
		`{"type":"result","is_error":true,"api_error_status":401,"structured_output":{}}`: KindAuth,
		`{"type":"result","is_error":true,"api_error_type":"rate_limit_error"}`:           KindRateLimited,
		`{"type":"result"}`: KindNoAnswer,
		`{"type":"result","structured_output":{},"is_error":"true"}`: KindMalformed,
	} {
		_, err := decodeEnvelope([]byte(input))
		var ce *Error
		if !errors.As(err, &ce) || ce.Kind != want {
			t.Errorf("%s: %v", input, err)
		}
	}
}

func TestReviewSplitWritesAtCaps(t *testing.T) {
	for _, limit := range []int{maxStdout, maxStderr} {
		w := &capped{limit: limit}
		for _, size := range []int{limit - 1, 1, 0, 37, limit} {
			n, err := w.Write(bytes.Repeat([]byte{'x'}, size))
			if err != nil || n != size || w.buf.Len() > limit {
				t.Fatal(limit, size, n, err)
			}
			if size == 1 && w.overflowed {
				t.Fatal("exact limit marked as overflow")
			}
		}
		if !w.overflowed || w.buf.Len() != limit {
			t.Fatal(limit)
		}
	}
}
