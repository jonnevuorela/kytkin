//go:build linux

package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"wolf-control/protocol"
)

// scanGameProcess returns the first running process whose name matches one
// of the configured game/proton markers.
func scanGameProcess(markers []string) string {
	if len(markers) == 0 {
		return ""
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() || !isDigits(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(string(b))
		for _, marker := range markers {
			if marker != "" && strings.HasPrefix(comm, marker) {
				return comm
			}
		}
	}
	return ""
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func runInhibitorCmd(ctx context.Context, cmd string) bool {
	if strings.TrimSpace(cmd) == "" {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, "sh", "-c", cmd).Run() == nil
}

func probeInhibitors(cfg config, mode protocol.Mode, inFlightLLM int) []protocol.Inhibitor {
	out := []protocol.Inhibitor{}
	if inFlightLLM > 0 && mode == protocol.ModeDesktop {
		out = append(out, protocol.Inhibitor{Kind: "llm", Detail: "LLM request in flight"})
	}
	if mode != protocol.ModeDesktop {
		return out
	}
	if name := scanGameProcess(cfg.GameProcesses); name != "" {
		out = append(out, protocol.Inhibitor{Kind: "game", Detail: "Game running: " + name})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if runInhibitorCmd(ctx, cfg.InhibitorCmd) {
		out = append(out, protocol.Inhibitor{Kind: "audio", Detail: cfg.InhibitorLabel})
	}
	return out
}

func tcpReady(addr string) bool {
	if addr == "" {
		return false
	}
	conn, err := net.DialTimeout("tcp", addr, 700*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

var readyHTTPClient = &http.Client{Timeout: 1500 * time.Millisecond}

func strataReady(baseURL string) bool {
	if baseURL == "" {
		return false
	}
	req, err := http.NewRequest(http.MethodGet, baseURL+"/v1/models", nil)
	if err != nil {
		return false
	}
	resp, err := readyHTTPClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
