package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/hridyesh/paperboxd-backend/internal/db"
	"github.com/hridyesh/paperboxd-backend/internal/reqctx"
	"github.com/hridyesh/paperboxd-backend/internal/token"
)

type fakeSessions struct {
	row db.GetSessionStateRow
	err error
}

func (f fakeSessions) GetSessionState(context.Context, uuid.UUID) (db.GetSessionStateRow, error) {
	return f.row, f.err
}

// A token issued up to the second its account's sessions were cut off (a claimed account, a reset password), or for a
// deleted account, no longer signs anyone in; one issued in a later second does.
func TestAuthenticateEndsCutOffSessions(t *testing.T) {
	tok, err := token.Generate(uuid.New(), testSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, _ := token.Parse(tok, testSecret)
	issued := claims.IssuedAt.Time
	cut := func(at time.Time) fakeSessions {
		return fakeSessions{row: db.GetSessionStateRow{SessionsValidAfter: pgtype.Timestamptz{Time: at, Valid: true}}}
	}
	cases := []struct {
		name     string
		sessions fakeSessions
		live     bool
	}{
		{"never cut off", fakeSessions{}, true},
		{"cut off before the token", cut(issued.Add(-time.Second)), true},
		{"cut off in the token's second", cut(issued), false},
		{"cut off after the token", cut(issued.Add(time.Second)), false},
		{"deleted account", fakeSessions{row: db.GetSessionStateRow{Deleted: true}}, false},
		{"no account", fakeSessions{err: pgx.ErrNoRows}, false},
	}
	for _, c := range cases {
		var seen string
		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen, _ = reqctx.GetUserID(r.Context()) })
		serve := func(mw func(http.Handler) http.Handler) int {
			seen = ""
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("Authorization", "Bearer "+tok)
			rec := httptest.NewRecorder()
			mw(next).ServeHTTP(rec, r)
			return rec.Code
		}
		code := serve(Authenticate(testSecret, c.sessions))
		if want := map[bool]int{true: http.StatusOK, false: http.StatusUnauthorized}[c.live]; code != want {
			t.Errorf("%s: Authenticate answered %d, want %d", c.name, code, want)
		}
		serve(OptionalAuthenticate(testSecret, c.sessions))
		if (seen != "") != c.live {
			t.Errorf("%s: OptionalAuthenticate saw user %q, want signed in = %v", c.name, seen, c.live)
		}
	}
}
