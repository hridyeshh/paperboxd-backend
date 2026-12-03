package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"

	"github.com/go-chi/httprate"

	"github.com/hridyesh/paperboxd-backend/internal/token"
)

// KeyByTokenOrIP returns a rate-limit bucket key. With a valid access token (the Next.js BFF forwards sessions, so many
// users share its egress IP) the key is derived from that token; otherwise it is the client IP (login, health, etc.).
// The token is verified first: a bucket per raw header let any caller send a made-up token with each request and get a
// fresh bucket every time, on the auth routes too. An expired token counts as none.
func KeyByTokenOrIP(jwtSecret string) func(*http.Request) (string, error) {
	return func(r *http.Request) (string, error) {
		if tok := bearer(r); tok != "" {
			if _, err := token.Parse(tok, jwtSecret); err == nil {
				sum := sha256.Sum256([]byte("bearer:" + tok))
				return "auth:" + hex.EncodeToString(sum[:16]), nil
			}
		}
		return httprate.KeyByIP(r)
	}
}

// ClientIP sets r.RemoteAddr to the address Railway's edge saw. The edge appends the address it connected from to
// X-Forwarded-For, so its last entry is the client; anything to the left of it, and True-Client-IP or X-Real-IP, came
// from the client and is not trusted (chi's RealIP trusted them, so any caller could pick its own rate-limit bucket).
// Without the header (local runs) RemoteAddr stays the connection's.
func ClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			last := xff[len(xff)-1]
			if ip := net.ParseIP(strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:])); ip != nil {
				r.RemoteAddr = ip.String()
			}
		}
		next.ServeHTTP(w, r)
	})
}
