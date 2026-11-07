package app

import (
	"context"
	"errors"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"testing"
)

func TestCancelledStartupDoesNotOpenResources(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// This config cannot connect; cancellation must win before any resource opens.
	if err := Run(ctx, config.Config{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
