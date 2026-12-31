package server

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/experiment"
)

//go:embed web
var assets embed.FS

func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func handleAsset(file string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFileFS(w, r, assets, "web/"+file)
	}
}

func handleStatus(m *experiment.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		respond(w, http.StatusOK, m.Status())
	}
}

func handleStartExperiment(m *experiment.Manager) http.HandlerFunc {
	return command(m.Start)
}

func handleStopExperiment(m *experiment.Manager) http.HandlerFunc {
	type stopRequest struct {
		ID string `json:"experimentId"`
	}
	return command(func(v stopRequest) (experiment.Status, error) {
		return m.Stop(v.ID)
	})
}

func command[T any](fn func(T) (experiment.Status, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			respond(w, 415, map[string]string{"error": "Content-Type に application/json を指定してください"})
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		dec.DisallowUnknownFields()
		var input *T
		err := dec.Decode(&input)
		if err != nil || input == nil || dec.Decode(new(any)) != io.EOF {
			code := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				code = http.StatusRequestEntityTooLarge
			}
			respond(w, code, map[string]string{"error": "16 KiB 以内の正しい JSON オブジェクトを指定してください"})
			return
		}
		s, err := fn(*input)
		if err != nil {
			respond(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		respond(w, http.StatusAccepted, s)
	}
}
