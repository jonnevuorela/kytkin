//go:build linux

package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(2)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	agent := newAgent(cfg, logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logger.Info("slave starting",
		"master", cfg.MasterURL,
		"strata", cfg.StrataURL,
		"idle_timeout", cfg.IdleTimeout.String(),
		"wolf_ready", cfg.WolfReadyAddr,
		"wolf_up_cmd_set", strings.TrimSpace(cfg.WolfUpCmd) != "",
		"escape_hold", cfg.EscapeHold.String(),
	)
	agent.Run(ctx)
	logger.Info("slave stopped")
}
