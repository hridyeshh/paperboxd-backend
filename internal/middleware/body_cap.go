package middleware

import "net/http"

// BodyCap stops every request body at max bytes, so no handler decodes an endless JSON body into memory. The exempt
// paths are upload routes that cap their own body with a larger http.MaxBytesReader: a cap here would sit under
// theirs and win.
func BodyCap(max int64, exempt ...string) func(http.Handler) http.Handler {
	skip := make(map[string]bool, len(exempt))
	for _, p := range exempt {
		skip[p] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !skip[r.URL.Path] {
				r.Body = http.MaxBytesReader(w, r.Body, max)
			}
			next.ServeHTTP(w, r)
		})
	}
}
