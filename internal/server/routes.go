package server

import (
	"log/slog"
	"net/http"
)

func addRoutes(mux *http.ServeMux, logger *slog.Logger) {
	mux.Handle("GET /api/status", handleStatus(logger))
	mux.Handle("POST /api/experiments/start", handleStartExperiment(logger))
	mux.Handle("POST /api/experiments/stop", handleStopExperiment(logger))
}
