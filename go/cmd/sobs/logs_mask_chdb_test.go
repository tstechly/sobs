//go:build chdb

package main

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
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
		`"scopeLogs":[{"logRecords":[{"attributes":[{"key":"exception.type","value":{"stringValue":"family-user@example.com"}},{"key":"event.name","value":{"stringValue":"event-user@example.com"}}],"body":{"stringValue":"mask-marker from body-user@example.com"}}]}]}]}`)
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

	page := do("GET", "/logs?stats=1&analyze=1&service=svc-owner@example.com", "")
	for _, want := range []string{"mask-marker", "owner=****", `title="Filter by owner=****"`, "Most events come from ****",
		// The filter still needs the stored name, so it stays in option values.
		`data-option-value="svc-owner@example.com"`} {
		if !strings.Contains(page, want) {
			t.Errorf("logs page missing %q", want)
		}
	}
	for _, secret := range []string{"body-user", "family-user"} {
		if i := strings.Index(page, secret); i >= 0 {
			t.Errorf("unmasked %q: …%s…", secret, page[max(0, i-200):min(len(page), i+80)])
		}
	}
	// Service names, event names and tag values stay raw in attributes, URLs and the filter script, never in visible text.
	visible := regexp.MustCompile(`(?s)<script.*?</script>|<[^>]*>`).ReplaceAllString(page, " ")
	for _, secret := range []string{"svc-owner", "event-user", "tag-user"} {
		if i := strings.Index(visible, secret); i >= 0 {
			t.Errorf("unmasked %q in visible text: …%s…", secret, visible[max(0, i-200):min(len(visible), i+80)])
		}
	}

	links := regexp.MustCompile(`href="([^"]*has_tag[^"]*)"`).FindAllStringSubmatch(page, -1)
	if len(links) != 2 {
		t.Fatalf("tag links = %d, want the stats badge and the row badge", len(links))
	}
	for _, link := range links {
		if !strings.Contains(do("GET", html.UnescapeString(link[1]), ""), "mask-marker") {
			t.Errorf("tag link %s does not find its log", link[1])
		}
	}
	// The SQL that the filter validator returns must select the same log.
	var valid struct{ Normalized string }
	if err := json.Unmarshal([]byte(do("POST", "/api/logs/validate-filter", `{"sql":"has_tag('owner','tag-user@example.com')"}`)), &valid); err != nil {
		t.Fatal(err)
	}
	if res, err := s.db.Execute("SELECT Body FROM otel_logs WHERE " + valid.Normalized); err != nil || len(res.Rows) != 1 {
		t.Errorf("validated tag filter %q: rows=%v err=%v", valid.Normalized, res, err)
	}
	if hints := do("GET", "/api/logs/field-hints", ""); strings.Contains(hints, "tag-user") {
		t.Errorf("unmasked tag value in field hints: %s", hints)
	}
}
