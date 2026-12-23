// Package promgin adapts the prom package to Gin.
package promgin

import (
	"net/http"
	"time"

	"github.com/baby-hero-404/gocore/monitor/prom"
	"github.com/gin-gonic/gin"
)

// Handler exposes the default Prometheus registry for Gin, which is where prom.NewRecorder(nil) registers.
// For a custom registry use gin.WrapH(prom.HandlerFor(reg)).
func Handler() gin.HandlerFunc { return gin.WrapH(prom.Handler()) }

// Middleware records HTTP latency and status for Prometheus.
// If recorder is nil, metrics are silently skipped. A request that panics counts as a 500 unless its response
// has started, whichever side of the recovery middleware this one is on.
func Middleware(recorder *prom.Recorder) gin.HandlerFunc {
	return func(c *gin.Context) {
		if recorder == nil {
			c.Next()
			return
		}

		start := time.Now()
		recorder.IncrementInFlight()
		panicking := true
		defer func() {
			recorder.DecrementInFlight()
			route := c.FullPath()
			if route == "" {
				route = "unmatched"
			}
			status := c.Writer.Status()
			if panicking && !c.Writer.Written() {
				status = http.StatusInternalServerError // sent by the recovery middleware further out
			}
			recorder.RecordDuration(c.Request.Method, route, status, time.Since(start))
		}()
		c.Next()
		panicking = false
	}
}
