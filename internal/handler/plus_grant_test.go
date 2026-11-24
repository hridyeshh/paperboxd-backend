package handler

import "testing"

func TestEmailListed(t *testing.T) {
	list := []string{" Hridyesh2309@gmail.com ", "test@paperboxd.in"}
	cases := map[string]bool{
		"hridyesh2309@gmail.com": true,
		"HRIDYESH2309@GMAIL.COM": true,
		"test@paperboxd.in ":     true,
		"someone@else.com":       false,
		"":                       false,
	}
	for email, want := range cases {
		if got := emailListed(list, email); got != want {
			t.Errorf("emailListed(%q) = %v, want %v", email, got, want)
		}
	}
	if emailListed(nil, "hridyesh2309@gmail.com") {
		t.Error("empty list must grant nobody")
	}
}
