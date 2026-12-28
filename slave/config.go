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
	MasterURL     string
	Token         string
	StrataURL     string
	PollInterval  time.Duration
	IdleTimeout   time.Duration
	InputDir      string
	InputJitterPx int32
	WolfReadyAddr string

	StrataStartCmd  string
	StrataStopCmd   string
	WolfUpCmd       string
	WolfDownCmd     string
	DesktopStopCmd  string
	DesktopStartCmd string
	SuspendCmd      string
	PoweroffCmd     string
	RebootCmd       string
	InhibitorCmd    string
	InhibitorLabel  string
	GameProcesses   []string
	NotifyCmd       string
	EscapeHold      time.Duration
	EscapeKeys      []uint16
}

var escapeKeyAliases = map[string]uint16{
	"esc":          1,
	"escape":       1,
	"select":       0x13a,
	"back":         0x13a,
	"start":        0x13b,
	"mode":         0x13c,
	"guide":        0x13c,
	"left":         0x110,
	"right":        0x111,
	"middle":       0x112,
	"mouse4":       0x113,
	"side":         0x113,
	"mouse5":       0x114,
	"extra":        0x114,
	"mouseforward": 0x115,
	"mouseback":    0x116,
}

func loadConfig() (config, error) {
	cfg := config{
		MasterURL:       strings.TrimRight(strings.TrimSpace(os.Getenv("KYTKIN_MASTER_URL")), "/"),
		Token:           os.Getenv("KYTKIN_TOKEN"),
		StrataURL:       strings.TrimRight(env("KYTKIN_STRATA_URL", "http://127.0.0.1:8080"), "/"),
		InputDir:        env("KYTKIN_INPUT_DIR", "/dev/input"),
		WolfReadyAddr:   envAny("127.0.0.1:47984", "KYTKIN_STREAM_READY_ADDR", "KYTKIN_KYTKIN_READY_ADDR", "KYTKIN_WOLF_READY_ADDR"),
		StrataStartCmd:  os.Getenv("KYTKIN_STRATA_START_CMD"),
		StrataStopCmd:   os.Getenv("KYTKIN_STRATA_STOP_CMD"),
		WolfUpCmd:       envAny("", "KYTKIN_STREAM_UP_CMD", "KYTKIN_KYTKIN_UP_CMD", "KYTKIN_WOLF_UP_CMD"),
		WolfDownCmd:     envAny("", "KYTKIN_STREAM_DOWN_CMD", "KYTKIN_KYTKIN_DOWN_CMD", "KYTKIN_WOLF_DOWN_CMD"),
		DesktopStopCmd:  os.Getenv("KYTKIN_DESKTOP_STOP_CMD"),
		DesktopStartCmd: os.Getenv("KYTKIN_DESKTOP_START_CMD"),
		SuspendCmd:      env("KYTKIN_SUSPEND_CMD", "systemctl suspend"),
		PoweroffCmd:     env("KYTKIN_POWEROFF_CMD", "systemctl poweroff"),
		RebootCmd:       env("KYTKIN_REBOOT_CMD", "systemctl reboot"),
		InhibitorCmd:    os.Getenv("KYTKIN_INHIBITOR_CMD"),
		InhibitorLabel:  env("KYTKIN_INHIBITOR_LABEL", "Audio or capture active"),
		NotifyCmd:       os.Getenv("KYTKIN_NOTIFY_CMD"),
	}
	if cfg.MasterURL == "" {
		return cfg, errors.New("KYTKIN_MASTER_URL is required")
	}
	if cfg.Token == "" {
		return cfg, errors.New("KYTKIN_TOKEN is required")
	}
	var err error
	if cfg.PollInterval, err = envDuration("KYTKIN_POLL_INTERVAL", time.Second); err != nil {
		return cfg, err
	}
	if cfg.IdleTimeout, err = envDuration("KYTKIN_IDLE_TIMEOUT", 15*time.Minute); err != nil {
		return cfg, err
	}
	if cfg.EscapeHold, err = envDurationAllowZero("KYTKIN_ESCAPE_HOLD", 3*time.Second); err != nil {
		return cfg, err
	}
	if cfg.EscapeHold > 0 {
		if cfg.EscapeKeys, err = parseEscapeKeys(env("KYTKIN_ESCAPE_KEYS", "esc,select")); err != nil {
			return cfg, err
		}
	}
	jitter := env("KYTKIN_INPUT_JITTER_PX", "1")
	fmt.Sscanf(jitter, "%d", &cfg.InputJitterPx)
	if cfg.InputJitterPx < 0 {
		cfg.InputJitterPx = 0
	}
	if raw := strings.TrimSpace(os.Getenv("KYTKIN_GAME_PROCESSES")); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			if p = strings.TrimSpace(p); p != "" {
				cfg.GameProcesses = append(cfg.GameProcesses, p)
			}
		}
	} else {
		cfg.GameProcesses = []string{"wine64-preloader", "wineserver", "proton", "steam_app_"}
	}
	if cfg.DesktopStopCmd == "" {
		cfg.DesktopStopCmd = `for s in $(loginctl list-sessions --no-legend 2>/dev/null | awk '{print $1}'); do t=$(loginctl show-session "$s" -p Type --value 2>/dev/null); case "$t" in wayland|x11) loginctl terminate-session "$s" || true;; esac; done`
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// envAny returns the first non-empty environment variable among keys, or
// fallback. It keeps older variable names working across upgrades.
func envAny(fallback string, keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return fallback
}

func parseEscapeKeys(raw string) ([]uint16, error) {
	seen := make(map[uint16]bool)
	var out []uint16
	for _, part := range strings.Split(raw, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "" {
			continue
		}
		code, ok := escapeKeyAliases[name]
		if !ok {
			if n, err := strconv.Atoi(name); err == nil && n >= 0 && n <= 0xffff {
				code = uint16(n)
				ok = true
			}
		}
		if !ok {
			return nil, fmt.Errorf("KYTKIN_ESCAPE_KEYS: unknown key %q", part)
		}
		if !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("KYTKIN_ESCAPE_KEYS: no keys configured")
	}
	return out, nil
}

func envDurationAllowZero(key string, fallback time.Duration) (time.Duration, error) {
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
