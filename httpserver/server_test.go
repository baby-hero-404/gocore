package httpserver

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/baby-hero-404/gocore/stderr"
	"github.com/baby-hero-404/gocore/stdres"
	"github.com/baby-hero-404/gocore/stdres/stdgin"
	"github.com/gin-gonic/gin"
)

func mustNew(t *testing.T, cfg Config, opts ...Option) Server {
	t.Helper()
	srv, err := New(cfg, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestNew_SafeDefaults(t *testing.T) {
	tests := []struct {
		name       string
		cfg        Config
		wantIP     string
		wantOrigin string
		wantPath   string
	}{
		{"defaults", Config{}, "203.0.113.9", "", `"path":"/x"`},
		{"trusted proxy", Config{TrustedProxies: []string{"203.0.113.0/24"}}, "10.0.0.1", "", `"path":"/x"`},
		{"other proxy trusted", Config{TrustedProxies: []string{"192.0.2.1"}}, "203.0.113.9", "", `"path":"/x"`},
		{"origin listed", Config{AllowOrigins: []string{"https://a.example"}}, "203.0.113.9", "https://a.example", `"path":"/x"`},
		{"query logging on", Config{LogQuery: true}, "203.0.113.9", "", `"path":"/x?q=1"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			srv := mustNew(t, tt.cfg)
			srv.Engine().GET("/x", func(c *gin.Context) { c.Status(http.StatusOK) })
			req := httptest.NewRequest(http.MethodGet, "/x?q=1", nil)
			req.RemoteAddr = "203.0.113.9:1234"
			req.Header.Set("X-Forwarded-For", "10.0.0.1")
			req.Header.Set("Origin", "https://a.example")
			w := httptest.NewRecorder()
			srv.Engine().ServeHTTP(w, req)

			if got := w.Header().Get("Access-Control-Allow-Origin"); got != tt.wantOrigin {
				t.Errorf("Allow-Origin = %q, want %q", got, tt.wantOrigin)
			}
			for _, want := range []string{`"client_ip":"` + tt.wantIP + `"`, tt.wantPath} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("log %q does not contain %q", logs.String(), want)
				}
			}
		})
	}
}

func TestNew_InvalidTrustedProxy(t *testing.T) {
	if _, err := New(Config{TrustedProxies: []string{"not-an-ip"}}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestNew_Port(t *testing.T) {
	tests := []struct {
		port int
		ok   bool
	}{{0, true}, {1, true}, {65535, true}, {65536, false}, {-1, false}}
	for _, tt := range tests {
		_, err := New(Config{Port: tt.port})
		if (err == nil) != tt.ok {
			t.Errorf("port %d: err = %v, want ok = %v", tt.port, err, tt.ok)
		}
	}
}

func TestNew_InvalidPortWithListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // test listener
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	for _, port := range []int{-1, 65536} {
		if _, err := New(Config{Port: port}, WithListener(ln)); err == nil {
			t.Errorf("port %d: expected an error even though the listener is used", port)
		}
	}
}

// Gin's own redirect prints the full URL in debug mode and answers before any middleware runs.
func TestNew_TrailingSlashDoesNotLeakTheQuery(t *testing.T) {
	logs := captureLogs(t)
	var ginOut bytes.Buffer
	prevOut, prevMode := gin.DefaultWriter, gin.Mode()
	gin.DefaultWriter = &ginOut
	gin.SetMode(gin.DebugMode)
	defer func() {
		gin.DefaultWriter = prevOut
		gin.SetMode(prevMode)
	}()

	srv := mustNew(t, Config{})
	srv.Engine().GET("/users", func(c *gin.Context) { c.Status(http.StatusOK) })
	srv.Engine().GET("/teams/", func(c *gin.Context) { c.Status(http.StatusOK) })
	for _, path := range []string{"/users/", "/teams", "/USERS"} {
		logs.Reset()
		w := httptest.NewRecorder()
		srv.Engine().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+"?token=hunter2", nil))
		if w.Code != http.StatusNotFound || w.Header().Get(HeaderRequestID) == "" {
			t.Errorf("%s: status = %d, request id = %q, want a 404 from the middleware chain", path, w.Code, w.Header().Get(HeaderRequestID))
		}
		assertCompletionLine(t, logs.String(), path, []string{`"status":404`})
		if strings.Contains(logs.String()+ginOut.String(), "hunter2") {
			t.Errorf("%s: the query is logged: %s%s", path, logs.String(), ginOut.String())
		}
	}
}

func TestNew_ReportsEveryInvalidField(t *testing.T) {
	_, err := New(Config{Host: "[::1]", Port: 70000, TrustedProxies: []string{"not-an-ip"}})
	var se *stderr.Error
	if !errors.As(err, &se) || se.Code != stderr.CodeValidationFailed || len(se.Details) != 3 {
		t.Fatalf("got %v, want a validation error with three details", err)
	}
}

func TestNew_LogsPanickingRequests(t *testing.T) {
	logs := captureLogs(t)
	srv := mustNew(t, Config{})
	srv.Engine().GET("/panic", func(*gin.Context) { panic("boom") })
	srv.Engine().GET("/abort", func(c *gin.Context) {
		_, _ = c.Writer.WriteString("partial")
		c.Writer.Flush()
		panic(http.ErrAbortHandler)
	})
	srv.Engine().GET("/abort-early", func(*gin.Context) { panic(http.ErrAbortHandler) })

	tests := []struct {
		path string
		want []string
	}{
		{"/panic", []string{`"msg":"http request failed"`, `"status":500`, `"level":"ERROR"`}},
		{"/abort", []string{`"msg":"http request aborted"`, `"status":200`, `"level":"WARN"`}},
		{"/abort-early", []string{`"msg":"http request aborted"`, `"status":0`, `"level":"WARN"`}},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			logs.Reset()
			// Server.Close does not wait for a connection that recovery took over, so wait for the handler.
			done := make(chan struct{}, 1)
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				srv.Engine().ServeHTTP(w, r)
				done <- struct{}{}
			}))
			defer ts.Close()
			if resp, err := http.Get(ts.URL + tt.path); err == nil { //nolint:noctx // test client
				_ = resp.Body.Close()
			}
			<-done
			assertCompletionLine(t, logs.String(), tt.path, tt.want)
		})
	}
}

// assertCompletionLine checks that logs holds exactly one request line for path containing want.
func assertCompletionLine(t *testing.T, logs, path string, want []string) {
	t.Helper()
	var lines []string
	for _, line := range strings.Split(logs, "\n") {
		if strings.Contains(line, `"msg":"http `) && strings.Contains(line, `"path":"`+path+`"`) {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("got %d request lines, want 1: %s", len(lines), logs)
	}
	for _, w := range want {
		if !strings.Contains(lines[0], w) {
			t.Errorf("request line %s does not contain %s", lines[0], w)
		}
	}
}

func TestNew_BindsConfiguredHost(t *testing.T) {
	srv := mustNew(t, Config{Host: "127.0.0.1", Port: 8765}).(*serverImpl)
	if srv.httpServer.Addr != "127.0.0.1:8765" {
		t.Errorf("Addr = %q", srv.httpServer.Addr)
	}
	if srv.httpServer.ReadHeaderTimeout != DefaultConfig().ReadHeaderTimeout {
		t.Errorf("ReadHeaderTimeout = %v", srv.httpServer.ReadHeaderTimeout)
	}
}

func customWriter(w http.ResponseWriter, _ *http.Request, _ error) {
	http.Error(w, "custom", http.StatusTeapot)
}

func TestWithErrorWriter_CoversPanicsAndHandlers(t *testing.T) {
	captureLogs(t)
	srv := mustNew(t, Config{}, WithErrorWriter(customWriter))
	srv.Engine().GET("/panic", func(*gin.Context) { panic("boom") })
	srv.Engine().GET("/error", func(c *gin.Context) { stdgin.Error(c, stderr.NewNotFound("x")) })
	for _, path := range []string{"/panic", "/error"} {
		w := httptest.NewRecorder()
		srv.Engine().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusTeapot || w.Body.String() != "custom\n" {
			t.Errorf("%s: got %d %q", path, w.Code, w.Body.String())
		}
	}
}

func TestRecoveryMiddleware_AfterPartialResponse(t *testing.T) {
	logs := captureLogs(t)
	engine := gin.New()
	engine.Use(RecoveryMiddleware())
	engine.GET("/x", func(c *gin.Context) {
		c.String(http.StatusOK, "partial")
		panic("boom")
	})
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Body.String() != "partial" {
		t.Errorf("body = %q, want only what the handler wrote", w.Body.String())
	}
	if strings.Count(logs.String(), `"level":"ERROR"`) != 1 {
		t.Errorf("the panic must be logged once: %q", logs.String())
	}
}

func TestRecoveryMiddleware_AbortHandler(t *testing.T) {
	captureLogs(t)
	engine := gin.New()
	engine.Use(RecoveryMiddleware())
	engine.GET("/x", func(c *gin.Context) {
		_, _ = c.Writer.WriteString("partial")
		c.Writer.Flush()
		panic(http.ErrAbortHandler)
	})

	t.Run("the client sees a broken response", func(t *testing.T) {
		ts := httptest.NewServer(engine)
		defer ts.Close()
		resp, err := http.Get(ts.URL + "/x") //nolint:noctx // test client
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if body, err := io.ReadAll(resp.Body); err == nil {
			t.Errorf("read %q without error, want a truncated body error", body)
		}
	})
	t.Run("a connection that cannot be closed does not panic", func(t *testing.T) {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
		if w.Body.String() != "partial" {
			t.Errorf("body = %q", w.Body.String())
		}
	})
}

func TestStart_WithListener(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := mustNew(t, Config{Port: 1}, WithListener(ln))
	srv.Engine().GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := run(srv, ctx)
	if status, body := get(t, port, "/ping"); status != http.StatusOK || body != "pong" {
		t.Errorf("got %d %q", status, body)
	}
	cancel()
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
}

// opaqueWriter wraps Gin's writer without an Unwrap method, as gzip middleware commonly does.
type opaqueWriter struct{ gin.ResponseWriter }

// unwrappableWriter wraps Gin's writer and exposes it.
type unwrappableWriter struct{ gin.ResponseWriter }

func (w unwrappableWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// discardingWriter stands for a buffering writer that is never flushed.
type discardingWriter struct{ gin.ResponseWriter }

func (discardingWriter) Write(b []byte) (int, error) { return len(b), nil }

func TestAbortHandler_WrappedWritersAndHTTP2(t *testing.T) {
	opaque := func(c *gin.Context) { c.Writer = opaqueWriter{c.Writer}; c.Next() }
	unwrappable := func(c *gin.Context) { c.Writer = unwrappableWriter{c.Writer}; c.Next() }
	recovery, logger := RecoveryMiddleware(), RequestLoggerMiddleware()
	tests := []struct {
		name   string
		http2  bool
		broken bool // the client must see an error
		chain  []gin.HandlerFunc
	}{
		{"wrapped inside recovery", false, true, []gin.HandlerFunc{logger, recovery, opaque}},
		{"wrapped inside recovery, HTTP/2", true, true, []gin.HandlerFunc{logger, recovery, opaque}},
		{"plain, HTTP/2", true, true, []gin.HandlerFunc{logger, recovery}},
		{"unwrappable outside recovery", false, true, []gin.HandlerFunc{logger, unwrappable, recovery}},
		{"unwrappable outside recovery, HTTP/2", true, true, []gin.HandlerFunc{logger, unwrappable, recovery}},
		{"opaque outside recovery cannot be closed", false, false, []gin.HandlerFunc{logger, opaque, recovery}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			engine := gin.New()
			engine.Use(tt.chain...)
			engine.GET("/x", func(c *gin.Context) {
				_, _ = c.Writer.WriteString("partial")
				c.Writer.Flush()
				panic(http.ErrAbortHandler)
			})
			done := make(chan struct{}, 1)
			ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer func() { done <- struct{}{} }()
				engine.ServeHTTP(w, r)
			}))
			ts.EnableHTTP2 = tt.http2
			ts.StartTLS()
			defer ts.Close()
			resp, err := ts.Client().Get(ts.URL + "/x") //nolint:noctx // test client
			if err == nil {
				if (resp.ProtoMajor == 2) != tt.http2 {
					t.Errorf("protocol = %s", resp.Proto)
				}
				_, err = io.ReadAll(resp.Body)
				_ = resp.Body.Close()
			}
			<-done
			if (err != nil) != tt.broken {
				t.Errorf("client error = %v, want an error = %v", err, tt.broken)
			}
			assertCompletionLine(t, logs.String(), "/x", []string{`"msg":"http request aborted"`, `"level":"WARN"`, `"status":200`})
		})
	}
}

