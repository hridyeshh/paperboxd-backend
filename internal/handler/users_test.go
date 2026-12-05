package handler

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hridyesh/paperboxd-backend/internal/types"
)

// The stub a stranger gets for a private account used to serialise
// links/favorite_genres as null, which the iOS decoder rejects, so the profile
// never opened and the Follow button was unreachable.
func TestRedactPrivateProfileKeepsArraysAndDropsReading(t *testing.T) {
	full := types.UserResponse{
		ID: "u1", Username: "alice", Name: "Alice",
		Links: []string{"https://example.com"}, FavoriteGenres: []string{"horror"},
		BooksReadCount: 40, ThoughtsCount: 12, FollowersCount: 3,
	}

	out, err := json.Marshal(redactPrivateProfile(full, false, true))
	if err != nil {
		t.Fatal(err)
	}
	body := string(out)

	for _, want := range []string{`"links":[]`, `"favorite_genres":[]`, `"pronouns":[]`, `"has_requested":true`, `"followers_count":3`} {
		if !strings.Contains(body, want) {
			t.Errorf("stub missing %s: %s", want, body)
		}
	}
	for _, leak := range []string{`example.com`, `horror`, `"books_read_count":40`, `"thoughts_count":12`} {
		if strings.Contains(body, leak) {
			t.Errorf("stub leaks %s: %s", leak, body)
		}
	}
}

// An avatar on a stranger's server would hand them every viewer's IP.
func TestAvatarURLAllowed(t *testing.T) {
	for raw, want := range map[string]bool{
		"": true,
		"https://res.cloudinary.com/pbx/image/upload/v1/avatars/u1.jpg": true,
		"https://lh3.googleusercontent.com/a/abc=s96-c":                 true,
		"data:image/svg+xml,%3Csvg%3E%3C/svg%3E":                        true,
		"https://res.cloudinary.com/otheracct/image/upload/x.jpg":       true,
		"https://res.cloudinary.com.evil.in/pbx/x.jpg":                  false,
		"http://res.cloudinary.com/pbx/image/upload/x.jpg":              false,
		"https://evil.in/pixel.png":                                     false,
		"https://pbx@evil.in/x.png":                                     false,
		"https://res.cloudinary.com:8443/pbx/x.jpg":                     false,
		"javascript:alert(1)":                                           false,
		"data:image/svg+xml," + strings.Repeat("a", 5000):               false,
	} {
		if got := avatarURLAllowed(raw); got != want {
			t.Errorf("avatarURLAllowed(%.60q) = %v, want %v", raw, got, want)
		}
	}
}
