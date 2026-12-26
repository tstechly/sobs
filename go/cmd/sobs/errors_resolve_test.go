package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sobs/sobs/internal/store/storetest"
)

const testErrorID = "0123456789abcdef0123456789abcdef"

func postResolve(s *server, id string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.handleErrorSub(w, httptest.NewRequest(http.MethodPost, "/errors/"+id+"/resolve", nil))
	return w
}

func TestHandleErrorSubResolveWritesResolution(t *testing.T) {
	db := &storetest.FakeDB{}
	s := &server{db: db, wq: newDefaultWriteQueue(), cfg: config{Parity: true}}
	w := postResolve(s, testErrorID)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("got %d: %s", w.Code, w.Body.String())
	}
	if len(db.Inserts) != 1 || db.Inserts[0].Table != "sobs_error_resolutions" ||
		len(db.Inserts[0].Rows) != 1 || db.Inserts[0].Rows[0]["ErrorId"] != testErrorID {
		t.Fatalf("unexpected inserts: %+v", db.Inserts)
	}
}

func TestHandleErrorSubMalformedIDNotWritten(t *testing.T) {
	db := &storetest.FakeDB{}
	s := &server{db: db, wq: newDefaultWriteQueue(), cfg: config{Parity: true}}
	for _, id := range []string{"", "someerrorid", strings.Repeat("a", 33), strings.Repeat("A", 32), strings.Repeat("g", 32)} {
		if w := postResolve(s, id); w.Code != http.StatusOK {
			t.Fatalf("id %q: got %d", id, w.Code)
		}
	}
	if len(db.Inserts) != 0 {
		t.Fatalf("malformed ids were written: %+v", db.Inserts)
	}
}
