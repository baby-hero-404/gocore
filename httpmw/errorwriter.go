package httpmw

import (
	"net/http"

	"github.com/baby-hero-404/gocore/stdres"
)

// ErrorWriter makes every later stdres.WriteError on the request, including the ones in Recovery and
// iam/iamhttp, answer with write instead of the standard envelope. Register it before Recovery.
func ErrorWriter(write stdres.ErrorWriter) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(stdres.WithErrorWriter(r.Context(), write)))
		})
	}
}
