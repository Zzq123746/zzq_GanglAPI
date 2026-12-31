//go:build unit

package service

import (
	"context"
	"testing"
	"time"
)

type retryingSpeedMonitor struct {
	startupMonitorSvc
	runs chan struct{}
}

func (s *retryingSpeedMonitor) RunDueSpeedTests(context.Context) {
	select {
	case s.runs <- struct{}{}:
	default:
	}
}

func TestStart_RetryKeepsSingleSpeedLoop(t *testing.T) {
	t.Parallel()
	svc := &retryingSpeedMonitor{runs: make(chan struct{}, 2)}
	runner := newRunnerForTest(svc)
	defer runner.Stop()
	runner.Start()
	runner.Start()
	select {
	case <-svc.runs:
	case <-time.After(30 * time.Second):
		t.Fatal("speed test did not start after monitor load failed")
	}
	if svc.loads.Load() != 2 {
		t.Fatalf("expected one startup retry, got %d loads", svc.loads.Load())
	}
	// A second loop started on the five-second retry would fire here.
	// The correct loop waits a full minute before its second sample.
	select {
	case <-svc.runs:
		t.Fatal("duplicate speed loop after startup retry")
	case <-time.After(7 * time.Second):
	}
	stoppedWithin(t, runner, time.Second)
}
