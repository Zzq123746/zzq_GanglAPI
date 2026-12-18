package middleware

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// Logger 请求日志中间件
func Logger() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 开始时间
		startTime := time.Now()

		// 请求路径
		path := c.Request.URL.Path

		// 处理请求
		c.Next()

		// 跳过健康检查等高频探针路径的日志
		if path == "/health" || path == "/setup/status" {
			return
		}

		endTime := time.Now()
		latency := endTime.Sub(startTime)

		method := c.Request.Method
		statusCode := c.Writer.Status()
		clientIP := ip.GetClientIP(c)
		protocol := c.Request.Proto
		accountID, hasAccountID := c.Request.Context().Value(ctxkey.AccountID).(int64)
		platform, _ := c.Request.Context().Value(ctxkey.Platform).(string)
		model, _ := c.Request.Context().Value(ctxkey.Model).(string)
		reason, rejected := GetIngressRejectReason(c)
		if rejected {
			recordIngressReject(c, reason)
			allowed, droppedSummary := globalIngressRejectAccessSampler.allow(endTime)
			if droppedSummary > 0 {
				logger.FromContext(c.Request.Context()).Info("ingress rejection access logs dropped",
					zap.String("component", "http.access"),
					zap.Uint64("dropped_count", droppedSummary),
					zap.Bool(logger.OpsSystemLogSkipField, true),
				)
			}
			if !allowed {
				return
			}
		}

		fields := []zap.Field{
			zap.String("component", "http.access"),
			zap.Int("status_code", statusCode),
			zap.Int64("latency_ms", latency.Milliseconds()),
			zap.String("client_ip", clientIP),
			zap.String("protocol", protocol),
			zap.String("method", method),
			zap.String("path", path),
		}
		if rejected {
			fields = append(fields,
				zap.String("ingress_reject_reason", string(reason)),
				zap.Bool(logger.OpsSystemLogSkipField, true),
			)
		}
		if hasAccountID && accountID > 0 {
			fields = append(fields, zap.Int64("account_id", accountID))
		}
		if platform != "" {
			fields = append(fields, zap.String("platform", platform))
		}
		if model != "" {
			fields = append(fields, zap.String("model", model))
		}

		// Keep the gateway timings on successful requests too. Routing may
		// include earlier attempts, and TTFT overlaps the upstream wait.
		for _, timing := range [...]struct{ key, field string }{
			{service.OpsAuthLatencyMsKey, "auth_latency_ms"},
			{service.OpsRoutingLatencyMsKey, "routing_latency_ms"},
			{service.OpsUpstreamLatencyMsKey, "upstream_latency_ms"},
			{service.OpsTimeToFirstTokenMsKey, "ttft_ms"},
		} {
			if value, ok := c.Get(timing.key); ok {
				if ms, ok := value.(int64); ok && ms >= 0 {
					fields = append(fields, zap.Int64(timing.field, ms))
				}
			}
		}

		l := logger.FromContext(c.Request.Context()).With(fields...)
		if isPanelListRead(method, path) && (latency >= 2*time.Second || statusCode >= 500) {
			l.Warn("slow or failed admin read", zap.Time("completed_at", endTime))
		} else {
			l.Info("http request completed", zap.Time("completed_at", endTime))
		}

		if len(c.Errors) > 0 {
			l.Warn("http request contains gin errors", zap.String("errors", c.Errors.String()))
		}
	}
}

func isPanelListRead(method, path string) bool {
	switch method {
	case "GET":
		return path == "/api/v1/admin/payment/orders" || path == "/api/v1/admin/accounts"
	case "POST":
		return path == "/api/v1/admin/accounts/usage/batch" || path == "/api/v1/admin/accounts/today-stats/batch"
	default:
		return false
	}
}
