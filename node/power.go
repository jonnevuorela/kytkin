package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type desktopSession struct {
	User    string
	UID     string
	Home    string
	Env     []string
	Wayland string
}

func envMap(entries []string) map[string]string {
	out := make(map[string]string, len(entries))
	for _, entry := range entries {
		if k, v, ok := strings.Cut(entry, "="); ok {
			out[k] = v
		}
	}
	return out
}

// detectDesktopSession finds the active graphical desktop user's environment.
// It reads a compositor process environment, which works for Hyprland/Sway
// even when the Node has no user bus environment of its own.
func detectDesktopSession() desktopSession {
	markers := map[string]bool{
		"Hyprland": true, "sway": true, "gnome-shell": true, "plasmashell": true,
	}
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil || !markers[strings.TrimSpace(string(comm))] {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "environ"))
		if err != nil {
			continue
		}
		env := envMap(strings.Split(string(data), "\x00"))
		uid := ""
		if data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "status")); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "Uid:") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						uid = fields[1]
					}
				}
			}
		}
		if uid == "" || uid == "0" {
			continue
		}
		if sess, ok := sessionForUID(uid, env); ok {
			return sess
		}
	}
	// Fallback: an active user runtime directory with a session bus.
	matches, _ := filepath.Glob("/run/user/*/bus")
	for _, bus := range matches {
		uid := filepath.Base(filepath.Dir(bus))
		if uid == "0" {
			continue
		}
		if sess, ok := sessionForUID(uid, map[string]string{
			"XDG_RUNTIME_DIR":          filepath.Dir(bus),
			"DBUS_SESSION_BUS_ADDRESS": "unix:path=" + bus,
		}); ok {
			return sess
		}
	}
	return desktopSession{}
}

func sessionForUID(uid string, env map[string]string) (desktopSession, bool) {
	u, err := user.LookupId(uid)
	if err != nil {
		return desktopSession{}, false
	}
	home := u.HomeDir
	runtimeDir := env["XDG_RUNTIME_DIR"]
	if runtimeDir == "" {
		runtimeDir = "/run/user/" + uid
	}
	bus := env["DBUS_SESSION_BUS_ADDRESS"]
	if bus == "" {
		if _, err := os.Stat(filepath.Join(runtimeDir, "bus")); err == nil {
			bus = "unix:path=" + filepath.Join(runtimeDir, "bus")
		}
	}
	if bus == "" {
		return desktopSession{}, false
	}
	wayland := env["WAYLAND_DISPLAY"]
	if wayland == "" {
		matches, _ := filepath.Glob(filepath.Join(runtimeDir, "wayland-*"))
		for _, m := range matches {
			if !strings.HasSuffix(m, ".lock") {
				wayland = filepath.Base(m)
				break
			}
		}
	}
	pathEnv := env["PATH"]
	if pathEnv == "" {
		pathEnv = "/usr/share/omarchy/bin:/usr/local/sbin:/usr/local/bin:/usr/bin"
	} else if !strings.Contains(pathEnv, "/usr/share/omarchy/bin") {
		pathEnv = "/usr/share/omarchy/bin:" + pathEnv
	}
	merged := []string{
		"HOME=" + home,
		"USER=" + u.Username,
		"LOGNAME=" + u.Username,
		"XDG_RUNTIME_DIR=" + runtimeDir,
		"DBUS_SESSION_BUS_ADDRESS=" + bus,
		"PATH=" + pathEnv,
	}
	if wayland != "" {
		merged = append(merged, "WAYLAND_DISPLAY="+wayland)
	}
	for _, key := range []string{"DISPLAY", "HYPRLAND_INSTANCE_SIGNATURE", "XDG_CURRENT_DESKTOP", "XDG_SESSION_TYPE"} {
		if v := env[key]; v != "" {
			merged = append(merged, key+"="+v)
		}
	}
	return desktopSession{User: u.Username, UID: uid, Home: home, Env: merged, Wayland: wayland}, true
}

func omarchyInstalled() bool {
	for _, p := range []string{"/usr/share/omarchy/bin/omarchy-system", "/usr/local/share/omarchy/bin/omarchy-system"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func runCommandAsSession(ctx context.Context, sess desktopSession, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, errors.New("empty command")
	}
	var cmd *exec.Cmd
	if sess.User != "" {
		cmdArgs := []string{"-u", sess.User, "--", "env"}
		cmdArgs = append(cmdArgs, sess.Env...)
		cmdArgs = append(cmdArgs, args...)
		cmd = exec.CommandContext(ctx, "runuser", cmdArgs...)
	} else {
		cmd = exec.CommandContext(ctx, args[0], args[1:]...)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.Bytes(), err
}

func (n *Node) runPowerAction(ctx context.Context, action string) (string, error) {
	timeout := 45 * time.Second
	if action == "suspend" {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	custom := map[string]string{
		"suspend":  n.cfg.SuspendCmd,
		"reboot":   n.cfg.RebootCmd,
		"poweroff": n.cfg.PoweroffCmd,
	}[action]
	if custom != "" {
		cmd := exec.CommandContext(ctx, "sh", "-c", custom)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return string(out), fmt.Errorf("%s command failed: %w", action, err)
		}
		return string(out), nil
	}

	sess := detectDesktopSession()
	if omarchyInstalled() && sess.User != "" && (action == "reboot" || action == "poweroff") {
		om := "reboot"
		if action == "poweroff" {
			om = "shutdown"
		}
		out, err := runCommandAsSession(ctx, sess, "/usr/share/omarchy/bin/omarchy-system", om)
		if err == nil {
			return string(out), nil
		}
		n.log.Warn("omarchy power command failed; falling back to systemctl", "action", action, "err", err, "output", strings.TrimSpace(string(out)))
	}
	unit := map[string]string{"suspend": "suspend", "reboot": "reboot", "poweroff": "poweroff"}[action]
	if unit == "" {
		return "", fmt.Errorf("unknown power action %q", action)
	}
	cmd := exec.CommandContext(ctx, "systemctl", unit)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("systemctl %s failed: %w", unit, err)
	}
	return string(out), nil
}
