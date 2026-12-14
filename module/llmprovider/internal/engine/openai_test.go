// This file tests the OpenAI engine's Retry-After header parsing.

package engine

import (
	"net/http"
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for input, want := range map[string]time.Duration{
		"2": 2 * time.Second,
		now.Add(3 * time.Second).Format(http.TimeFormat): 3 * time.Second,
		now.Add(-time.Second).Format(http.TimeFormat):    0,
		"invalid": 0,
	} {
		if got := parseRetryAfter(input, now); got != want {
			t.Errorf("Retry-After %q = %s, want %s", input, got, want)
		}
	}
}
