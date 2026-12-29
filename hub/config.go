package main

import (
	"bufio"
	"fmt"
	"net"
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
	StateDir    string
	RouteHint   string
	Heartbeat   time.Duration
	WakeTimeout time.Duration
	Mock        bool

	Version        string
	UpdateCheck    bool
	UpdateInterval time.Duration
	UpdateRepo     string
	UpdateAPIURL   string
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

func loadConfig(mock bool) (config, error) {
	cfg := config{
		ListenAddr:   env("KYTKIN_LISTEN_ADDR", "127.0.0.1:8788"),
		Token:        os.Getenv("KYTKIN_TOKEN"),
		NodeMAC:      strings.TrimSpace(os.Getenv("KYTKIN_NODE_MAC")),
		WolTarget:    env("KYTKIN_WOL_TARGET", "255.255.255.255:9"),
		WebDir:       os.Getenv("KYTKIN_WEB_DIR"),
		CatalogDir:   env("KYTKIN_CATALOG_DIR", "/usr/local/share/kytkin/catalog"),
		StateDir:     env("KYTKIN_STATE_DIR", "/var/lib/kytkin"),
		RouteHint:    os.Getenv("KYTKIN_ROUTE_HINT"),
		Mock:         mock,
		UpdateCheck:  envBool("KYTKIN_UPDATE_CHECK", true),
		UpdateRepo:   env("KYTKIN_UPDATE_REPO", "jonnevuorela/kytkin"),
		UpdateAPIURL: strings.TrimSpace(os.Getenv("KYTKIN_UPDATE_API_URL")),
	}
	if isPlaceholderToken(cfg.Token) {
		return cfg, fmt.Errorf("KYTKIN_TOKEN is missing or still a placeholder; run install-hub.sh or set a random token")
	}
	if strings.ContainsAny(cfg.ListenAddr, "<>") {
		return cfg, fmt.Errorf("KYTKIN_LISTEN_ADDR contains a placeholder; use a real address:port")
	}
	if _, _, err := net.SplitHostPort(cfg.ListenAddr); err != nil {
		return cfg, fmt.Errorf("KYTKIN_LISTEN_ADDR must be host:port: %w", err)
	}
	if cfg.NodeMAC != "" {
		if _, err := net.ParseMAC(cfg.NodeMAC); err != nil {
			return cfg, fmt.Errorf("KYTKIN_NODE_MAC is not a valid MAC address: %w", err)
		}
	}
	if err := validateWOLTarget(cfg.WolTarget); err != nil {
		return cfg, err
	}
	var err error
	if cfg.Heartbeat, err = envDuration("KYTKIN_HEARTBEAT_TIMEOUT", 20*time.Second); err != nil {
		return cfg, err
	}
	if cfg.WakeTimeout, err = envDuration("KYTKIN_WAKE_TIMEOUT", 2*time.Minute); err != nil {
		return cfg, err
	}
	if cfg.UpdateInterval, err = envDuration("KYTKIN_UPDATE_CHECK_INTERVAL", 12*time.Hour); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func envBool(key string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch raw {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func validateWOLTarget(target string) error {
	host, port, err := net.SplitHostPort(target)
	if err != nil {
		return fmt.Errorf("KYTKIN_WOL_TARGET must be host:port: %w", err)
	}
	if host == "" || port == "" {
		return fmt.Errorf("KYTKIN_WOL_TARGET must contain host and port")
	}
	return nil
}

func validateHubPaths(cfg config) error {
	if cfg.WebDir != "" {
		info, err := os.Stat(cfg.WebDir)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("KYTKIN_WEB_DIR %q is not a directory", cfg.WebDir)
		}
		if _, err := os.Stat(cfg.WebDir + "/index.html"); err != nil {
			return fmt.Errorf("KYTKIN_WEB_DIR %q has no index.html (build the web panel first)", cfg.WebDir)
		}
	}
	if cfg.CatalogDir != "" {
		info, err := os.Stat(cfg.CatalogDir)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("KYTKIN_CATALOG_DIR %q is not a directory", cfg.CatalogDir)
		}
	}
	return nil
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
