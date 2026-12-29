package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type config struct {
	HubURL            string
	Token             string
	ServicesDir       string
	CatalogDir        string
	StateDir          string
	PollInterval      time.Duration
	ReconcileInterval time.Duration
	SuspendCmd        string
	RebootCmd         string
	PoweroffCmd       string
	InhibitDisabled   bool
}

func loadConfig() (config, error) {
	cfg := config{
		HubURL:      strings.TrimRight(strings.TrimSpace(os.Getenv("KYTKIN_HUB_URL")), "/"),
		Token:       os.Getenv("KYTKIN_TOKEN"),
		ServicesDir: env("KYTKIN_SERVICES_DIR", "/etc/kytkin/services"),
		CatalogDir:  env("KYTKIN_CATALOG_DIR", "/usr/local/share/kytkin/catalog"),
		StateDir:    env("KYTKIN_STATE_DIR", "/var/lib/kytkin"),
		SuspendCmd:  strings.TrimSpace(os.Getenv("KYTKIN_SUSPEND_CMD")),
		RebootCmd:   strings.TrimSpace(os.Getenv("KYTKIN_REBOOT_CMD")),
		PoweroffCmd: strings.TrimSpace(os.Getenv("KYTKIN_POWEROFF_CMD")),
	}
	if cfg.HubURL == "" {
		return cfg, errors.New("KYTKIN_HUB_URL is required")
	}
	if cfg.Token == "" {
		return cfg, errors.New("KYTKIN_TOKEN is required")
	}
	var err error
	if cfg.PollInterval, err = envDuration("KYTKIN_POLL_INTERVAL", time.Second); err != nil {
		return cfg, err
	}
	if cfg.ReconcileInterval, err = envDuration("KYTKIN_RECONCILE_INTERVAL", 3*time.Second); err != nil {
		return cfg, err
	}
	if v := strings.TrimSpace(os.Getenv("KYTKIN_INHIBIT")); v != "" {
		if off, err := strconv.ParseBool(v); err == nil && !off {
			cfg.InhibitDisabled = true
		}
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
