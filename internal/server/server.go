package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/config"
)

const shutdownTimeout = 10 * time.Second

func NewServer(conf *config.Config, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	addRoutes(mux, logger)
	var handler http.Handler = mux
	handler = recoverPanic(logger)(handler)
	handler = accessLogMiddleware(logger)(handler)
	return handler
}

func Run(ctx context.Context, conf *config.Config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := NewServer(conf, logger)

	httpServer := &http.Server{
		Addr:    conf.Server.Address + ":" + conf.Server.Port,
		Handler: srv,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("server starting", "addr", httpServer.Addr)
		serverErr <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		// ポート使用中など、停止要求の前に終了した場合。
		return fmt.Errorf("listen and serve: %w", err)
	case <-ctx.Done():
	}

	logger.Info("server shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	// srv.Shutdownが呼ばれるとhttp.ErrServerClosedを返すので
	if err := <-serverErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("listen and serve: %w", err)
	}
	return nil
}
