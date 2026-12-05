// Code-first sign-up for the apps: the address gets a code before any account exists, and the reply to the first step
// is the same whether or not the address already has an account. The one-step MobileRegister answers 409 for a taken
// address, so anyone could test which addresses have accounts; LEGACY_SIGNUP=false retires it once the apps use this.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/hridyesh/paperboxd-backend/internal/db"
	"github.com/hridyesh/paperboxd-backend/internal/types"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// MobileSignupSendCode handles POST /api/mobile/auth/register/send-otp {email, password}. The password is checked and
// kept (hashed) with the code; the account is made only when the code comes back.
func (m *MobileHandler) MobileSignupSendCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		types.WriteError(w, http.StatusBadRequest, types.ErrCodeValidation, "Invalid JSON body")
		return
	}
	email := strings.TrimSpace(strings.ToLower(req.Email))
	if !emailRegex.MatchString(email) {
		types.WriteError(w, http.StatusBadRequest, types.ErrCodeValidation, "Invalid email address")
		return
	}
	if err := validatePassword(req.Password); err != nil {
		types.WriteError(w, http.StatusBadRequest, types.ErrCodeValidation, err.Error())
		return
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		slog.Error("mobile signup: hash", "error", err)
		types.WriteInternalError(w)
		return
	}
	code, err := generateOTPCode()
	if err != nil {
		slog.Error("mobile signup: generate code", "error", err)
		types.WriteInternalError(w)
		return
	}
	meta, _ := json.Marshal(registerMetadata{PasswordHash: hash}) // no username: the web's verify refuses this code
	_ = m.queries.DeleteOTPByEmail(r.Context(), email)
	if _, err := m.queries.CreateOTPWithMetadata(r.Context(), db.CreateOTPWithMetadataParams{
		Email:       email,
		CodeHash:    hashToken(code),
		ExpiresAt:   pgtype.Timestamptz{Time: time.Now().Add(otpExpiry), Valid: true},
		MaxAttempts: 5,
		Metadata:    meta,
	}); err != nil {
		slog.Error("mobile signup: create record", "error", err)
		types.WriteInternalError(w)
		return
	}
	if err := m.mailer.SendOTP(r.Context(), email, code); err != nil {
		slog.Error("mobile signup: mailer", "error", err)
		types.WriteError(w, http.StatusServiceUnavailable, types.ErrCodeInternalServer, "We couldn't send the code. Try again in a minute.")
		return
	}
	types.WriteJSON(w, http.StatusOK, map[string]any{
		"message":            "We sent a code to that address.",
		"expires_in_seconds": int(otpExpiry.Seconds()),
	})
}

// MobileSignupVerify handles POST /api/mobile/auth/register/verify {email, code} and makes the account. Only the
// address's owner (who has the code) can learn here that it already has one.
func (m *MobileHandler) MobileSignupVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		types.WriteError(w, http.StatusBadRequest, types.ErrCodeValidation, "Invalid JSON body")
		return
	}
	email, code := strings.TrimSpace(strings.ToLower(req.Email)), strings.TrimSpace(req.Code)
	otp, err := m.queries.GetOTPByEmail(r.Context(), email)
	if errors.Is(err, pgx.ErrNoRows) {
		types.WriteError(w, http.StatusUnauthorized, types.ErrCodeUnauthorized, "Invalid or expired code")
		return
	}
	if err != nil {
		slog.Error("mobile signup verify: lookup", "error", err)
		types.WriteInternalError(w)
		return
	}
	if otp.Attempts >= otp.MaxAttempts {
		types.WriteError(w, http.StatusTooManyRequests, types.ErrCodeRateLimited, "Too many failed attempts. Please request a new code.")
		return
	}
	if code == "" || hashToken(code) != otp.CodeHash {
		_ = m.queries.IncrementOTPAttempts(r.Context(), otp.ID)
		types.WriteError(w, http.StatusUnauthorized, types.ErrCodeUnauthorized,
			fmt.Sprintf("Invalid code. %d attempt(s) remaining.", otp.MaxAttempts-otp.Attempts-1))
		return
	}
	var meta registerMetadata
	if json.Unmarshal(otp.Metadata, &meta) != nil || meta.PasswordHash == "" { // a sign-in code, not a sign-up one
		types.WriteError(w, http.StatusUnauthorized, types.ErrCodeUnauthorized, "Invalid or expired code")
		return
	}
	_ = m.queries.MarkOTPUsed(r.Context(), otp.ID)

	username, err := m.generateUniqueUsername(r.Context(), email)
	if err != nil {
		slog.Error("mobile signup verify: username", "error", err)
		types.WriteInternalError(w)
		return
	}
	user, err := m.queries.CreateUser(r.Context(), db.CreateUserParams{
		Username:       username,
		Email:          email,
		PasswordHash:   pgtype.Text{String: meta.PasswordHash, Valid: true},
		FavoriteGenres: []string{},
		EmailVerified:  true, // the code proved it
	})
	if err != nil {
		if isUniqueViolation(err) {
			msg := "That didn't work. Start again."
			if _, err := m.queries.GetUserByEmail(r.Context(), email); err == nil {
				msg = "This email already has an account. Sign in instead."
			}
			types.WriteError(w, http.StatusConflict, types.ErrCodeConflict, msg)
			return
		}
		slog.Error("mobile signup verify: create user", "error", err)
		types.WriteInternalError(w)
		return
	}
	tok, refreshTok, err := m.issueMobileSession(r, user.ID)
	if err != nil {
		slog.Error("mobile signup verify: issue token", "error", err)
		types.WriteInternalError(w)
		return
	}
	types.WriteJSON(w, http.StatusCreated, map[string]any{
		"token":         tok,
		"refresh_token": refreshTok,
		"user":          toMobileUser(user),
	})
}
