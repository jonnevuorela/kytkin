package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// version is injected at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	checkConfig := flag.Bool("check-config", false, "validate configuration and dependencies, then exit")
	envFile := flag.String("env-file", "", "read KEY=VALUE settings from this file first")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if *envFile != "" {
		if err := loadEnvFile(*envFile); err != nil {
			fmt.Fprintln(os.Stderr, "config:", err)
			os.Exit(2)
		}
	}
	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(2)
	}
	if *checkConfig {
		if err := validateRuntimeDeps(cfg); err != nil {
			fmt.Fprintln(os.Stderr, "dependency:", err)
			os.Exit(2)
		}
		fmt.Println("configuration ok")
		return
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	node, err := NewNode(cfg, logger, version)
	if err != nil {
		fmt.Fprintln(os.Stderr, "node:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := node.Run(ctx); err != nil {
		logger.Error("node stopped", "err", err)
		os.Exit(1)
	}
}

func validateRuntimeDeps(cfg config) error {
	for _, cmd := range []string{"docker", "systemctl"} {
		if _, err := exec.LookPath(cmd); err != nil {
			return fmt.Errorf("%s not found in PATH", cmd)
		}
	}
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		return fmt.Errorf("docker compose plugin is unavailable: %w", err)
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		return fmt.Errorf("Docker daemon is not reachable: %w", err)
	}
	for _, dir := range []string{cfg.ServicesDir, cfg.StateDir} {
		if _, err := os.Stat(dir); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("cannot access %s: %w", dir, err)
		}
	}
	if _, err := os.Stat(cfg.CatalogDir); err != nil {
		return fmt.Errorf("service catalog %s is not readable: %w", cfg.CatalogDir, err)
	}
	return nil
}
