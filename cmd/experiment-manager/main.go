package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/config"
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/server"
)

func main() {
	ctx := context.Background()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	conf, err := config.GetConfig()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	if err := server.Run(ctx, conf, logger); err != nil {
		slog.Error("server exited", "error", err)
		os.Exit(1)
	}
}
