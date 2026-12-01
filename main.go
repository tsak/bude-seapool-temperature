package main

import (
	"log/slog"
	"net/http"
	"os"
)

//TIP To run your code, right-click the code and select <b>Run</b>. Alternatively, click
// the <icon src="AllIcons.Actions.Execute"/> icon in the gutter and select the <b>Run</b> menu item from here.

func main() {
	// Load configuration from environment
	cfg := LoadConfig()
	if cfg.Debug {
		slog.SetLogLoggerLevel(slog.LevelDebug)
		slog.Debug("config", "config", cfg)
	}

	if cfg.SensorId == "" || cfg.ApiKeyId == "" || cfg.ApiSecretKey == "" || cfg.ApiUrl == "" {
		slog.Error("missing configuration", "config", cfg)
		os.Exit(1)
	}

	// Initiate sensor reader
	monnit := NewMonnit(cfg.SensorId, cfg.ApiKeyId, cfg.ApiSecretKey, cfg.ApiUrl, cfg.RefreshInterval)

	// Initiate state
	sm, err := NewStateManager(cfg.StateFile, cfg.StateAutosaveInterval)
	if err != nil {
		slog.Error("unable to load or create state", "error", err)
	}
	slog.Debug("loaded application state", "state", sm.state, "filename", sm.filename)

	// Set up HTTP server
	handler, err := NewServer(cfg, sm, monnit)
	if err != nil {
		slog.Error("unable to set up server", "error", err)
		os.Exit(1)
	}

	// Start app server
	slog.Info("listening", "address", cfg.Address)
	if err := http.ListenAndServe(cfg.Address, handler); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
