package server

import (
	"log/slog"
	"net/http"
)

func handleStatus(logger *slog.Logger) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			logger.Info("status check")
		})
}

func handleStartExperiment(logger *slog.Logger) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			logger.Info("start experiment")
		})
}
func handleStopExperiment(logger *slog.Logger) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			logger.Info("stop experiment")
		})
}
