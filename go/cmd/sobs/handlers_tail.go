package main

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sobs/sobs/internal/jsonenc"
)

// ssePubSub is the /tail live-stream hub's interface, factored out of sseBroker so it can be
// swapped out in tests (see providers.go's newSSEBroker).
type ssePubSub interface {
	subscribe() chan string
	unsubscribe(chan string)
	broadcast(string)
}

// sseBroker is the in-process publish/subscribe hub for the /tail live stream — the Go analog
// of app.py's _sse_subscribers set + _sse_broadcast. Ingest handlers publish OTEL events; each
// /tail connection subscribes a buffered channel.
type sseBroker struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

// sseQueueMaxsize mirrors app.py _SSE_QUEUE_MAXSIZE = int(os.environ.get("SOBS_SSE_QUEUE_MAX", 200)).
var sseQueueMaxsize = envInt("SOBS_SSE_QUEUE_MAX", 200)

func (b *sseBroker) subscribe() chan string {
	ch := make(chan string, sseQueueMaxsize)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *sseBroker) unsubscribe(ch chan string) {
	b.mu.Lock()
	delete(b.subs, ch)
	b.mu.Unlock()
}

// broadcast publishes a pre-serialized event JSON to every subscriber (non-blocking; a full
// queue drops the event, matching app.py's QueueFull handling).
func (b *sseBroker) broadcast(eventJSON string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- eventJSON:
		default:
		}
	}
}

// sseBroadcast builds the tail event payload (source/ts/service/...) and publishes it. A nil broker
// (servers constructed without the /tail hub, e.g. in unit tests) is a no-op.
func (s *server) sseBroadcast(fields *jsonenc.Object) {
	if s.sse == nil {
		return
	}
	s.sse.broadcast(encodeSSEEvent(fields))
}

func encodeSSEEvent(fields *jsonenc.Object) string {
	return string(jsonenc.Encode(fields, jsonenc.Options{SortKeys: false, EnsureASCII: false, ItemSep: ", ", KeySep: ": "}))
}

// GET /tail — app.py tail_stream: a Server-Sent Events stream of live logs/traces. Opens with
// `retry: 5000`, then streams `data:` frames as events arrive and `: keepalive` every 15s. The
// parity test reads only the deterministic opening frame (bounded stream read).
func (s *server) handleTail(w http.ResponseWriter, r *http.Request) {
	filter, filterErr := parseTailFilter(r)
	if filterErr != "" {
		writeJSON(w, http.StatusBadRequest, jsonenc.NewObject().Set("error", filterErr))
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("retry: 5000\n\n"))
	if flusher != nil {
		flusher.Flush()
	}
	ch := s.sse.subscribe()
	defer s.sse.unsubscribe(ch)
	maskEvent := s.newTailMasker(tailMaskRefresh)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			if !sseEventMatches(ev, filter) {
				continue
			}
			if _, err := w.Write([]byte("data: " + maskEvent(ev) + "\n\n")); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		case <-ticker.C:
			if _, err := w.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

// tailMaskRefresh bounds how long a /tail connection keeps using masking rules after they change.
const tailMaskRefresh = 5 * time.Second

// newTailMasker returns one connection's event masker. The rules are reused between events and
// reloaded once they are older than refresh: loading them per event reads settings from the store
// each time, too slow to drain the subscriber queue during a burst. Not safe for concurrent use.
func (s *server) newTailMasker(refresh time.Duration) func(string) string {
	var mask func(any) any
	var loadedAt time.Time
	return func(eventJSON string) string {
		if mask == nil || time.Since(loadedAt) >= refresh {
			mask, loadedAt = s.requestMaskFunc(), time.Now()
		}
		return maskTailEvent(eventJSON, mask)
	}
}

// maskTailEvent applies output masking to a log event's body and service (the live rows of
// /logs). It runs after filtering, so the service and q filters still match the stored values.
func maskTailEvent(eventJSON string, mask func(any) any) string {
	v, _ := parseJSONValue([]byte(eventJSON))
	ev := asObject(v)
	if sseEventField(ev, "source") != "logs" {
		return eventJSON
	}
	changed := false
	for _, key := range []string{"body", "service"} {
		if raw := sseEventField(ev, key); raw != "" {
			if masked := mask(raw); masked != raw {
				ev.Set(key, masked)
				changed = true
			}
		}
	}
	if !changed {
		return eventJSON
	}
	return encodeSSEEvent(ev)
}

// tailFilter selects which events one /tail connection receives. An empty services, include or
// exclude list does not filter.
type tailFilter struct {
	source           string
	services         []string
	include, exclude []*regexp.Regexp
}

// parseTailFilter reads source, service (repeatable) and q. q takes the same expression as the
// /logs page and matches the body the way chDB's match() does: case-sensitive, `.` spans newlines.
func parseTailFilter(r *http.Request) (tailFilter, string) {
	f := tailFilter{
		source:   strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source"))),
		services: queryListNonEmpty(r, "service"),
	}
	if f.source == "" {
		f.source = "all"
	}
	include, exclude, errMsg := parseRegexFilterExpression(r.URL.Query().Get("q"))
	if errMsg != "" {
		return f, errMsg
	}
	for _, p := range include {
		f.include = append(f.include, regexp.MustCompile("(?s)"+p))
	}
	for _, p := range exclude {
		f.exclude = append(f.exclude, regexp.MustCompile("(?s)"+p))
	}
	return f, ""
}

// sseEventMatches mirrors the source/service filtering in app.py's _generate loop
// (app.py:24492-24495): `event.get("source") != source` / `event.get("service") != service_filter`,
// i.e. EXACT comparison against the event's dict values — NOT a substring search of the serialized
// frame. The old `strings.Contains(eventJSON, ...)` form could match the literal text appearing in
// any other field (e.g. a log body containing `"source": "logs"`) or fail to match when a value
// contained characters that altered the serialized form. We parse the event back to its structured
// form and compare the exact field values, reproducing Python's behavior.
func sseEventMatches(eventJSON string, f tailFilter) bool {
	if f.source == "all" && len(f.services) == 0 && len(f.include) == 0 && len(f.exclude) == 0 {
		return true
	}
	ev := asObject(func() any { v, _ := parseJSONValue([]byte(eventJSON)); return v }())
	if f.source != "all" {
		// event.get("source") != source -> filtered out. A missing/non-string "source" key yields
		// "" here, which only equals an (impossible) empty source, so it is filtered out — matching
		// Python where event.get("source") would be None != source.
		if sseEventField(ev, "source") != f.source {
			return false
		}
	}
	if len(f.services) > 0 && !slices.Contains(f.services, sseEventField(ev, "service")) {
		return false
	}
	body := sseEventField(ev, "body")
	matchesBody := func(re *regexp.Regexp) bool { return re.MatchString(body) }
	for _, re := range f.include {
		if !matchesBody(re) {
			return false
		}
	}
	return !slices.ContainsFunc(f.exclude, matchesBody)
}

// sseEventField returns the event field as the string Python would compare against. The /tail
// event payloads always carry "source"/"service" as JSON strings, so a non-string (or absent)
// value compares unequal to any non-empty filter — the same outcome as Python's None != filter.
func sseEventField(ev *jsonenc.Object, key string) string {
	if v, ok := ev.Get(key); ok {
		if str, ok := v.(string); ok {
			return str
		}
	}
	return ""
}
