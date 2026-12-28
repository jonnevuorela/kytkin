//go:build linux

package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// notify shows a desktop notification. If KYTKIN_NOTIFY_CMD is set it is run
// with KYTKIN_NOTIFY_TITLE and KYTKIN_NOTIFY_BODY in the environment; otherwise
// notify-send is used when available. Notification failures are ignored.
func (a *Agent) notify(ctx context.Context, title, body string) {
	if strings.TrimSpace(a.cfg.NotifyCmd) != "" {
		c := exec.CommandContext(ctx, "sh", "-c", a.cfg.NotifyCmd)
		c.Env = append(os.Environ(), "KYTKIN_NOTIFY_TITLE="+title, "KYTKIN_NOTIFY_BODY="+body)
		_ = c.Run()
		return
	}
	if _, err := exec.LookPath("notify-send"); err != nil {
		return
	}
	c := exec.CommandContext(ctx, "notify-send", "-u", "critical", "-t", "1100",
		"-h", "string:x-canonical-private-synchronous:wolf-grace", title, body)
	_ = c.Run()
}
