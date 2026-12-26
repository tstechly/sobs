package main

import (
	"strings"
	"testing"
	"time"

	"github.com/sobs/sobs/internal/store"
	"github.com/sobs/sobs/internal/store/storetest"
)

func TestMaskTailEvent(t *testing.T) {
	mask := (&server{db: &storetest.FakeDB{}}).requestMaskFunc()
	got := maskTailEvent(`{"source": "logs", "service": "svc", "body": "from a@example.com", "trace_id": "t1"}`, mask)
	if strings.Contains(got, "a@example.com") || !strings.Contains(got, "from ****") || !strings.Contains(got, `"trace_id": "t1"`) {
		t.Fatalf("log event not masked: %s", got)
	}
	trace := `{"source": "traces", "body": "a@example.com"}`
	if maskTailEvent(trace, mask) != trace {
		t.Fatal("non-log event changed")
	}
}

func TestTailMaskerReusesAndRefreshesRules(t *testing.T) {
	const ev = `{"source": "logs", "service": "svc", "body": "from a@example.com"}`
	settings := map[string]string{}
	inner := storetest.SettingsDB(settings)
	queries := 0
	s := &server{db: &storetest.FakeDB{ExecuteFunc: func(q string, p ...any) (*store.Result, error) {
		queries++
		return inner.Execute(q, p...)
	}}}

	reuse := s.newTailMasker(time.Hour)
	if got := reuse(ev); !strings.Contains(got, "from ****") {
		t.Fatalf("event not masked: %s", got)
	}
	loaded := queries
	for i := 0; i < 50; i++ {
		reuse(ev)
	}
	if loaded == 0 || queries != loaded {
		t.Fatalf("rules reloaded per event: %d queries after the first event, %d after 51", loaded, queries)
	}

	refresh := s.newTailMasker(0)
	refresh(ev)
	settings["masking.output_enabled"] = "0"
	if got := refresh(ev); got != ev {
		t.Fatalf("changed setting not picked up after refresh: %s", got)
	}
}
