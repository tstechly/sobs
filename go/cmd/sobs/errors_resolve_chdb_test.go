//go:build chdb

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Run with: CHDB_LIB_PATH=.../libchdb.so go test -tags chdb -run TestResolvedError ./cmd/sobs
func TestResolvedErrorLeavesUnresolvedList(t *testing.T) {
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

	do("POST", "/v1/errors", `{"service":"svc","type":"Boom","message":"resolve-me-marker"}`)
	res, err := s.db.Execute("SELECT " + errorIDExpr + " AS id FROM otel_logs")
	if err != nil || len(res.Rows) != 1 {
		t.Fatalf("seed: rows=%v err=%v", res, err)
	}
	id := cStr(rowMaps(res)[0], "id")

	const stackID = `data-resolve-url="`
	before := do("GET", "/errors?resolved=0", "")
	if !strings.Contains(before, "resolve-me-marker") || !strings.Contains(before, stackID+"/errors/"+id+"/resolve") {
		t.Fatalf("error %s missing from unresolved list before resolve", id)
	}
	do("POST", "/errors/"+id+"/resolve", "")
	if strings.Contains(do("GET", "/errors?resolved=0", ""), "/errors/"+id+"/resolve") {
		t.Fatal("resolved error still listed as unresolved")
	}
	if !strings.Contains(do("GET", "/errors?resolved=1", ""), "resolve-me-marker") {
		t.Fatal("resolved error missing from resolved list")
	}
}
