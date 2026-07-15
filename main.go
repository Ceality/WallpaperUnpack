package main

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"wallpaperunpack/internal/app"
	"wallpaperunpack/internal/config"
)

//go:embed frontend-dist
var webAssets embed.FS

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	dist, err := fs.Sub(webAssets, "frontend-dist")
	if err != nil {
		slog.Error("load embedded frontend", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx, cfg, dist); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
