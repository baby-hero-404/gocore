package promgin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/baby-hero-404/gocore/monitor/prom"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestMiddlewareAndHandler(t *testing.T) {
	reg := prometheus.NewRegistry()
	recorder := prom.NewRecorder(reg)

	engine := gin.New()
	engine.Use(Middleware(recorder))
	engine.GET("/test-metric", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})
	engine.GET("/metrics", gin.WrapH(prom.HandlerFor(reg)))

	// Trigger a request to record metric
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test-metric", nil)
	engine.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Fetch /metrics
	wMetrics := httptest.NewRecorder()
	reqMetrics := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	engine.ServeHTTP(wMetrics, reqMetrics)

	if wMetrics.Code != http.StatusOK {
		t.Errorf("expected status 200 for /metrics, got %d", wMetrics.Code)
	}
	if body := wMetrics.Body.String(); !strings.Contains(body, `gocore_http_request_duration_seconds_count{method="GET",route="/test-metric",status="200"} 1`) {
		t.Errorf("the recorded request is missing from /metrics:\n%s", body)
	}
}

func inFlight(t *testing.T, reg *prometheus.Registry) float64 {
	t.Helper()
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, mf := range mfs {
		if mf.GetName() == "gocore_http_in_flight_requests" {
			return mf.GetMetric()[0].GetGauge().GetValue()
		}
	}
	t.Fatal("in-flight gauge not registered")
	return 0
}

func TestMiddleware_TracksInFlightAndRoutes(t *testing.T) {
	reg := prometheus.NewRegistry()
	recorder := prom.NewRecorder(reg)

	engine := gin.New()
	engine.Use(Middleware(recorder))
	var during float64
	engine.GET("/items/:id", func(c *gin.Context) {
		during = inFlight(t, reg)
		c.Status(http.StatusNoContent)
	})

	for _, path := range []string{"/items/7", "/no-such-route"} {
		engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}

	if during != 1 {
		t.Errorf("in flight while handling = %v, want 1", during)
	}
	if after := inFlight(t, reg); after != 0 {
		t.Errorf("in flight after requests = %v, want 0", after)
	}

	mfs, _ := reg.Gather()
	routes := map[string]bool{}
	for _, mf := range mfs {
		if mf.GetName() != "gocore_http_request_duration_seconds" {
			continue
		}
		for _, m := range mf.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "route" {
					routes[l.GetValue()] = true
				}
			}
		}
	}
	if !routes["/items/:id"] || !routes["unmatched"] {
		t.Errorf("route labels = %v, want the route template and \"unmatched\"", routes)
	}
}

func TestMiddleware_NilRecorderPassesThrough(t *testing.T) {
	engine := gin.New()
	engine.Use(Middleware(nil))
	engine.GET("/ok", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if w.Code != http.StatusOK || w.Body.String() != "ok" {
		t.Errorf("got %d %q", w.Code, w.Body.String())
	}
}

func TestHandler_ServesTheDefaultRegistry(t *testing.T) {
	engine := gin.New()
	engine.GET("/metrics", Handler())
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "go_goroutines") {
		t.Errorf("got %d %q", w.Code, w.Body.String())
	}
}

func TestMiddleware_RecordsPanickingRequests(t *testing.T) {
	reg := prometheus.NewRegistry()
	engine := gin.New()
	engine.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusInternalServerError) }))
	engine.Use(Middleware(prom.NewRecorder(reg)))
	engine.GET("/before", func(*gin.Context) { panic("boom") })
	engine.GET("/after", func(c *gin.Context) { c.String(http.StatusAccepted, "partial"); panic("boom") })
	engine.GET("/metrics", gin.WrapH(prom.HandlerFor(reg)))

	for _, path := range []string{"/before", "/after"} {
		engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	if got := inFlight(t, reg); got != 0 {
		t.Errorf("in flight after panics = %v, want 0", got)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, want := range []string{`route="/before",status="500"} 1`, `route="/after",status="202"} 1`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %s in:\n%s", want, w.Body.String())
		}
	}
}
