package main

import (
	"strings"
	"testing"

	"github.com/sobs/sobs/internal/store/storetest"
)

func TestMaskTailEvent(t *testing.T) {
	s := &server{db: &storetest.FakeDB{}}
	got := s.maskTailEvent(`{"source": "logs", "service": "svc", "body": "from a@example.com", "trace_id": "t1"}`)
	if strings.Contains(got, "a@example.com") || !strings.Contains(got, "from ****") || !strings.Contains(got, `"trace_id": "t1"`) {
		t.Fatalf("log event not masked: %s", got)
	}
	trace := `{"source": "traces", "body": "a@example.com"}`
	if s.maskTailEvent(trace) != trace {
		t.Fatal("non-log event changed")
	}
}
