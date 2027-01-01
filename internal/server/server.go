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
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/experiment"
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/obs"
)

const shutdownTimeout = 10 * time.Second

func NewServer(m *experiment.Manager, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	addRoutes(mux, m)
	var handler http.Handler = http.NewCrossOriginProtection().Handler(mux)
	handler = recoverPanic(logger)(handler)
	handler = accessLogMiddleware(logger)(handler)
	return handler
}

func Run(ctx context.Context, conf *config.Config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	rec := &obs.Client{Address: conf.OBSAddress, Password: conf.OBSPassword}
	defer rec.Close()
	m, err := experiment.New(*conf, rec)
	if err != nil {
		return err
	}
	monitorCtx, cancelMonitor := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); m.Monitor(monitorCtx) }()
	defer func() { cancelMonitor(); <-done; m.Shutdown() }()
	srv := NewServer(m, logger)

	httpServer := &http.Server{
		Addr:              conf.Address,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       8 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		Handler:           srv,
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
