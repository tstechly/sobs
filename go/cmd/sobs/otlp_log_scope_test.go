package main

import (
	"testing"

	"github.com/sobs/sobs/internal/store/storetest"
)

func TestOTLPLogScopeAndTraceFlagsStored(t *testing.T) {
	db := &storetest.FakeDB{}
	s := &server{db: db, wq: newDefaultWriteQueue(), cfg: config{Parity: true}}
	_, err := s.ingestOTLPLogs(map[string]any{"resourceLogs": []any{map[string]any{"scopeLogs": []any{map[string]any{
		"scope":      map[string]any{"name": "my.logger", "version": "1.2.3"},
		"logRecords": []any{map[string]any{"flags": float64(0x101)}},
	}}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range db.Inserts {
		if in.Table == "otel_logs" {
			row := in.Rows[0]
			if row["ScopeName"] != "my.logger" || row["ScopeVersion"] != "1.2.3" || row["TraceFlags"] != int64(1) {
				t.Fatalf("got name=%v version=%v flags=%v", row["ScopeName"], row["ScopeVersion"], row["TraceFlags"])
			}
			return
		}
	}
	t.Fatal("no otel_logs insert")
}
