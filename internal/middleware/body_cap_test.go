package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBodyCap(t *testing.T) {
	h := BodyCap(10, "/upload")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		}
	}))
	for _, c := range []struct {
		path, body string
		want       int
	}{
		{"/api/v1/x", "0123456789", http.StatusOK},
		{"/api/v1/x", "0123456789a", http.StatusRequestEntityTooLarge},
		{"/upload", strings.Repeat("a", 100), http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, c.path, strings.NewReader(c.body)))
		if rec.Code != c.want {
			t.Errorf("%s with %d bytes: %d, want %d", c.path, len(c.body), rec.Code, c.want)
		}
	}
}
