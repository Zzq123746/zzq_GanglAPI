package logger

import (
	"context"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestAdminQueryWarnsOnlyOnSlowReads(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	ctx := IntoContext(context.Background(), zap.New(core).With(zap.String("request_id", "test-id")))
	AdminQuery(ctx, "orders.count", time.Now())
	AdminQuery(ctx, "orders.page", time.Now().Add(-time.Second))
	if logs.Len() != 1 {
		t.Fatalf("expected one slow query, got %d", logs.Len())
	}
	fields := logs.All()[0].ContextMap()
	duration, ok := fields["query_ms"].(int64)
	if !ok || duration < 1000 || len(fields) != 3 || fields["request_id"] != "test-id" || fields["operation"] != "orders.page" {
		t.Fatalf("unexpected fields %v", fields)
	}
}
