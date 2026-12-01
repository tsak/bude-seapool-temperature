package main

import (
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"time"
)

// NewServer builds the HTTP handler serving the web page, API endpoints and generated images.
func NewServer(cfg *Config, sm *StateManager, monnit *Monnit) (http.Handler, error) {
	generators := make(map[string]*ImageGenerator)
	generators["temperature"] = NewImageGenerator(cfg.ImageWidth, cfg.ImageHeight, "", GenerateDisplayImage)
	generators["website"] = NewImageGenerator(300, 125, "", GenerateWebsiteImage)
	generators["tiny"] = NewImageGenerator(100, 50, "", GenerateTinyImage)

	// In maintenance mode, use maintenance image generators instead
	if cfg.MaintenanceMessage != "" {
		generators["temperature"] = NewImageGenerator(cfg.ImageWidth, cfg.ImageHeight, cfg.MaintenanceMessage, GenerateMaintenanceDisplayImage)
		generators["website"] = NewImageGenerator(300, 125, cfg.MaintenanceMessage, GenerateMaintenanceWebsiteImage)
		generators["tiny"] = NewImageGenerator(100, 50, cfg.MaintenanceMessage, GenerateMaintenanceTinyImage)
	}

	index, err := template.ParseFiles("./views/index.html")
	if err != nil {
		return nil, err
	}

	favicon, err := os.ReadFile("./favicon.png")
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/x-icon")
		w.Header().Set("Cache-Control", "public, max-age=31536000")
		_, _ = w.Write(favicon)
	})

	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		err := index.Execute(w, map[string]any{
			"width":  cfg.ImageWidth,
			"height": cfg.ImageHeight,
		})
		if err != nil {
			slog.Warn("Unable to render index", "error", err)
		}
	})

	// Public API endpoint to get latest temperature
	mux.HandleFunc("GET /api/v1/temperature", func(w http.ResponseWriter, r *http.Request) {
		// Pass a pointer so MessageDate's pointer-receiver MarshalJSON is used
		last := monnit.LastReading().ToApiMessage()
		writeJSON(w, &last)
	})

	// Public API endpoint to get a list of the last readings returned by Monnit
	mux.HandleFunc("GET /api/v1/temperatures", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, monnit.ToApiResponse())
	})

	for imageType, generator := range generators {
		mux.HandleFunc("GET /"+imageType+".png", func(w http.ResponseWriter, r *http.Request) {
			last := monnit.LastReading()

			// Refresh image if stale
			if generator.NeedsUpdate(time.Time(last.MessageDate)) {
				slog.Debug("Stale image", "update", generator.lastUpdate, "current", time.Time(last.MessageDate), "image_type", imageType)
				err := generator.Refresh(last)
				if err != nil {
					slog.Warn("Unable to refresh image", "error", err, "image_type", imageType)
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}

			sm.IncrementImageRequests()
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(generator.GetImageBytes())
		})
	}

	return mux, nil
}

// writeJSON encodes v as JSON and writes it to the response.
func writeJSON(w http.ResponseWriter, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		slog.Warn("Unable to encode JSON", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}
