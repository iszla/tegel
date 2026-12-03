package problem_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/core/requestid"
)

func TestNewUsesStatusTextAsTitle(t *testing.T) {
	p := problem.New(http.StatusNotFound, "no such todo")
	if p.Title != "Not Found" || p.Status != 404 || p.Detail != "no such todo" || p.Type != "about:blank" {
		t.Fatalf("got %+v", p)
	}
	if p.Error() != "404 Not Found: no such todo" {
		t.Fatalf("Error() = %q", p.Error())
	}
}

func TestWriteSetsContentTypeStatusInstanceAndRequestID(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/todos/7?x=1", nil)
	r = r.WithContext(requestid.With(r.Context(), "req-1"))
	w := httptest.NewRecorder()

	problem.Write(w, r, problem.New(http.StatusConflict, "already exists"))

	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"type": "about:blank", "title": "Conflict", "status": float64(409),
		"detail": "already exists", "instance": "/todos/7", "request_id": "req-1",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestWriteOmitsEmptyOptionalFields(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	p := problem.New(http.StatusInternalServerError, "")
	p.Instance = "/custom"
	problem.Write(w, r, p)

	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["detail"]; ok {
		t.Error("empty detail should be omitted")
	}
	if _, ok := got["request_id"]; ok {
		t.Error("empty request_id should be omitted")
	}
	if got["instance"] != "/custom" {
		t.Errorf("explicit instance overwritten: %v", got["instance"])
	}
}
