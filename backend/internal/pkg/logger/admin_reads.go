package logger

import (
	"context"
	"time"

	"go.uber.org/zap"
)

// AdminQuery measures the whole read, including connection wait and row decoding.
// Use a stable operation name only. Never log SQL, filter values or row contents.
func AdminQuery(ctx context.Context, operation string, started time.Time) {
	elapsed := time.Since(started)
	if elapsed < 500*time.Millisecond {
		return
	}
	FromContext(ctx).Warn("slow admin query", zap.String("operation", operation), zap.Int64("query_ms", elapsed.Milliseconds()))
}
