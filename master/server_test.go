package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kytkin/protocol"
)

func testServer(t *testing.T, withWeb bool) (*Server, http.Handler) {
	t.Helper()
	cfg := config{
		Token:          "secret",
		GraceDuration:  25 * time.Second,
		ManualHold:     30 * time.Minute,
		Heartbeat:      20 * time.Second,
		WakeTimeout:    2 * time.Minute,
		IdleTimeout:    15 * time.Minute,
		LLMWaitTimeout: time.Second,
		Mock:           true,
	}
	if withWeb {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>wolf</html>"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg.WebDir = dir
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := NewServer(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Handler()
}

func doJSON(t *testing.T, h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeStatus(t *testing.T, rec *httptest.ResponseRecorder) protocol.Status {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var st protocol.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestRoutesWithStaticClient(t *testing.T) {
	// Registering the static fallback next to /v1/ must not panic on Go's ServeMux.
	_, h := testServer(t, true)

	if rec := doJSON(t, h, http.MethodGet, "/healthz", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("healthz = %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "wolf") {
		t.Fatalf("index = %d %q", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodGet, "/some/spa/path", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("spa fallback = %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/", "", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST / = %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/unknown", "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown api = %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/v1/models", "", ""); rec.Code == http.StatusMethodNotAllowed {
		t.Fatalf("v1/models routed to static handler: %d", rec.Code)
	}
}

func TestProxyDirectorStripsBrowserOrigin(t *testing.T) {
	cfg := config{Token: "secret", UpstreamURL: "http://strata.example:8080", UpstreamToken: "up"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := NewServer(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	if s.proxy == nil {
		t.Fatal("proxy not configured")
	}
	req := httptest.NewRequest(http.MethodPost, "http://master:8787/v1/chat/completions", nil)
	req.Header.Set("Origin", "http://master:8787")
	req.Header.Set("Referer", "http://master:8787/")
	s.proxy.Director(req)
	if req.URL.Host != "strata.example:8080" || req.Host != "strata.example:8080" {
		t.Fatalf("proxied host = %s / %s", req.URL.Host, req.Host)
	}
	if origin := req.Header.Get("Origin"); origin != "" {
		t.Fatalf("Origin was forwarded: %q", origin)
	}
	if ref := req.Header.Get("Referer"); ref != "" {
		t.Fatalf("Referer was forwarded: %q", ref)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer up" {
		t.Fatalf("upstream Authorization = %q", got)
	}
}

func TestRunStopsWithoutMockSlave(t *testing.T) {
	s, _ := testServer(t, false)
	s.cfg.Mock = false
	s.mock = nil
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.Run(ctx, "127.0.0.1:0")
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not stop after context cancellation")
	}
}

func TestAuthAndStateFlowOverHTTP(t *testing.T) {
	_, h := testServer(t, false)

	if rec := doJSON(t, h, http.MethodGet, "/api/v1/status", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth = %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/v1/status", "wrong", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong auth = %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/v1/mode", "secret", `{not json`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid JSON = %d (want 400)", rec.Code)
	}

	initial := decodeStatus(t, doJSON(t, h, http.MethodGet, "/api/v1/status", "secret", ""))
	if initial.Presence != protocol.PresenceOffline {
		t.Fatalf("initial presence = %s", initial.Presence)
	}

	// Slave reports an active desktop with an inhibitor.
	rep := protocol.SlaveReport{
		Mode:          protocol.ModeDesktop,
		LastInputAgeS: 42,
		Inhibitors:    []protocol.Inhibitor{{Kind: "game", Detail: "Steam running"}},
	}
	body, _ := json.Marshal(rep)
	if rec := doJSON(t, h, http.MethodPost, "/internal/slave/checkin", "secret", string(body)); rec.Code != http.StatusOK {
		t.Fatalf("checkin = %d %s", rec.Code, rec.Body.String())
	}
	st := decodeStatus(t, doJSON(t, h, http.MethodGet, "/api/v1/status", "secret", ""))
	if st.Presence != protocol.PresenceDesktopActive || len(st.Inhibitors) != 1 {
		t.Fatalf("status = %+v", st)
	}

	// A primary switch is rejected with the exact reason.
	rec := doJSON(t, h, http.MethodPost, "/api/v1/mode", "secret", `{"mode":"STREAM","override":"none"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict = %d %s", rec.Code, rec.Body.String())
	}
	var conflict protocol.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.Code != "desktop_active" || !strings.Contains(conflict.Message, "input 42 s ago") || !strings.Contains(conflict.Message, "Steam running") {
		t.Fatalf("conflict body = %+v", conflict)
	}

	// Grace switch enters GRACE_COUNTDOWN and the check-in response carries the deadline.
	st = decodeStatus(t, doJSON(t, h, http.MethodPost, "/api/v1/mode", "secret", `{"mode":"STREAM","override":"grace"}`))
	if st.Presence != protocol.PresenceGraceCountdown || st.GraceDeadline == nil {
		t.Fatalf("grace status = %+v", st)
	}
	rep.LastInputAgeS = 43
	body, _ = json.Marshal(rep)
	rec = doJSON(t, h, http.MethodPost, "/internal/slave/checkin", "secret", string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("checkin during grace = %d", rec.Code)
	}
	var resp protocol.CheckinResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Override != protocol.OverrideGrace || resp.Deadline == nil || resp.GraceTarget != protocol.ModeStream {
		t.Fatalf("checkin response = %+v", resp)
	}

	// Local cancel (input on the machine) activates MANUAL_HOLD.
	rep.CancelOverride = true
	body, _ = json.Marshal(rep)
	if rec := doJSON(t, h, http.MethodPost, "/internal/slave/checkin", "secret", string(body)); rec.Code != http.StatusOK {
		t.Fatalf("cancel checkin = %d", rec.Code)
	}
	st = decodeStatus(t, doJSON(t, h, http.MethodGet, "/api/v1/status", "secret", ""))
	if st.Presence != protocol.PresenceManualHold || st.DesiredMode != protocol.ModeDesktop || st.ManualHoldUntil == nil {
		t.Fatalf("hold status = %+v", st)
	}
	rec = doJSON(t, h, http.MethodPost, "/api/v1/mode", "secret", `{"mode":"STREAM","override":"grace"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("grace during hold = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "manual_hold") {
		t.Fatalf("hold conflict body = %s", rec.Body.String())
	}

	// Timeline endpoint contains the commands and state changes.
	rec = doJSON(t, h, http.MethodGet, "/api/v1/timeline", "secret", "")
	var entries []protocol.TimelineEntry
	if err := json.Unmarshal(rec.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("empty timeline")
	}
}
