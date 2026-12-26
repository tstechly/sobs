package main

import (
	"testing"
	"time"
)

func TestOTLPLogTimestampFallback(t *testing.T) {
	const ns, obs = "1700000000000000000", "1710000000000000000"
	cases := []struct {
		name string
		rec  map[string]any
		want string
	}{
		{"time wins", map[string]any{"timeUnixNano": ns, "observedTimeUnixNano": obs}, "2023-11-14T22:13:20.000+00:00"},
		{"zero time uses observed", map[string]any{"timeUnixNano": "0", "observedTimeUnixNano": obs}, "2024-03-09T16:00:00.000+00:00"},
		{"missing time uses observed", map[string]any{"observedTimeUnixNano": obs}, "2024-03-09T16:00:00.000+00:00"},
	}
	for _, c := range cases {
		if got := otlpLogTimestamp(c.rec); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}

	before := time.Now().Add(-time.Second)
	got, err := time.Parse("2006-01-02T15:04:05.000-07:00", otlpLogTimestamp(map[string]any{}))
	if err != nil || got.Before(before) || got.After(time.Now().Add(time.Second)) {
		t.Errorf("neither set: got %v (err %v), want now", got, err)
	}
}
