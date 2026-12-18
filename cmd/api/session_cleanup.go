package main

import (
	"context"
	"log/slog"
	"time"
)

const sessionCleanupInterval = time.Hour

func cleanExpiredSessions(ctx context.Context, logger *slog.Logger, interval time.Duration, cleanup func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		cleanupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := cleanup(cleanupCtx)
		cancel()
		if err != nil && ctx.Err() == nil {
			logger.Error("session cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
