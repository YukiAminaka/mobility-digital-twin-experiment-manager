package server

import (
	"net/http"

	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/experiment"
)

func addRoutes(mux *http.ServeMux, m *experiment.Manager) {
	// Web UI
	mux.Handle("GET /{$}", handleAsset("index.html"))
	mux.Handle("GET /app.js", handleAsset("app.js"))
	mux.Handle("GET /style.css", handleAsset("style.css"))

	// API
	mux.Handle("GET /api/status", handleStatus(m))
	mux.Handle("POST /api/experiments/start", handleStartExperiment(m))
	mux.Handle("POST /api/experiments/stop", handleStopExperiment(m))
}
