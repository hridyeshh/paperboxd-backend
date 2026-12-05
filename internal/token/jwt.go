// Package token handles JWT creation and validation.
// It is kept separate from the auth package so the middleware can
// validate tokens without creating an import cycle.
package token

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Claims holds the JWT payload. Renewable: the token's session renews with its refresh token (the web, and apps that
// say so), so it is short-lived and the mobile Bearer-only refresh, kept for old installs, won't stretch it.
type Claims struct {
	UserID    uuid.UUID `json:"user_id"`
	Renewable bool      `json:"rnw,omitempty"`
	jwt.RegisteredClaims
}

// Generate creates a signed HS256 JWT access token for a session that renews only by swapping it (old app installs).
func Generate(userID uuid.UUID, secret string, expiry time.Duration) (string, error) {
	return sign(userID, secret, expiry, false)
}

// GenerateRenewable creates one for a session that renews with its refresh token.
func GenerateRenewable(userID uuid.UUID, secret string, expiry time.Duration) (string, error) {
	return sign(userID, secret, expiry, true)
}

func sign(userID uuid.UUID, secret string, expiry time.Duration, renewable bool) (string, error) {
	now := time.Now()
	claims := Claims{
		UserID:    userID,
		Renewable: renewable,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(expiry)),
		},
	}

	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := t.SignedString([]byte(secret))
	if err != nil {
		return "", fmt.Errorf("sign access token: %w", err)
	}
	return signed, nil
}

// Parse validates and parses a JWT access token, returning the claims.
func Parse(tokenString, secret string) (*Claims, error) {
	t, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(secret), nil
	})
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, ErrTokenExpired
		}
		return nil, ErrTokenInvalid
	}

	claims, ok := t.Claims.(*Claims)
	if !ok || !t.Valid {
		return nil, ErrTokenInvalid
	}
	return claims, nil
}

// Sentinel errors.
var (
	ErrTokenExpired = errors.New("token expired")
	ErrTokenInvalid = errors.New("token invalid")
)
