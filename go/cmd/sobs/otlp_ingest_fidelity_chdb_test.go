//go:build chdb

// Proves the span-fidelity columns, including the Events.* / Links.* nested columns, survive a
// real chDB insert. Run with:
//
//	CHDB_LIB_PATH=/path/to/libchdb.so go test -tags chdb -run TestOTLPIngestRoundTrip ./cmd/sobs/
package main

import (
	"encoding/json"
	"testing"

	"github.com/sobs/sobs/internal/store"
)

func TestOTLPIngestRoundTrip(t *testing.T) {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	for _, stmt := range splitSQLStatements(schemaSQL) {
		if _, err := db.Execute(stmt); err != nil {
			t.Fatalf("schema: %v\n%.120s", err, stmt)
		}
	}
	s := &server{cfg: config{Parity: true}, db: db, sse: newSSEBroker(), wq: newDefaultWriteQueue()}
	var body map[string]any
	if err := json.Unmarshal([]byte(fidelitySpanPayload), &body); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ingestOTLPTraces(body); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	one := func(sql string) map[string]any {
		t.Helper()
		res, err := db.Execute(sql)
		if err != nil {
			t.Fatalf("select: %v\n%s", err, sql)
		}
		rows := rowMaps(res)
		if len(rows) != 1 {
			t.Fatalf("got %d rows, want 1\n%s", len(rows), sql)
		}
		return rows[0]
	}
	got := one("SELECT SpanKind, StatusMessage, ScopeName, ScopeVersion, TraceState, " +
		"toString(length(Events.Timestamp)) AS n_events, toString(Events.Timestamp[2]) AS event_ts, " +
		"Events.Name[1] AS first_event, Events.Name[2] AS second_event, " +
		"Events.Attributes[2]['exception.type'] AS etype, " +
		"Links.TraceId[1] AS link_trace, Links.SpanId[1] AS link_span, Links.TraceState[1] AS link_state, " +
		"Links.Attributes[1]['link.kind'] AS link_kind FROM otel_traces")
	for col, want := range map[string]string{
		"SpanKind": "SERVER", "StatusMessage": "card declined upstream",
		"ScopeName": "io.otel.http", "ScopeVersion": "1.2.3", "TraceState": "vendor=1",
		"n_events": "3", "event_ts": "2023-11-14 22:13:20.002000003",
		"first_event": "cache.miss", "second_event": "exception", "etype": "PaymentError",
		"link_trace": "1af7651916cd43dd8448eb211c80319c", "link_span": "0807060504030201",
		"link_state": "x=y", "link_kind": "follows",
	} {
		if toStr(got[col]) != want {
			t.Errorf("%s = %q, want %q", col, toStr(got[col]), want)
		}
	}

	// The object form ("Events": {...}) is accepted without error and silently discarded.
	if _, err := db.InsertJSONEachRow("otel_traces", []map[string]any{{
		"SpanId": "object-form",
		"Events": map[string]any{"Timestamp": []any{"2023-11-14 22:13:20"}, "Name": []any{"exception"}, "Attributes": []any{map[string]any{}}},
	}}); err != nil {
		t.Fatalf("object-form insert: %v", err)
	}
	obj := one("SELECT toString(length(Events.Name)) AS n FROM otel_traces WHERE SpanId = 'object-form'")
	if toStr(obj["n"]) != "0" {
		t.Errorf("object-form insert stored %v events; chDB behaviour changed", obj["n"])
	}
}
