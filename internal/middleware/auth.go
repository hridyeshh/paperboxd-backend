// Package middleware provides HTTP middleware for the PaperBoxd API.
package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hridyesh/paperboxd-backend/internal/db"
	"github.com/hridyesh/paperboxd-backend/internal/reqctx"
	"github.com/hridyesh/paperboxd-backend/internal/token"
	"github.com/hridyesh/paperboxd-backend/internal/types"
)

// SessionStore is the one query the auth middleware asks on every request (db.Queries has it).
type SessionStore interface {
	GetSessionState(ctx context.Context, id uuid.UUID) (db.GetSessionStateRow, error)
}

// SessionLive reports whether a valid access token still stands: its account exists and isn't deleted, and the token
// was issued after the second the account's sessions were last cut off (an account claimed by its email's owner, a
// reset password). That second itself is refused: iat has whole seconds, so a token minted in it can't be told from
// one minted just before the cutoff. JWTs can't be recalled, so this lookup is how they end early.
//
// ponytail: one primary-key read per authenticated request; cache it for a few seconds if it ever shows in latency.
func SessionLive(ctx context.Context, s SessionStore, c *token.Claims) (bool, error) {
	st, err := s.GetSessionState(ctx, c.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if st.Deleted {
		return false, nil
	}
	cut := st.SessionsValidAfter
	return !cut.Valid || (c.IssuedAt != nil && c.IssuedAt.Time.After(cut.Time)), nil
}

// bearer is the request's Bearer token, or "".
func bearer(r *http.Request) string {
	scheme, tok, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(tok)
}

// Authenticate validates a JWT Bearer token, checks its session still stands (SessionLive), and injects the user_id
// into the request context. Downstream handlers retrieve it via reqctx.GetUserID.
func Authenticate(jwtSecret string, sessions SessionStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				types.WriteError(w, http.StatusUnauthorized, types.ErrCodeUnauthorized, "Authorization header required")
				return
			}
			tok := bearer(r)
			if tok == "" {
				types.WriteError(w, http.StatusUnauthorized, types.ErrCodeUnauthorized, "Authorization header must be: Bearer <token>")
				return
			}

			claims, err := token.Parse(tok, jwtSecret)
			if err != nil {
				if err == token.ErrTokenExpired {
					types.WriteError(w, http.StatusUnauthorized, types.ErrCodeExpiredToken, "Access token has expired")
					return
				}
				types.WriteError(w, http.StatusUnauthorized, types.ErrCodeInvalidToken, "Invalid access token")
				return
			}
			live, err := SessionLive(r.Context(), sessions, claims)
			if err != nil {
				slog.Error("check session", "error", err)
				types.WriteInternalError(w)
				return
			}
			if !live {
				types.WriteError(w, http.StatusUnauthorized, types.ErrCodeInvalidToken, "Session has ended; please log in again")
				return
			}

			ctx := reqctx.WithUserID(r.Context(), claims.UserID.String())
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// OptionalAuthenticate parses a Bearer JWT when present and attaches user_id to context. Missing, invalid or ended
// tokens are ignored (no 401) so the route stays public: the request is served as a visitor's. Use on endpoints that
// need requester identity when logged in (e.g. list visibility).
func OptionalAuthenticate(jwtSecret string, sessions SessionStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tok := bearer(r)
			if tok == "" {
				next.ServeHTTP(w, r)
				return
			}
			claims, err := token.Parse(tok, jwtSecret)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			if live, err := SessionLive(r.Context(), sessions, claims); err != nil || !live {
				if err != nil {
					slog.Warn("check session; serving as a visitor", "error", err)
				}
				next.ServeHTTP(w, r)
				return
			}
			ctx := reqctx.WithUserID(r.Context(), claims.UserID.String())
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