func TestRecoveryMiddleware_AnswersPastAnAbandonedWriter(t *testing.T) {
	captureLogs(t)
	engine := gin.New()
	engine.Use(RecoveryMiddleware(), func(c *gin.Context) {
		c.Writer = discardingWriter{c.Writer} // the panic skips the code that would have flushed it
		c.Header("Content-Encoding", "gzip")
		c.Header("Content-Type", "application/pdf")
		c.Next()
	})
	engine.GET("/panic", func(*gin.Context) { panic("boom") })
	engine.GET("/abort", func(*gin.Context) { panic(http.ErrAbortHandler) })
	for _, path := range []string{"/panic", "/abort"} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"code":5000`) {
			t.Errorf("%s: got %d %q, want the 500 envelope", path, w.Code, w.Body.String())
		}
		if got := w.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("%s: the plain error body is labelled %q", path, got)
		}
		if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
			t.Errorf("%s: the JSON error body has the content type %q", path, got)
		}
	}
}

func TestNew_Host(t *testing.T) {
	tests := []struct {
		host string
		ok   bool
	}{
		{"", true}, {"127.0.0.1", true}, {"::1", true}, {"::", true}, {"fe80::1%eth0", true}, {"localhost", true},
		{"api-1.example.com", true}, {"api.example.com.", true}, {"my_service", true},
		{"[::1]", false}, {"[::1", false}, {"127.0.0.1:80", false}, {"localhost:80", false}, {"bad host", false},
		{"http://h", false}, {"a..b", false}, {".", false}, {"-a", false}, {"a-", false}, {"300.1.1.1", false}, {"1.2.3", false},
		{"fe80::1%eth0]", false}, {"fe80::1%[eth0", false}, {"fe80::1%", false},
		{strings.Repeat("a", 64), false}, {strings.Repeat("a.", 126) + "a", true}, {strings.Repeat("a.", 127) + "a", false},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // test listener
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	for _, tt := range tests {
		for name, opts := range map[string][]Option{"no listener": nil, "listener": {WithListener(ln)}} {
			_, err := New(Config{Host: tt.host}, opts...)
			var se *stderr.Error
			if (err == nil) != tt.ok || (!tt.ok && (!errors.As(err, &se) || len(se.Details) != 1 || se.Details[0].Field != "host")) {
				t.Errorf("host %q, %s: err = %v, want ok = %v", tt.host, name, err, tt.ok)
			}
		}
	}
}

// Gin trusts every Unix socket connection, whatever SetTrustedProxies says.
func TestNew_UnixListenerClientIP(t *testing.T) {
	tests := []struct {
		name    string
		proxies []string
		wantIP  string // "" = the connection's own address
	}{
		{"no trusted proxies", nil, ""},
		{"trusted proxies", []string{"192.0.2.1"}, "10.0.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			dir, err := os.MkdirTemp("", "gocore") // t.TempDir can exceed the length limit of a socket path
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = os.RemoveAll(dir) }()
			socket := filepath.Join(dir, "s")
			ln, err := net.Listen("unix", socket) //nolint:noctx // test listener
			if err != nil {
				t.Fatal(err)
			}
			srv := mustNew(t, Config{TrustedProxies: tt.proxies}, WithListener(ln))
			remoteAddr := make(chan string, 1)
			srv.Engine().GET("/x", func(c *gin.Context) { remoteAddr <- c.Request.RemoteAddr })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := run(srv, ctx)

			transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			}}
			defer transport.CloseIdleConnections()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/x", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-Forwarded-For", "10.0.0.1")
			req.Header.Set("X-Real-IP", "10.0.0.1")
			resp, err := (&http.Client{Transport: transport}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			cancel()
			if err := wait(t, done); err != nil { // the shutdown waits for the handler, so the log is complete
				t.Fatal(err)
			}
			want := tt.wantIP
			if addr := <-remoteAddr; want == "" {
				want = addr
			}
			assertCompletionLine(t, logs.String(), "/x", []string{`"status":200`, `"client_ip":"` + want + `"`})
		})
	}
}

// net/http panics on such a status before it sends anything, but Gin already counts it as written.
func TestRecoveryMiddleware_InvalidStatusIsA500(t *testing.T) {
	logs := captureLogs(t)
	srv := mustNew(t, Config{})
	srv.Engine().GET("/status", func(c *gin.Context) { c.Status(99) })
	srv.Engine().GET("/json", func(c *gin.Context) { c.JSON(1000, gin.H{}) })
	srv.Engine().GET("/raw", func(c *gin.Context) { c.Writer.WriteHeader(99); c.Writer.WriteHeaderNow() })
	srv.Engine().GET("/keep", func(c *gin.Context) { c.Status(http.StatusAccepted); c.JSON(-1, gin.H{}) }) // -1 keeps the status
	ts := httptest.NewServer(srv.Engine())
	defer ts.Close()
	for path, want := range map[string]int{"/status": 500, "/json": 500, "/raw": 500, "/keep": 202} {
		logs.Reset()
		resp, err := http.Get(ts.URL + path) //nolint:noctx // test client
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != want || (want == 500) != strings.Contains(string(body), `"code":5000`) {
			t.Errorf("%s: got %d %q, want %d", path, resp.StatusCode, body, want)
		}
		assertCompletionLine(t, logs.String(), path, []string{`"status":` + strconv.Itoa(want)})
	}
}

func TestRecoveryMiddleware_InvalidStatusWithErrorWriter(t *testing.T) {
	captureLogs(t)
	noBody := func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusTeapot) }
	flush := func(w http.ResponseWriter, _ *http.Request, _ error) {
		w.WriteHeader(http.StatusTeapot)
		_ = http.NewResponseController(w).Flush()
		_, _ = io.WriteString(w, "late")
	}
	for name, write := range map[string]stdres.ErrorWriter{"body": customWriter, "no body": noBody, "flush first": flush} {
		srv := mustNew(t, Config{}, WithErrorWriter(write))
		srv.Engine().GET("/x", func(c *gin.Context) { c.String(99, "x") })
		w := httptest.NewRecorder()
		srv.Engine().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
		if w.Code != http.StatusTeapot || strings.Contains(w.Body.String(), "x") {
			t.Errorf("%s: got %d %q", name, w.Code, w.Body.String())
		}
	}
}

// The outer middleware must see that the response was sent, also when the ErrorWriter wrote no body.
func TestRecoveryMiddleware_AnswerIsSentWithoutABody(t *testing.T) {
	captureLogs(t)
	for name, value := range map[string]any{"panic": "boom", "abort that cannot close": http.ErrAbortHandler} {
		written := false
		engine := gin.New()
		engine.Use(
			func(c *gin.Context) { c.Next(); written = c.Writer.Written() },
			ErrorWriterMiddleware(func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusTeapot) }),
			RecoveryMiddleware(),
		)
		engine.GET("/x", func(*gin.Context) { panic(value) })
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
		if !written || w.Code != http.StatusTeapot {
			t.Errorf("%s: written = %v, status = %d", name, written, w.Code)
		}
	}
}
