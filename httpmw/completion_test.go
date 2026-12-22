package httpmw

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestInformationalResponses(t *testing.T) {
	custom := ErrorWriter(func(w http.ResponseWriter, _ *http.Request, _ error) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "custom")
	})
	tests := []struct {
		name       string
		handler    http.HandlerFunc
		wantStatus int
		wantBody   string
	}{
		{"panic after 103 still answers 500", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			panic("boom")
		}, http.StatusInternalServerError, "custom"},
		{"final status after 103 is logged", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusNotFound)
		}, http.StatusNotFound, ""},
		{"103 without a final status is a 200", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
		}, http.StatusOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			srv := httptest.NewServer(custom(RequestLogger()(Recovery()(tt.handler))))
			var interim []int
			ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
				Got1xxResponse: func(code int, _ textproto.MIMEHeader) error {
					interim = append(interim, code)
					return nil
				},
			})
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(interim, []int{http.StatusEarlyHints}) {
				t.Errorf("interim responses = %v, want one 103", interim)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			srv.Close() // waits for the handler, so the log is complete
			if resp.StatusCode != tt.wantStatus || string(body) != tt.wantBody {
				t.Errorf("got %d %q, want %d %q", resp.StatusCode, body, tt.wantStatus, tt.wantBody)
			}
			if want := `"status":` + strconv.Itoa(tt.wantStatus); !strings.Contains(logs.String(), want) {
				t.Errorf("logs %s do not contain %s", logs.String(), want)
			}
		})
	}
}

func TestRequestLogger_AbortedRequest(t *testing.T) {
	tests := []struct {
		name       string
		handler    http.HandlerFunc
		wantStatus string
	}{
		{"handler sent 101 itself", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusSwitchingProtocols)
			panic(http.ErrAbortHandler)
		}, `"status":101`},
		{"nothing sent", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, `"status":0`},
		{"partial body sent", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, "partial")
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}, `"status":202`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			// Server.Close does not wait for a connection that Recovery took over, so wait for the handler.
			handler, done := RequestLogger()(Recovery()(tt.handler)), make(chan struct{}, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handler.ServeHTTP(w, r)
				done <- struct{}{}
			}))
			defer srv.Close()
			if resp, err := http.Get(srv.URL); err == nil { //nolint:noctx // test client
				_ = resp.Body.Close()
			}
			<-done
			for _, want := range []string{`"msg":"http request aborted"`, `"level":"WARN"`, tt.wantStatus} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("logs %s do not contain %s", logs.String(), want)
				}
			}
			if strings.Contains(logs.String(), "http request completed") {
				t.Errorf("an aborted request is not completed: %s", logs.String())
			}
		})
	}
}

func TestRecovery_AbortHandlerHTTP2(t *testing.T) {
	for name, partial := range map[string]bool{"partial body": true, "nothing sent": false} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			handler := RequestLogger()(Recovery()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if partial {
					_, _ = io.WriteString(w, "partial")
					w.(http.Flusher).Flush()
				}
				panic(http.ErrAbortHandler)
			})))
			// The client sees the reset before the handler has logged, and may retry: wait for one handler.
			done := make(chan struct{}, 16)
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer func() { done <- struct{}{} }()
				handler.ServeHTTP(w, r)
			}))
			srv.EnableHTTP2 = true
			srv.StartTLS()
			resp, err := srv.Client().Get(srv.URL) //nolint:noctx // test client
			if err == nil {
				if resp.ProtoMajor != 2 {
					t.Errorf("protocol = %s, want HTTP/2", resp.Proto)
				}
				_, err = io.ReadAll(resp.Body)
				_ = resp.Body.Close()
			}
			<-done
			srv.Close()
			if err == nil {
				t.Error("the client saw a complete response")
			}
			want := `"status":0`
			if partial {
				want = `"status":200`
			}
			if !strings.Contains(logs.String(), `"msg":"http request aborted"`) || !strings.Contains(logs.String(), want) {
				t.Errorf("logs = %s, want an aborted request with %s", logs.String(), want)
			}
		})
	}
}

