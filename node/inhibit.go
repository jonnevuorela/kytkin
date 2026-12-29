package main

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const screenSaverHelper = `#!/usr/bin/python3
import signal
import sys
import time
import gi
gi.require_version("Gio", "2.0")
from gi.repository import Gio, GLib

reason = sys.argv[1] if len(sys.argv) > 1 else "Kytkin service active"
conn = Gio.bus_get_sync(Gio.BusType.SESSION, None)
cookie = None
for path in ("/org/freedesktop/ScreenSaver", "/ScreenSaver"):
    try:
        res = conn.call_sync(
            "org.freedesktop.ScreenSaver", path,
            "org.freedesktop.ScreenSaver", "Inhibit",
            GLib.Variant("(ss)", ("Kytkin", reason)),
            GLib.VariantType.new("(u)"), Gio.DBusCallFlags.NONE, 1000, None)
        cookie = res.unpack()[0]
        break
    except Exception:
        continue
if cookie is None:
    sys.exit(1)
print("READY", flush=True)
stop = False
def stop_handler(_sig, _frame):
    global stop
    stop = True
signal.signal(signal.SIGTERM, stop_handler)
signal.signal(signal.SIGINT, stop_handler)
while not stop:
    time.sleep(0.25)
for path in ("/org/freedesktop/ScreenSaver", "/ScreenSaver"):
    try:
        conn.call_sync(
            "org.freedesktop.ScreenSaver", path,
            "org.freedesktop.ScreenSaver", "UnInhibit",
            GLib.Variant("(u)", (cookie,)), None,
            Gio.DBusCallFlags.NONE, 1000, None)
        break
    except Exception:
        continue
`

func (n *Node) writeInhibitHelper() {
	path := filepath.Join(n.cfg.StateDir, "screensaver-inhibit.py")
	if err := os.WriteFile(path, []byte(screenSaverHelper), 0755); err != nil {
		n.log.Warn("cannot write screensaver helper", "err", err)
		return
	}
	n.inhibitMu.Lock()
	n.inhibitHelperPath = path
	n.inhibitMu.Unlock()
}

func (n *Node) applyInhibitors(reasons []string) {
	if n.cfg.InhibitDisabled {
		reasons = nil
	}
	reason := strings.Join(reasons, "; ")
	if len(reason) > 240 {
		reason = reason[:240]
	}
	n.inhibitMu.Lock()
	defer n.inhibitMu.Unlock()
	if reason == n.inhibitReason {
		if reason == "" {
			return
		}
		if n.logindCmd == nil || n.logindCmd.Process == nil {
			n.startLogindInhibitorLocked(reason)
		}
		if n.screenCmd == nil || n.screenCmd.Process == nil {
			if time.Since(n.screenLastAttempt) > 15*time.Second && !n.screenDisabled {
				n.startScreenInhibitorLocked(reason)
			}
		}
		return
	}
	n.stopInhibitorsLocked()
	n.inhibitReason = reason
	if reason == "" {
		return
	}
	n.startLogindInhibitorLocked(reason)
	n.startScreenInhibitorLocked(reason)
}

func (n *Node) startLogindInhibitorLocked(reason string) {
	if _, err := exec.LookPath("systemd-inhibit"); err != nil {
		return
	}
	cmd := exec.Command("systemd-inhibit",
		"--what=sleep:idle", "--mode=block", "--who=Kytkin", "--why="+reason,
		"sleep", "infinity")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if err := cmd.Start(); err != nil {
		n.log.Warn("cannot start systemd-inhibit", "err", err)
		return
	}
	n.logindCmd = cmd
	go func() {
		if err := cmd.Wait(); err != nil {
			n.log.Debug("systemd-inhibit exited", "err", err)
		}
	}()
}

func (n *Node) startScreenInhibitorLocked(reason string) {
	n.screenLastAttempt = time.Now()
	if n.inhibitHelperPath == "" {
		return
	}
	if _, err := os.Stat("/usr/bin/python3"); err != nil {
		return
	}
	sess := detectDesktopSession()
	if sess.User == "" {
		return
	}
	u, err := user.Lookup(sess.User)
	if err != nil {
		return
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil {
		return
	}
	cmd := exec.Command("/usr/bin/python3", n.inhibitHelperPath, reason)
	cmd.Env = append(os.Environ(), sess.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)},
		Pdeathsig:  syscall.SIGTERM,
	}
	if err := cmd.Start(); err != nil {
		n.log.Debug("cannot start screensaver inhibitor", "err", err)
		return
	}
	n.screenCmd = cmd
	go func() {
		if err := cmd.Wait(); err != nil {
			n.log.Debug("screensaver inhibitor exited", "err", err)
		}
	}()
}

func (n *Node) stopInhibitorsLocked() {
	if n.logindCmd != nil && n.logindCmd.Process != nil {
		_ = n.logindCmd.Process.Signal(syscall.SIGTERM)
	}
	if n.screenCmd != nil && n.screenCmd.Process != nil {
		_ = n.screenCmd.Process.Signal(syscall.SIGTERM)
	}
	n.logindCmd = nil
	n.screenCmd = nil
}

func (n *Node) stopInhibitors() {
	n.inhibitMu.Lock()
	defer n.inhibitMu.Unlock()
	n.stopInhibitorsLocked()
	n.inhibitReason = ""
}
