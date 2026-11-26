package parser

import (
	"net/http"
	"testing"

	"github.com/2nd1st/api-log/internal/trace"
)

func TestExtractUpstreamRequestID(t *testing.T) {
	tests := []struct {
		name    string
		headers trace.Headers
		want    string
		wantNil bool
	}{
		{
			name:    "nil headers",
			headers: nil,
			wantNil: true,
		},
		{
			name:    "empty headers",
			headers: trace.Headers{},
			wantNil: true,
		},
		{
			name: "new-api X-Oneapi-Request-Id",
			headers: trace.Headers(http.Header{
				"X-Oneapi-Request-Id": {"20261126101005123456789"},
			}),
			want: "20261126101005123456789",
		},
		{
			name: "X-Oneapi-Request-Id wins over X-Request-Id and Request-Id",
			headers: trace.Headers(http.Header{
				"X-Oneapi-Request-Id": {"newapi-1"},
				"X-Request-Id":        {"openai-2"},
				"Request-Id":          {"anthropic-3"},
			}),
			want: "newapi-1",
		},
		{
			name: "X-Request-Id wins over Request-Id",
			headers: trace.Headers(http.Header{
				"X-Request-Id": {"req_openai_123"},
				"Request-Id":   {"req_anth_456"},
			}),
			want: "req_openai_123",
		},
		{
			name: "Anthropic Request-Id fallback",
			headers: trace.Headers(http.Header{
				"Request-Id": {"req_011CS9x"},
			}),
			want: "req_011CS9x",
		},
		{
			name: "lowercase non-canonical key from JSONL",
			headers: trace.Headers{
				"x-oneapi-request-id": {"  20261126101005999  "},
			},
			want: "20261126101005999",
		},
		{
			name: "whitespace-only value ignored and falls through",
			headers: trace.Headers(http.Header{
				"X-Oneapi-Request-Id": {"   "},
				"X-Request-Id":        {"fallback-id"},
			}),
			want: "fallback-id",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractUpstreamRequestID(tc.headers)
			if tc.wantNil {
				if got != nil {
					t.Fatalf("got %q, want nil", *got)
				}
				return
			}
			if got == nil {
				t.Fatalf("got nil, want %q", tc.want)
			}
			if *got != tc.want {
				t.Errorf("got %q, want %q", *got, tc.want)
			}
		})
	}
}
