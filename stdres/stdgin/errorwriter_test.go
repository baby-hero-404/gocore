package stdgin

import (
	"errors"
	"net/http"
	"testing"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdres"
)

func TestError_UsesErrorWriterFromContext(t *testing.T) {
	c, w := ctxFor(http.MethodGet, "/x")
	c.Request = c.Request.WithContext(stdres.WithErrorWriter(c.Request.Context(),
		func(w http.ResponseWriter, _ *http.Request, err error) {
			var e *stderr.Error
			if !errors.As(err, &e) {
				t.Errorf("got %T", err)
			}
			http.Error(w, "custom", http.StatusTeapot)
		}))

	Error(c, stderr.NewNotFound("x"))

	if w.Code != http.StatusTeapot || w.Body.String() != "custom\n" || !c.IsAborted() {
		t.Errorf("got %d %q aborted=%v", w.Code, w.Body.String(), c.IsAborted())
	}
}

func TestRenderError_NilWritesNothing(t *testing.T) {
	c, w := ctxFor(http.MethodGet, "/x")
	RenderError(c, nil)
	if w.Body.Len() != 0 || c.IsAborted() {
		t.Errorf("body = %q aborted=%v", w.Body.String(), c.IsAborted())
	}
}
