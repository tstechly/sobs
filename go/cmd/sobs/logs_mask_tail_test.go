package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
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

// syncRecorder lets a test read a stream while the handler is still writing it.
type syncRecorder struct {
	mu sync.Mutex
	*httptest.ResponseRecorder
}

func (r *syncRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ResponseRecorder.Write(p)
}

func (r *syncRecorder) waitFor(t *testing.T, want string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		r.mu.Lock()
		got := r.Body.String()
		r.mu.Unlock()
		if strings.Contains(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stream never contained %q: %s", want, got)
		}
	}
}

func startTail(t *testing.T, s *server) *syncRecorder {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	rec, done := &syncRecorder{ResponseRecorder: httptest.NewRecorder()}, make(chan struct{})
	go func() {
		s.handleTail(rec, httptest.NewRequest(http.MethodGet, "/tail", nil).WithContext(ctx))
		close(done)
	}()
	t.Cleanup(func() { cancel(); <-done })
	rec.waitFor(t, "retry: 5000")
	time.Sleep(50 * time.Millisecond) // the handler subscribes right after the opening frame
	return rec
}

// A burst's first event must not wait for the store: the queue overflows meanwhile.
func TestTailDeliversEventsWhileStoreIsBusy(t *testing.T) {
	inner := storetest.SettingsDB(map[string]string{})
	var busy sync.RWMutex
	s := &server{sse: newSSEBroker(), db: &storetest.FakeDB{ExecuteFunc: func(q string, p ...any) (*store.Result, error) {
		busy.RLock()
		defer busy.RUnlock()
		return inner.Execute(q, p...)
	}}}
	rec := startTail(t, s)
	busy.Lock()
	t.Cleanup(busy.Unlock) // runs before startTail's cleanup, so a stuck handler can exit
	s.sse.broadcast(`{"source": "logs", "service": "svc", "body": "from a@example.com"}`)
	rec.waitFor(t, `"body": "from ****"`)
}

// gatedWriter announces each event write and holds it until the test releases it.
type gatedWriter struct {
	*syncRecorder
	entered, release chan struct{}
}

func (g *gatedWriter) Write(p []byte) (int, error) {
	if strings.HasPrefix(string(p), "data: ") {
		g.entered <- struct{}{}
		<-g.release
	}
	return g.syncRecorder.Write(p)
}

// Each write must take everything queued, so a full queue has room again for the rest of a burst.
func TestTailBurstLargerThanQueueArrivesMaskedInOrder(t *testing.T) {
	const queue = 50
	defer func(n int) { sseQueueMaxsize = n }(sseQueueMaxsize)
	sseQueueMaxsize = queue
	s := &server{sse: newSSEBroker(), db: &storetest.FakeDB{}}
	w := &gatedWriter{&syncRecorder{ResponseRecorder: httptest.NewRecorder()}, make(chan struct{}), make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.handleTail(w, httptest.NewRequest(http.MethodGet, "/tail", nil).WithContext(ctx))
		close(done)
	}()
	w.waitFor(t, "retry: 5000")
	time.Sleep(50 * time.Millisecond) // the handler subscribes right after the opening frame

	var want strings.Builder
	want.WriteString("retry: 5000\n\n")
	sent := 0
	send := func(n int) {
		for range n {
			s.sse.broadcast(fmt.Sprintf(`{"source": "logs", "service": "svc", "body": "%d a@example.com"}`, sent))
			fmt.Fprintf(&want, "data: {\"source\": \"logs\", \"service\": \"svc\", \"body\": \"%d ****\"}\n\n", sent)
			sent++
		}
	}
	send(1)
	<-w.entered // the first event is being written
	send(queue) // fills the queue
	w.release <- struct{}{}
	<-w.entered // the queued events are being written
	send(queue) // fits only if that write emptied the queue
	close(w.release)
	go func() {
		for range w.entered {
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for got := ""; got != want.String(); time.Sleep(5 * time.Millisecond) {
		w.mu.Lock()
		got = w.Body.String()
		w.mu.Unlock()
		if time.Now().After(deadline) {
			t.Errorf("got %d of %d events, or out of order: %s", strings.Count(got, "data: "), sent, got)
			break
		}
	}
	cancel()
	<-done
	close(w.entered)
}

func TestTailPicksUpChangedMaskingRules(t *testing.T) {
	defer func(d time.Duration) { tailMaskRefresh = d }(tailMaskRefresh)
	tailMaskRefresh = 10 * time.Millisecond
	var off atomic.Bool
	on, disabled := storetest.SettingsDB(map[string]string{}), storetest.SettingsDB(map[string]string{"masking.output_enabled": "0"})
	s := &server{sse: newSSEBroker(), db: &storetest.FakeDB{ExecuteFunc: func(q string, p ...any) (*store.Result, error) {
		if off.Load() {
			return disabled.Execute(q, p...)
		}
		return on.Execute(q, p...)
	}}}
	const ev = `{"source": "logs", "service": "svc", "body": "from a@example.com"}`
	rec := startTail(t, s)
	s.sse.broadcast(ev)
	rec.waitFor(t, `"body": "from ****"`)
	off.Store(true)
	time.Sleep(100 * time.Millisecond)
	s.sse.broadcast(ev)
	rec.waitFor(t, `"body": "from a@example.com"`)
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
