package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sobs/sobs/internal/store/storetest"
)

// capturedTracesPayload is the body of golden case post__v1_traces__ingest
// (go/testdata/manifest.json).
const capturedTracesPayload = `{"resourceSpans":[{
  "resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},
  "scopeSpans":[{"spans":[{"name":"GET /","startTimeUnixNano":"1704164645000000000",
    "endTimeUnixNano":"1704164646000000000","status":{"code":1},
    "attributes":[{"key":"http.method","value":{"stringValue":"GET"}}]}]}]}]}`

// fidelitySpanPayload is one SERVER error span with a scope, trace state, status message, three
// events (two of them exceptions) and one link. The link ids are base64, as protojson emits.
const fidelitySpanPayload = `{"resourceSpans":[{
  "resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},
  "scopeSpans":[{"scope":{"name":"io.otel.http","version":"1.2.3"},"spans":[{
    "traceId":"0af7651916cd43dd8448eb211c80319c","spanId":"b7ad6b7169203331","name":"POST /pay",
    "kind":2,"traceState":"vendor=1",
    "startTimeUnixNano":"1700000000000000000","endTimeUnixNano":"1700000000025000000",
    "status":{"code":2,"message":"card declined upstream"},
    "attributes":[{"key":"status.message","value":{"stringValue":"from attribute"}},
      {"key":"exception.type","value":{"stringValue":"SpanAttrType"}}],
    "events":[
      {"timeUnixNano":"1700000000001000000","name":"cache.miss"},
      {"timeUnixNano":"1700000000002000003","name":"exception","attributes":[
        {"key":"exception.type","value":{"stringValue":"PaymentError"}},
        {"key":"exception.message","value":{"stringValue":"card declined"}},
        {"key":"exception.stacktrace","value":{"stringValue":"at pay (pay.js:10)"}}]},
      {"timeUnixNano":"1700000000003000000","name":"exception","attributes":[
        {"key":"exception.type","value":{"stringValue":"Second"}}]}
    ],
    "links":[{"traceId":"GvdlGRbNQ92ESOshHIAxnA==","spanId":"CAcGBQQDAgE=","traceState":"x=y",
      "attributes":[{"key":"link.kind","value":{"stringValue":"follows"}}]}]
  }]}]}]}`

func ingestTracesJSON(t *testing.T, payload string) *storetest.FakeDB {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(payload), &body); err != nil {
		t.Fatal(err)
	}
	db := &storetest.FakeDB{}
	if _, err := newV1IngestTestServer(db).ingestOTLPTraces(body); err != nil {
		t.Fatal(err)
	}
	return db
}

func rowsFor(db *storetest.FakeDB, table string) []map[string]any {
	var out []map[string]any
	for _, ins := range db.Inserts {
		if ins.Table == table {
			out = append(out, ins.Rows...)
		}
	}
	return out
}

// The captured payload must store the same values as before span fidelity on every
// pre-existing key. The only new keys are the empty Events.* / Links.* arrays.
func TestOTLPCapturedTracePayloadUnchanged(t *testing.T) {
	db := ingestTracesJSON(t, capturedTracesPayload)
	want := map[string]any{
		"Timestamp": "2024-01-02 03:04:05.000000", "TraceId": "", "SpanId": "", "ParentSpanId": "",
		"TraceState": "", "SpanName": "GET /", "SpanKind": "INTERNAL", "ServiceName": "api",
		"ResourceAttributes": map[string]any{"service.name": "api"}, "ScopeName": "", "ScopeVersion": "",
		"SpanAttributes": map[string]any{"service.name": "api", "http.method": "GET"},
		"Duration":       int64(1_000_000_000),
		"StatusCode":     "STATUS_CODE_OK", "StatusMessage": "",
	}
	for _, k := range []string{
		"Events.Timestamp", "Events.Name", "Events.Attributes",
		"Links.TraceId", "Links.SpanId", "Links.TraceState", "Links.Attributes",
	} {
		want[k] = []any{}
	}
	spans := rowsFor(db, "otel_traces")
	if len(spans) != 1 {
		t.Fatalf("got %d span rows, want 1", len(spans))
	}
	if !reflect.DeepEqual(spans[0], want) {
		t.Errorf("row =\n%#v\nwant\n%#v", spans[0], want)
	}
	if logs := rowsFor(db, "otel_logs"); len(logs) != 0 {
		t.Errorf("got %d log rows, want 0", len(logs))
	}
}

func TestOTLPSpanKind(t *testing.T) {
	cases := []struct {
		kind         any
		bare, legacy string // result without / with the attribute span.kind="consumer"
	}{
		{float64(0), "INTERNAL", "CONSUMER"},
		{float64(1), "INTERNAL", "INTERNAL"},
		{float64(2), "SERVER", "SERVER"},
		{float64(3), "CLIENT", "CLIENT"},
		{float64(4), "PRODUCER", "PRODUCER"},
		{float64(5), "CONSUMER", "CONSUMER"},
		{float64(6), "INTERNAL", "CONSUMER"},
		{"SPAN_KIND_CLIENT", "CLIENT", "CLIENT"},
		{"server", "SERVER", "SERVER"},
		{"SPAN_KIND_BOGUS", "INTERNAL", "CONSUMER"},
		{nil, "INTERNAL", "CONSUMER"},
	}
	for _, c := range cases {
		if got := otlpSpanKind(c.kind, nil); got != c.bare {
			t.Errorf("otlpSpanKind(%v, nil) = %q, want %q", c.kind, got, c.bare)
		}
		if got := otlpSpanKind(c.kind, "consumer"); got != c.legacy {
			t.Errorf("otlpSpanKind(%v, consumer) = %q, want %q", c.kind, got, c.legacy)
		}
	}
}

