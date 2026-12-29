package main

import (
	"strings"
	"testing"
)

const sampleEpicLog = `2026-12-29T21:25:37.466592Z DEBUG eglv2_lib::auth::sisu: Opening SISU authorize URL in system browser endpoint=https://www.epicgames.com/id/login category=Auth.Sisu.BrowserOpened
2026-12-29T21:25:37.702763Z  WARN eglv2_lib::auth::sisu: Could not open the system browser; waiting for the user to open the link error=Launcher "xdg-open" "https://www.epicgames.com/id/login?client_id=abc123&response_type=code&redirect_uri=http%3A%2F%2F127.0.0.1%3A38427%2Flauncher%2Fauthorized&scopes=basic_profile&code_challenge=challenge123&code_challenge_method=S256&state=state123&lang=en&prompt=select_account" failed with ExitStatus(unix_wait_status(768)) category=Auth.Sisu.BrowserOpenFailed
2026-12-29T21:25:37.702818Z  INFO eglv2_lib::auth::sisu: Waiting for SISU browser callback on loopback port 38427 category=Auth.Sisu.AwaitingCallback port=38427`

func TestParseEpicLoginAttempt(t *testing.T) {
	attempt, err := parseEpicLoginAttempt(sampleEpicLog)
	if err != nil {
		t.Fatalf("parseEpicLoginAttempt failed: %v", err)
	}
	if attempt.Port != "38427" || attempt.State != "state123" {
		t.Fatalf("unexpected attempt: %#v", attempt)
	}
	if !strings.HasPrefix(attempt.URL, "https://www.epicgames.com/id/login?client_id=abc123") {
		t.Fatalf("unexpected auth URL: %q", attempt.URL)
	}
}

func TestParseEpicLoginAttemptErrors(t *testing.T) {
	if _, err := parseEpicLoginAttempt(""); err != errEpicNoLink {
		t.Fatalf("empty log error = %v, want no-link", err)
	}
	stale := strings.Replace(sampleEpicLog, "port=38427", "port=1111", 1)
	if _, err := parseEpicLoginAttempt(stale); err != errEpicStale {
		t.Fatalf("mismatched port error = %v, want stale", err)
	}
	badHost := strings.ReplaceAll(sampleEpicLog, "www.epicgames.com", "evil.example.com")
	if _, err := parseEpicLoginAttempt(badHost); err != errEpicInvalidLink {
		t.Fatalf("bad host error = %v, want invalid", err)
	}
}

func TestBuildEpicCallbackURL(t *testing.T) {
	attempt := &epicLoginAttempt{Port: "38427", State: "state123"}
	raw := "http://127.0.0.1:38427/launcher/authorized?state=state123&code=code123"
	got, err := buildEpicCallbackURL(raw, attempt)
	if err != nil {
		t.Fatalf("buildEpicCallbackURL failed: %v", err)
	}
	if got != raw {
		t.Fatalf("got %q, want %q", got, raw)
	}
	cases := []string{
		"https://127.0.0.1:38427/launcher/authorized?state=state123&code=code123",
		"http://evil.example.com:38427/launcher/authorized?state=state123&code=code123",
		"http://127.0.0.1:38427/other?state=state123&code=code123",
		"http://127.0.0.1:38427/launcher/authorized?state=state123",
		"http://127.0.0.1:1111/launcher/authorized?state=state123&code=code123",
		"http://127.0.0.1:38427/launcher/authorized?state=wrong&code=code123",
	}
	for _, raw := range cases {
		if _, err := buildEpicCallbackURL(raw, attempt); err == nil {
			t.Errorf("buildEpicCallbackURL(%q) succeeded, want error", raw)
		}
	}
}

func TestWolfAppContainerName(t *testing.T) {
	for _, name := range []string{"WolfSteam_12345", "WolfLutris_1", "WolfHeroic_999", "WolfEpic_14806956789477546202"} {
		if !isWolfAppContainer(name) {
			t.Errorf("isWolfAppContainer(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"wolf", "WolfSteam", "WolfOther_123", "notWolfSteam_123"} {
		if isWolfAppContainer(name) {
			t.Errorf("isWolfAppContainer(%q) = true, want false", name)
		}
	}
}
