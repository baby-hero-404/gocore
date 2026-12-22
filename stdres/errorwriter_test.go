package stdres

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdlog"
)

func TestWriteError_UsesErrorWriterAndLogsCause(t *testing.T) {
	var logs bytes.Buffer
	prev := stdlog.Get()
	stdlog.SetDefault(stdlog.New(stdlog.WithOutput(&logs)))
	t.Cleanup(func() { stdlog.SetDefault(prev) })

	custom := func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, "custom", http.StatusTeapot)
	}
	err := stderr.Wrap(stderr.CodeDatabaseError, errors.New("dial db.internal refused"), "database operation failed")

	tests := []struct {
		name       string
		ctx        context.Context
		wantStatus int
		wantBody   string
	}{
		{"custom writer", WithErrorWriter(context.Background(), custom), http.StatusTeapot, "custom"},
		{"standard envelope", context.Background(), http.StatusInternalServerError, `"code":5001`},
		{"nil writer keeps the envelope", WithErrorWriter(context.Background(), nil), http.StatusInternalServerError, `"code":5001`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs.Reset()
			w := httptest.NewRecorder()
			WriteError(w, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(tt.ctx), err)
			if w.Code != tt.wantStatus || !strings.Contains(w.Body.String(), tt.wantBody) {
				t.Errorf("got %d %q", w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "db.internal") {
				t.Errorf("the cause reached the client: %q", w.Body.String())
			}
			if strings.Count(logs.String(), "db.internal") != 1 {
				t.Errorf("the cause must be logged once, got %q", logs.String())
			}
		})
	}
}

func TestRenderError_NilWritesNothing(t *testing.T) {
	w := httptest.NewRecorder()
	RenderError(w, httptest.NewRequest(http.MethodGet, "/", nil), nil)
	if w.Body.Len() != 0 {
		t.Errorf("body = %q", w.Body.String())
	}
}

func TestLogServerError_RedactsURLQueries(t *testing.T) {
	var logs bytes.Buffer
	prev := stdlog.Get()
	stdlog.SetDefault(stdlog.New(stdlog.WithOutput(&logs)))
	t.Cleanup(func() { stdlog.SetDefault(prev) })

	cause := &url.Error{Op: "Get", URL: "https://idp.example.com/me?access_token=hunter2", Err: errors.New("connection refused")}
	LogServerError(context.Background(), stderr.Wrap(stderr.CodeUnavailable, cause, "failed to reach oauth2 provider"))
	if got := logs.String(); strings.Contains(got, "hunter2") || !strings.Contains(got, "idp.example.com") || !strings.Contains(got, "connection refused") {
		t.Errorf("got %s, want the host and reason without the query", got)
	}
}
