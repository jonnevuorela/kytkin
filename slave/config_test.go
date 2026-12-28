package main

import (
	"strings"
	"testing"
	"time"
)

func setBaseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("KYTKIN_MASTER_URL", "http://master.example:8788")
	t.Setenv("KYTKIN_TOKEN", "secret")
}

func clearStreamEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"KYTKIN_STREAM_READY_ADDR", "KYTKIN_STREAM_UP_CMD", "KYTKIN_STREAM_DOWN_CMD",
		"KYTKIN_KYTKIN_READY_ADDR", "KYTKIN_KYTKIN_UP_CMD", "KYTKIN_KYTKIN_DOWN_CMD",
		"KYTKIN_WOLF_READY_ADDR", "KYTKIN_WOLF_UP_CMD", "KYTKIN_WOLF_DOWN_CMD",
		"KYTKIN_REBOOT_CMD", "KYTKIN_ESCAPE_HOLD", "KYTKIN_ESCAPE_KEYS",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	setBaseEnv(t)
	clearStreamEnv(t)

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WolfReadyAddr != "127.0.0.1:47984" {
		t.Fatalf("WolfReadyAddr = %q", cfg.WolfReadyAddr)
	}
	if cfg.WolfUpCmd != "" || cfg.WolfDownCmd != "" {
		t.Fatalf("unexpected stream commands: %q %q", cfg.WolfUpCmd, cfg.WolfDownCmd)
	}
	if cfg.RebootCmd != "systemctl reboot" {
		t.Fatalf("RebootCmd = %q", cfg.RebootCmd)
	}
	if cfg.EscapeHold != 3*time.Second {
		t.Fatalf("EscapeHold = %s", cfg.EscapeHold)
	}
	if len(cfg.EscapeKeys) != 2 || cfg.EscapeKeys[0] != 1 || cfg.EscapeKeys[1] != 0x13a {
		t.Fatalf("EscapeKeys = %v", cfg.EscapeKeys)
	}
}

func TestLoadConfigStreamEnv(t *testing.T) {
	setBaseEnv(t)
	clearStreamEnv(t)
	t.Setenv("KYTKIN_STREAM_READY_ADDR", "127.0.0.1:5000")
	t.Setenv("KYTKIN_STREAM_UP_CMD", "compose up")
	t.Setenv("KYTKIN_STREAM_DOWN_CMD", "compose down")
	t.Setenv("KYTKIN_REBOOT_CMD", "systemctl reboot --force")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WolfReadyAddr != "127.0.0.1:5000" || cfg.WolfUpCmd != "compose up" || cfg.WolfDownCmd != "compose down" {
		t.Fatalf("stream config = %+v", cfg)
	}
	if cfg.RebootCmd != "systemctl reboot --force" {
		t.Fatalf("RebootCmd = %q", cfg.RebootCmd)
	}
}

func TestLoadConfigLegacyStreamEnv(t *testing.T) {
	setBaseEnv(t)
	clearStreamEnv(t)
	t.Setenv("KYTKIN_KYTKIN_READY_ADDR", "127.0.0.1:6000")
	t.Setenv("KYTKIN_KYTKIN_UP_CMD", "legacy up")
	t.Setenv("KYTKIN_KYTKIN_DOWN_CMD", "legacy down")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WolfReadyAddr != "127.0.0.1:6000" || cfg.WolfUpCmd != "legacy up" || cfg.WolfDownCmd != "legacy down" {
		t.Fatalf("legacy stream config = %+v", cfg)
	}
}

func TestParseEscapeKeys(t *testing.T) {
	codes, err := parseEscapeKeys("esc, select, mouse4, 314")
	if err != nil {
		t.Fatal(err)
	}
	want := []uint16{1, 0x13a, 0x113}
	if len(codes) != len(want) {
		t.Fatalf("codes = %v, want %v", codes, want)
	}
	for i := range want {
		if codes[i] != want[i] {
			t.Fatalf("codes = %v, want %v", codes, want)
		}
	}
	if _, err := parseEscapeKeys("esc,nope"); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("unknown key error = %v", err)
	}
	if _, err := parseEscapeKeys(" , "); err == nil {
		t.Fatal("empty key list should fail")
	}
}

func TestEscapeDisabledWithZeroHold(t *testing.T) {
	setBaseEnv(t)
	clearStreamEnv(t)
	t.Setenv("KYTKIN_ESCAPE_HOLD", "0")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EscapeHold != 0 || len(cfg.EscapeKeys) != 0 {
		t.Fatalf("escape disabled but hold=%s keys=%v", cfg.EscapeHold, cfg.EscapeKeys)
	}
}