func TestIngestOTLPTracesSpanFidelity(t *testing.T) {
	db := ingestTracesJSON(t, fidelitySpanPayload)
	span := rowsFor(db, "otel_traces")[0]
	for key, want := range map[string]any{
		"SpanKind": "SERVER", "StatusMessage": "card declined upstream", "TraceState": "vendor=1",
		"ScopeName": "io.otel.http", "ScopeVersion": "1.2.3",
		"Events.Name":      []any{"cache.miss", "exception", "exception"},
		"Links.TraceId":    []any{"1af7651916cd43dd8448eb211c80319c"},
		"Links.SpanId":     []any{"0807060504030201"},
		"Links.TraceState": []any{"x=y"},
		"Links.Attributes": []any{map[string]any{"link.kind": "follows"}},
	} {
		if !reflect.DeepEqual(span[key], want) {
			t.Errorf("%s = %#v, want %#v", key, span[key], want)
		}
	}
	times, attrs := span["Events.Timestamp"].([]any), span["Events.Attributes"].([]any)
	if len(times) != 3 || len(attrs) != 3 {
		t.Fatalf("event arrays differ in length: %d times, %d attrs, 3 names", len(times), len(attrs))
	}
	if times[1] != "2023-11-14 22:13:20.002000003" {
		t.Errorf("Events.Timestamp[1] = %v", times[1])
	}

	logs := rowsFor(db, "otel_logs")
	if len(logs) != 1 {
		t.Fatalf("got %d error rows, want 1", len(logs))
	}
	e := logs[0]
	errAttrs := e["LogAttributes"].(map[string]any)
	if errAttrs["exception.type"] != "PaymentError" || errAttrs["exception.message"] != "card declined" ||
		errAttrs["exception.stacktrace"] != "at pay (pay.js:10)" || e["Body"] != "card declined" {
		t.Errorf("error row did not use the first exception event: %v", e)
	}
	if e["Timestamp"] != "2023-11-14 22:13:20.000000" {
		t.Errorf("error row Timestamp = %v, want the span start", e["Timestamp"])
	}
}

// Without an exception event the error row keeps the old attribute chain, and StatusMessage
// falls back to the status.message attribute.
func TestIngestOTLPTracesErrorWithoutExceptionEvent(t *testing.T) {
	db := ingestTracesJSON(t, `{"resourceSpans":[{"scopeSpans":[{"spans":[
	  {"name":"GET /a","status":{"code":2},"events":["junk",{"name":"retry"}],"links":["junk"],
	   "attributes":[{"key":"status.message","value":{"stringValue":"from attribute"}},
	     {"key":"error.message","value":{"stringValue":"boom"}},
	     {"key":"exception.stacktrace","value":{"stringValue":"stack"}}]},
	  {"name":"GET /b","status":{"code":2,"message":"not used by the error row"}}]}]}]}`)
	spans := rowsFor(db, "otel_traces")
	if spans[0]["StatusMessage"] != "from attribute" {
		t.Errorf("StatusMessage = %v", spans[0]["StatusMessage"])
	}
	if !reflect.DeepEqual(spans[0]["Events.Name"], []any{"retry"}) || !reflect.DeepEqual(spans[0]["Links.SpanId"], []any{}) {
		t.Errorf("events/links = %v / %v", spans[0]["Events.Name"], spans[0]["Links.SpanId"])
	}
	logs := rowsFor(db, "otel_logs")
	if len(logs) != 2 {
		t.Fatalf("got %d error rows, want 2", len(logs))
	}
	for i, want := range []struct{ body, stack string }{{"boom", "stack"}, {"GET /b", ""}} {
		attrs := logs[i]["LogAttributes"].(map[string]any)
		if logs[i]["Body"] != want.body || attrs["exception.type"] != "SpanError" || toStr(attrs["exception.stacktrace"]) != want.stack {
			t.Errorf("error row %d = %v", i, logs[i])
		}
	}
}

func TestIngestOTLPLogsScope(t *testing.T) {
	var body map[string]any
	if err := json.Unmarshal([]byte(`{"resourceLogs":[{"scopeLogs":[{"scope":{"name":"app.logger","version":"2.0"},
	  "logRecords":[{"body":{"stringValue":"hi"}}]}]}]}`), &body); err != nil {
		t.Fatal(err)
	}
	db := &storetest.FakeDB{}
	if _, err := newV1IngestTestServer(db).ingestOTLPLogs(body); err != nil {
		t.Fatal(err)
	}
	row := rowsFor(db, "otel_logs")[0]
	if row["ScopeName"] != "app.logger" || row["ScopeVersion"] != "2.0" {
		t.Errorf("scope = %v / %v", row["ScopeName"], row["ScopeVersion"])
	}
}
