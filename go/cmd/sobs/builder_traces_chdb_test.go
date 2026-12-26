//go:build chdb

package main

import (
	"testing"

	"github.com/sobs/sobs/internal/jsonenc"
)

// Run with: CHDB_LIB_PATH=.../libchdb.so go test -tags chdb -run TestBuilderTraces ./cmd/sobs
func TestBuilderTracesSQLExecutes(t *testing.T) {
	t.Setenv("SOBS_PARITY", "1")
	t.Setenv("SOBS_DATA_DIR", t.TempDir())
	t.Setenv("SOBS_TEMPLATE_DIR", "../../../templates")
	s := newServer(loadConfig())
	defer s.db.Close()

	if _, err := s.db.Execute("INSERT INTO otel_traces (Timestamp, ServiceName) VALUES (now(), 'svc')"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	data := jsonenc.NewObject()
	data.Set("source_view", "otel_traces")
	data.Set("service", "svc")
	sql, errMsg := compileBuilderSQL("anomaly_overlay", data)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	res, err := s.db.Execute(sql)
	if err != nil {
		t.Fatalf("execute: %v\n%s", err, sql)
	}
	if len(res.Rows) != 1 {
		t.Fatalf("rows = %d, want 1\n%s", len(res.Rows), sql)
	}
}
