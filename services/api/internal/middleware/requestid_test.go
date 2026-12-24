package middleware

import (
	"github.com/Sayantan-dev1003/aegis/api/internal/metrics"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestIDPropagation(t *testing.T) {
	metrics.Init(prometheus.NewRegistry())
	for _, id := range []string{"", "trace-123"} {
		r := httptest.NewRequest("GET", "/health", nil)
		r.Header.Set("X-Request-ID", id)
		w := httptest.NewRecorder()
		var got string
		RequestID(RequestLogger()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = GetRequestID(r.Context()); w.WriteHeader(202) }))).ServeHTTP(w, r)
		if got == "" || w.Header().Get("X-Request-ID") != got || w.Code != 202 {
			t.Fatal(got, w.Code)
		}
		if id != "" && got != id {
			t.Fatal("replaced request id")
		}
		if id == "" {
			if u, err := uuid.Parse(got); err != nil || u.Version() != 4 {
				t.Fatal(got)
			}
		}
	}
}
func TestIngestRequiresKey(t *testing.T) {
	w := httptest.NewRecorder()
	RateLimitMiddleware(nil, 1)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("called handler") })).ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
