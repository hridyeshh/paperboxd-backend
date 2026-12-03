package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hridyesh/paperboxd-backend/internal/config"
	"github.com/hridyesh/paperboxd-backend/internal/db"
)

// fakeDB answers every query without a database: user lookups find one unless noUser; everything else succeeds with
// zero values.
type fakeDB struct{ noUser bool }

type fakeRow struct{ err error }

func (r fakeRow) Scan(...any) error { return r.err }

func (fakeDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (fakeDB) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, pgx.ErrNoRows }
func (f fakeDB) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if f.noUser && strings.Contains(sql, "FROM users") {
		return fakeRow{pgx.ErrNoRows}
	}
	return fakeRow{}
}

type fakeMailer struct{ to, codes []string }

func (m *fakeMailer) SendOTP(_ context.Context, to, code string) error {
	m.to, m.codes = append(m.to, to), append(m.codes, code)
	return nil
}
func (m *fakeMailer) SendPasswordReset(context.Context, string, string) error { return nil }

func post(h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	return rec
}

var sixDigits = regexp.MustCompile(`^\d{6}$`)

// The login code goes only to the inbox: the reply never carries it (nor the account's username or name), and it is
// the same with an account or without one.
func TestSendOTPNeverReturnsTheCode(t *testing.T) {
	replies := map[bool]string{}
	for _, noUser := range []bool{false, true} {
		mail := &fakeMailer{}
		h := NewHandler(db.New(fakeDB{noUser: noUser}), &config.Config{}, mail)
		rec := post(h.SendOTP, `{"email":"reader@example.com"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("noUser=%v: status %d", noUser, rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"code", "username", "name", "email", "sent"} {
			if _, ok := body[k]; ok {
				t.Errorf("noUser=%v: reply carries %q", noUser, k)
			}
		}
		replies[noUser] = rec.Body.String()
		switch {
		case noUser && len(mail.codes) > 0:
			t.Error("mailed a code with no account")
		case !noUser && (len(mail.codes) != 1 || !sixDigits.MatchString(mail.codes[0])):
			t.Errorf("want one 6-digit code mailed, got %v", mail.codes)
		}
	}
	if replies[false] != replies[true] {
		t.Errorf("replies differ with and without an account: %s vs %s", replies[false], replies[true])
	}
}

// The registration code goes only to the address being registered, never into the reply.
func TestSendRegistrationOTPNeverReturnsTheCode(t *testing.T) {
	mail := &fakeMailer{}
	h := NewHandler(db.New(fakeDB{noUser: true}), &config.Config{}, mail)
	rec := post(h.SendRegistrationOTP, `{"name":"Reader","username":"reader_1","email":"reader@example.com","password":"Correct-Horse-Battery-9"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"code"`) {
		t.Errorf("reply carries the code: %s", rec.Body.String())
	}
	if len(mail.codes) != 1 || mail.to[0] != "reader@example.com" || !sixDigits.MatchString(mail.codes[0]) {
		t.Errorf("want one 6-digit code mailed to reader@example.com, got %v to %v", mail.codes, mail.to)
	}
}
