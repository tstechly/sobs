//go:build chdb

// Executes every builder-mode chart SQL on a real chDB store carrying the embedded schema, so a
// compiled query that references a missing column or an unsupported function fails here instead
// of at chart-render time (SQL-text assertions alone missed otel_traces' TimestampTime). Run with:
//
//	CHDB_LIB_PATH=/path/to/libchdb.so go test -tags chdb -run TestBuilderSQLExecutes ./cmd/sobs/
package main

import (
	"testing"

	"github.com/sobs/sobs/internal/jsonenc"
	"github.com/sobs/sobs/internal/store"
)

func TestBuilderSQLExecutes(t *testing.T) {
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

	// Mirrors compileBuilderSQL's local `supported` map; a source added there must be added here.
	sources := []string{
		"v_derived_signals_anomaly", "v_otel_metrics_anomaly",
		"otel_metrics_gauge", "otel_metrics_sum", "otel_metrics_histogram",
		"otel_logs", "otel_traces", "sobs_error_resolutions",
	}
	compile := func(tmpl, source string) string {
		t.Helper()
		sql, errMsg := compileBuilderSQL(tmpl, jsonenc.NewObject().Set("source_view", source))
		if errMsg != "" {
			t.Fatalf("compile %s x %s: %s", tmpl, source, errMsg)
		}
		return sql
	}

	// Every template x every source executes on the empty schema.
	for tmpl := range chartTemplateIDs {
		if tmpl == "custom_echarts" { // raw-SQL only, builder mode rejects it
			continue
		}
		for _, source := range sources {
			sql := compile(tmpl, source)
			if _, err := db.Execute(sql); err != nil {
				t.Errorf("execute %s x %s: %v\n%s", tmpl, source, err, sql)
			}
		}
	}

	// With spans in the window, an otel_traces chart returns rows, and p95/p99 are real rolling
	// percentiles: p95 <= p99, both inside the min/max of the values seen so far (all rows fit in
	// the 60-point window). 21 spans over 6 minutes, 1..6 spans per minute.
	if _, err := db.Execute("INSERT INTO otel_traces (Timestamp, TraceId, SpanId) " +
		"SELECT now() - toIntervalMinute(m), toString(number), toString(number) " +
		"FROM (SELECT number, arrayJoin(range(toUInt64(number % 6) + 1)) AS k, number % 6 AS m FROM numbers(6))"); err != nil {
		t.Fatalf("insert spans: %v", err)
	}
	res, err := db.Execute(compile("time_series_percentiles", "otel_traces"))
	if err != nil {
		t.Fatalf("execute with spans: %v", err)
	}
	rows := rowMaps(res)
	if len(rows) < 2 {
		t.Fatalf("got %d rows, want one per minute with spans", len(rows))
	}
	lo, hi := cFloat(rows[0], "value"), cFloat(rows[0], "value")
	for i, m := range rows {
		v, p95, p99 := cFloat(m, "value"), cFloat(m, "p95"), cFloat(m, "p99")
		lo, hi = min(lo, v), max(hi, v)
		if p95 > p99 || p95 < lo || p99 > hi {
			t.Errorf("row %d: value=%v p95=%v p99=%v outside window [%v, %v] or p95 > p99", i, v, p95, p99, lo, hi)
		}
	}
}
