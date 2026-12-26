package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestTailFiltersOnStoredValuesThenMasks(t *testing.T) {
	s := &server{sse: newSSEBroker(), db: &storetest.FakeDB{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	params := url.Values{
		"source":  {"logs"},
		"service": {"svc-owner@example.com", "checkout"},
		"q":       {`user@example\.com.*done && !debug`},
	}
	rec, done := httptest.NewRecorder(), make(chan struct{})
	go func() {
		s.handleTail(rec, httptest.NewRequest(http.MethodGet, "/tail?"+params.Encode(), nil).WithContext(ctx))
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	for _, ev := range []string{
		`{"source": "logs", "service": "svc-owner@example.com", "body": "user@example.com\ndone", "trace_id": "want1"}`,
		`{"source": "logs", "service": "checkout", "body": "user@example.com done", "trace_id": "want2"}`,
		`{"source": "logs", "service": "other", "body": "user@example.com done", "trace_id": "drop-service"}`,
		`{"source": "logs", "service": "checkout", "body": "nothing here", "trace_id": "drop-include"}`,
		`{"source": "logs", "service": "checkout", "body": "user@example.com done debug", "trace_id": "drop-exclude"}`,
	} {
		s.sse.broadcast(ev)
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done

	body := rec.Body.String()
	if !strings.Contains(body, "want1") || !strings.Contains(body, "want2") {
		t.Errorf("matching events missing: %s", body)
	}
	if strings.Contains(body, "drop-") {
		t.Errorf("non-matching event streamed: %s", body)
	}
	if strings.Contains(body, "example.com") {
		t.Errorf("unmasked value streamed: %s", body)
	}
}

func TestTailRejectsInvalidQuery(t *testing.T) {
	w := httptest.NewRecorder()
	(&server{sse: newSSEBroker()}).handleTail(w, httptest.NewRequest(http.MethodGet, "/tail?q=%28", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestLogsFieldHintsOmitMaskedTagValues(t *testing.T) {
	settings := map[string]string{}
	inner := storetest.SettingsDB(settings)
	s := &server{db: &storetest.FakeDB{ExecuteFunc: func(q string, p ...any) (*store.Result, error) {
		switch {
		case strings.Contains(q, "DISTINCT TagKey"):
			return storetest.Result([]string{"TagKey"}, []any{"owner"}), nil
		case strings.Contains(q, "DISTINCT TagValue"):
			return storetest.Result([]string{"TagValue"}, []any{"platform-team"}, []any{"tag-user@example.com"}), nil
		}
		return inner.Execute(q, p...)
	}}}
	hints := func() string {
		w := httptest.NewRecorder()
		s.handleApiLogsFieldHints(w, httptest.NewRequest(http.MethodGet, "/api/logs/field-hints", nil))
		return w.Body.String()
	}
	if got := hints(); !strings.Contains(got, "platform-team") || strings.Contains(got, "tag-user") || strings.Contains(got, "****") {
		t.Errorf("masking on: want only platform-team, got %s", got)
	}
	settings["masking.output_enabled"] = "0"
	if got := hints(); !strings.Contains(got, "tag-user@example.com") {
		t.Errorf("masking off: tag value missing: %s", got)
	}
}