func TestRequestLogger_AbortThatCannotCloseIsNotCompleted(t *testing.T) {
	logs := captureLogs(t)
	serve(RequestLogger()(Recovery()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "partial")
		panic(http.ErrAbortHandler)
	}))), http.MethodGet, "/", nil)
	if !strings.Contains(logs.String(), `"msg":"http request aborted"`) || strings.Contains(logs.String(), "http request completed") {
		t.Errorf("logs = %s", logs.String())
	}
}

func TestRecovery_ErrorBodyDropsBodyHeaders(t *testing.T) {
	captureLogs(t)
	for name, value := range map[string]any{"panic": "boom", "abort that cannot close": http.ErrAbortHandler} {
		w := serve(Recovery()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", "3")
			panic(value)
		})), http.MethodGet, "/", nil)
		if w.Code != http.StatusInternalServerError || w.Header().Get("Content-Encoding") != "" || w.Header().Get("Content-Length") != "" ||
			w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Content-Disposition") != "" {
			t.Errorf("%s: got %d with headers %v", name, w.Code, w.Header())
		}
	}
}

// opaqueWriter hides the optional interfaces of the writer it wraps.
type opaqueWriter struct{ http.ResponseWriter }

// hijackOnlyWriter can take over the connection but has no Unwrap method.
type hijackOnlyWriter struct {
	http.ResponseWriter
	http.Hijacker
}

func TestRequestLogger_AbortBehindAWriterWithoutUnwrap(t *testing.T) {
	opaque := func(w http.ResponseWriter) http.ResponseWriter { return opaqueWriter{w} }
	hijackOnly := func(w http.ResponseWriter) http.ResponseWriter { return hijackOnlyWriter{w, w.(http.Hijacker)} }
	tests := []struct {
		name       string
		wrap       func(http.ResponseWriter) http.ResponseWriter
		partial    bool
		closed     bool // the client must see an error
		wantStatus string
	}{
		{"cannot be closed, partial body", opaque, true, false, `"status":200`},
		{"closed, partial body", hijackOnly, true, true, `"status":200`},
		{"closed, nothing sent", hijackOnly, false, true, `"status":0`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			recovery := Recovery()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.partial {
					_, _ = io.WriteString(w, "partial")
				}
				panic(http.ErrAbortHandler)
			}))
			wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { recovery.ServeHTTP(tt.wrap(w), r) })
			// Two loggers: the outer one must see the abort too.
			handler, done := RequestLogger()(RequestLogger()(wrapped)), make(chan struct{}, 16)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer func() { done <- struct{}{} }()
				handler.ServeHTTP(w, r)
			}))
			defer srv.Close()
			resp, err := http.Post(srv.URL, "text/plain", nil) //nolint:noctx // test client; POST is not retried
			if err == nil {
				_, err = io.ReadAll(resp.Body)
				_ = resp.Body.Close()
			}
			<-done
			if (err != nil) != tt.closed {
				t.Errorf("client error = %v, want an error = %v", err, tt.closed)
			}
			if strings.Contains(logs.String(), "http request completed") {
				t.Errorf("an aborted request is not completed: %s", logs.String())
			}
			aborted := 0
			for _, line := range strings.Split(logs.String(), "\n") {
				if strings.Contains(line, `"msg":"http request aborted"`) && strings.Contains(line, tt.wantStatus) {
					aborted++
				}
			}
			if aborted != 2 {
				t.Errorf("got %d aborted lines with %s, want 2: %s", aborted, tt.wantStatus, logs.String())
			}
		})
	}
}

// net/http panics on such a status before it sends anything.
func TestRecovery_InvalidStatusIsA500(t *testing.T) {
	for _, code := range []int{0, 99, 1000} {
		logs := captureLogs(t)
		handler := RequestLogger()(Recovery()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) })))
		srv := httptest.NewServer(handler)
		resp, err := http.Get(srv.URL) //nolint:noctx // test client
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		srv.Close() // waits for the handler, so the log is complete
		if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(string(body), `"code":5000`) {
			t.Errorf("%d: got %d %q, want the 500 envelope", code, resp.StatusCode, body)
		}
		if !strings.Contains(logs.String(), `"msg":"http request failed"`) || !strings.Contains(logs.String(), `"status":500`) {
			t.Errorf("%d: logs = %s", code, logs.String())
		}
	}
}
