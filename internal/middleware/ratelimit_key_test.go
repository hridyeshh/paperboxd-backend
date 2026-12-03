package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hridyesh/paperboxd-backend/internal/token"
)

const testSecret = "test-secret-that-is-at-least-32-chars"

// Made-up tokens share the caller's IP bucket; only a valid token buys its own.
func TestKeyByTokenOrIP(t *testing.T) {
	key := KeyByTokenOrIP(testSecret)
	req := func(auth string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		r.RemoteAddr = "203.0.113.7:4242"
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		return r
	}
	ipKey, _ := key(req(""))
	for _, auth := range []string{"Bearer made-up", "Bearer another-one", "bearer a.b.c"} {
		if k, _ := key(req(auth)); k != ipKey {
			t.Errorf("%q got its own bucket %q, want the IP's %q", auth, k, ipKey)
		}
	}
	tok, err := token.Generate(uuid.New(), testSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if k, _ := key(req("Bearer " + tok)); k == ipKey {
		t.Error("a valid token should get its own bucket")
	}
}

// Only the entry Railway's edge appended counts; whatever the client sent is ignored.
func TestClientIP(t *testing.T) {
	cases := []struct {
		name string
		xff  []string
		tcip string
		want string
	}{
		{"no header keeps the connection's", nil, "", "10.0.0.1:5555"},
		{"last entry wins over spoofed ones", []string{"1.1.1.1, 203.0.113.9"}, "9.9.9.9", "203.0.113.9"},
		{"last header line wins", []string{"1.1.1.1", "203.0.113.9"}, "", "203.0.113.9"},
		{"ipv6", []string{"2001:db8::1"}, "", "2001:db8::1"},
		{"garbage keeps the connection's", []string{"not-an-ip"}, "", "10.0.0.1:5555"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "10.0.0.1:5555"
		for _, v := range c.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if c.tcip != "" {
			r.Header.Set("True-Client-IP", c.tcip)
		}
		var got string
		ClientIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.RemoteAddr })).ServeHTTP(httptest.NewRecorder(), r)
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
