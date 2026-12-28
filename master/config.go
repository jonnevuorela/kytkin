package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

type config struct {
	ListenAddr     string
	Token          string
	SlaveMAC       string
	WolTarget      string
	UpstreamURL    string
	UpstreamToken  string
	WebDir         string
	RouteHint      string
	IdleTimeout    time.Duration
	GraceDuration  time.Duration
	ManualHold     time.Duration
	Heartbeat      time.Duration
	WakeTimeout    time.Duration
	AutoSleep      time.Duration
	LLMWaitTimeout time.Duration
	Mock           bool
}

func loadConfig(mock bool) (config, error) {
	cfg := config{
		ListenAddr:    env("WOLF_LISTEN_ADDR", "127.0.0.1:8787"),
		Token:         os.Getenv("WOLF_TOKEN"),
		SlaveMAC:      os.Getenv("WOLF_SLAVE_MAC"),
		WolTarget:     env("WOLF_WOL_TARGET", "255.255.255.255:9"),
		UpstreamURL:   strings.TrimRight(os.Getenv("WOLF_UPSTREAM_URL"), "/"),
		UpstreamToken: os.Getenv("WOLF_UPSTREAM_TOKEN"),
		WebDir:        os.Getenv("WOLF_WEB_DIR"),
		RouteHint:     os.Getenv("WOLF_ROUTE_HINT"),
		Mock:          mock,
	}
	if cfg.Token == "" {
		return cfg, fmt.Errorf("WOLF_TOKEN is required")
	}
	if !mock && cfg.SlaveMAC == "" {
		return cfg, fmt.Errorf("WOLF_SLAVE_MAC is required (or run with --mock)")
	}
	var err error
	for _, d := range []struct {
		key string
		def time.Duration
		dst *time.Duration
	}{
		{"WOLF_IDLE_TIMEOUT", 15 * time.Minute, &cfg.IdleTimeout},
		{"WOLF_GRACE_DURATION", 25 * time.Second, &cfg.GraceDuration},
		{"WOLF_MANUAL_HOLD", 30 * time.Minute, &cfg.ManualHold},
		{"WOLF_HEARTBEAT_TIMEOUT", 20 * time.Second, &cfg.Heartbeat},
		{"WOLF_WAKE_TIMEOUT", 2 * time.Minute, &cfg.WakeTimeout},
		{"WOLF_LLM_WAIT_TIMEOUT", 90 * time.Second, &cfg.LLMWaitTimeout},
	} {
		*d.dst, err = envDuration(d.key, d.def)
		if err != nil {
			return cfg, err
		}
	}
	cfg.AutoSleep, err = envDuration("WOLF_AUTO_SLEEP", 0)
	if err != nil {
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
	if d < 0 {
		return 0, fmt.Errorf("%s: must not be negative", key)
	}
	return d, nil
}
