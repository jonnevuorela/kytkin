package main

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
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

var placeholderTokens = []string{
	"replace-with", "change-me", "changeme", "example-token", "your-token", "dev-token",
}

func isPlaceholderToken(token string) bool {
	lower := strings.ToLower(strings.TrimSpace(token))
	if lower == "" || strings.ContainsAny(lower, "<>") {
		return true
	}
	for _, marker := range placeholderTokens {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func loadEnvFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = value[1 : len(value)-1]
		}
		if key != "" {
			_ = os.Setenv(key, value)
		}
	}
	return sc.Err()
}

func loadConfig() (config, error) {
	cfg := config{
		HubURL:      strings.TrimRight(strings.TrimSpace(os.Getenv("KYTKIN_HUB_URL")), "/"),
		Token:       strings.TrimSpace(os.Getenv("KYTKIN_TOKEN")),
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
	if strings.ContainsAny(cfg.HubURL, "<>") {
		return cfg, fmt.Errorf("KYTKIN_HUB_URL contains a placeholder; copy the ready command printed by install-hub.sh")
	}
	u, err := url.Parse(cfg.HubURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return cfg, fmt.Errorf("KYTKIN_HUB_URL must be an http:// or https:// URL")
	}
	lowerURL := strings.ToLower(cfg.HubURL)
	if strings.Contains(lowerURL, "example.lan") || strings.Contains(lowerURL, "replace-with") || strings.Contains(lowerURL, "hub-address") || strings.Contains(lowerURL, "hub-url") {
		return cfg, fmt.Errorf("KYTKIN_HUB_URL is still a placeholder; copy the ready command printed by install-hub.sh")
	}
	if isPlaceholderToken(cfg.Token) {
		return cfg, errors.New("KYTKIN_TOKEN is missing or still a placeholder")
	}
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
