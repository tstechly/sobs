//go:build chdb

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Run with: CHDB_LIB_PATH=.../libchdb.so go test -tags chdb -run TestLogsPageMasks ./cmd/sobs
func TestLogsPageMasksOutput(t *testing.T) {
	t.Setenv("SOBS_PARITY", "1") // await queued writes
	t.Setenv("SOBS_DATA_DIR", t.TempDir())
	t.Setenv("SOBS_TEMPLATE_DIR", "../../../templates")
	s := newServer(loadConfig())
	defer s.db.Close()

	do := func(method, url, body string) string {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
		if w.Code >= http.StatusMultipleChoices {
			t.Fatalf("%s %s: %d %s", method, url, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	do("POST", "/v1/logs", `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"svc-owner@example.com"}}]},`+
		`"scopeLogs":[{"logRecords":[{"body":{"stringValue":"mask-marker from body-user@example.com"}}]}]}]}`)
	res, err := s.db.Execute("SELECT toString(Timestamp) AS Timestamp, ServiceName, TraceId, SpanId FROM otel_logs")
	if err != nil || len(res.Rows) != 1 {
		t.Fatalf("seed: rows=%v err=%v", res, err)
	}
	row := rowMaps(res)[0]
	rid := recordIDForLog(cStr(row, "Timestamp"), cStr(row, "ServiceName"), cStr(row, "TraceId"), cStr(row, "SpanId"))
	if _, err := s.db.Execute("INSERT INTO sobs_record_tags (RecordType, RecordId, TagKey, TagValue) VALUES ('log', ?, 'owner', ?)",
		rid, "tag-user@example.com"); err != nil {
		t.Fatal(err)
	}

	page := do("GET", "/logs?stats=1&analyze=1", "")
	for _, want := range []string{"mask-marker", "owner=****"} {
		if !strings.Contains(page, want) {
			t.Errorf("logs page missing %q", want)
		}
	}
	for _, secret := range []string{"body-user", "tag-user", `bg-secondary">svc-owner`} {
		if i := strings.Index(page, secret); i >= 0 {
			t.Errorf("unmasked %q: …%s…", secret, page[max(0, i-200):min(len(page), i+80)])
		}
	}
}
