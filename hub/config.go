package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

type config struct {
	ListenAddr  string
	Token       string
	NodeMAC     string
	WolTarget   string
	WebDir      string
	CatalogDir  string
	RouteHint   string
	Heartbeat   time.Duration
	WakeTimeout time.Duration
	Mock        bool
}

func loadConfig(mock bool) (config, error) {
	cfg := config{
		ListenAddr: env("KYTKIN_LISTEN_ADDR", "127.0.0.1:8787"),
		Token:      os.Getenv("KYTKIN_TOKEN"),
		NodeMAC:    os.Getenv("KYTKIN_NODE_MAC"),
		WolTarget:  env("KYTKIN_WOL_TARGET", "255.255.255.255:9"),
		WebDir:     os.Getenv("KYTKIN_WEB_DIR"),
		CatalogDir: env("KYTKIN_CATALOG_DIR", "/usr/local/share/kytkin/catalog"),
		RouteHint:  os.Getenv("KYTKIN_ROUTE_HINT"),
		Mock:       mock,
	}
	if cfg.Token == "" {
		return cfg, fmt.Errorf("KYTKIN_TOKEN is required")
	}
	if !mock && cfg.NodeMAC == "" {
		return cfg, fmt.Errorf("KYTKIN_NODE_MAC is required (or run with --mock)")
	}
	var err error
	if cfg.Heartbeat, err = envDuration("KYTKIN_HEARTBEAT_TIMEOUT", 20*time.Second); err != nil {
		return cfg, err
	}
	if cfg.WakeTimeout, err = envDuration("KYTKIN_WAKE_TIMEOUT", 2*time.Minute); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s: must be positive", key)
	}
	return d, nil
}
