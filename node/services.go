package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"kytkin/protocol"
	"kytkin/servicespec"
)

func loadMetadata(dir string) (servicespec.Metadata, []byte, error) {
	return servicespec.Load(dir)
}

type psRow struct {
	Name   string `json:"Name"`
	State  string `json:"State"`
	Health string `json:"Health"`
	Status string `json:"Status"`
}

func (n *Node) composeArgs(name string) []string {
	dir := filepath.Join(n.cfg.ServicesDir, name)
	return []string{
		"compose", "-p", "kytkin-" + name,
		"--env-file", filepath.Join(dir, ".env"),
		"-f", filepath.Join(dir, "compose.yaml"),
	}
}

func (n *Node) runCompose(name string, timeout time.Duration, extra ...string) (string, error) {
	dir := filepath.Join(n.cfg.ServicesDir, name)
	ensureEnvFile(dir)
	args := append(n.composeArgs(name), extra...)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func composePSRows(out string) ([]psRow, error) {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var rows []psRow
		if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
			return nil, err
		}
		return rows, nil
	}
	var rows []psRow
	sc := bufio.NewScanner(strings.NewReader(trimmed))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var row psRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, sc.Err()
}

func (n *Node) composePS(name string) ([]psRow, error) {
	out, err := n.runCompose(name, 15*time.Second, "ps", "--format", "json")
	if err != nil {
		return nil, fmt.Errorf("docker compose ps: %w: %s", err, strings.TrimSpace(out))
	}
	return composePSRows(out)
}

func (n *Node) composeUp(name string, force bool) (string, error) {
	args := []string{"up", "-d", "--remove-orphans"}
	if force {
		args = append(args, "--force-recreate")
	}
	out, err := n.runCompose(name, 120*time.Second, args...)
	if err != nil {
		return out, fmt.Errorf("docker compose up failed: %w: %s", err, strings.TrimSpace(out))
	}
	return out, nil
}

func (n *Node) composeDown(name string) (string, error) {
	out, err := n.runCompose(name, 60*time.Second, "down", "--remove-orphans")
	if err != nil {
		return out, fmt.Errorf("docker compose down failed: %w: %s", err, strings.TrimSpace(out))
	}
	return out, nil
}

var streamPairURLRE = regexp.MustCompile(`https?://[A-Za-z0-9._-]+(?::[0-9]+)?/pin/#[A-Za-z0-9_-]+`)

func streamAddressLabel(addr protocol.NodeAddress) string {
	switch addr.Kind {
	case "tailscale":
		return "Stream address (Tailscale)"
	case "vpn":
		return "Stream address (VPN)"
	default:
		return "Stream address (LAN)"
	}
}

func streamAddressEndpoints() []protocol.Endpoint {
	addresses := detectNodeAddresses()
	out := make([]protocol.Endpoint, 0, len(addresses))
	for _, addr := range addresses {
		out = append(out, protocol.Endpoint{Label: streamAddressLabel(addr), Value: addr.Address})
	}
	return out
}

func (n *Node) streamPairingURL() string {
	n.pairMu.Lock()
	if time.Since(n.pairChecked) < 8*time.Second {
		url := n.pairURL
		n.pairMu.Unlock()
		return url
	}
	n.pairMu.Unlock()

	out, _ := n.runCompose("stream", 5*time.Second, "logs", "--tail", "200", "wolf")
	url := ""
	if matches := streamPairURLRE.FindAllString(out, -1); len(matches) > 0 {
		url = matches[len(matches)-1]
	}
	n.pairMu.Lock()
	n.pairURL = url
	n.pairChecked = time.Now()
	n.pairMu.Unlock()
	return url
}

func (n *Node) collectServiceStatus(name string) (protocol.ServiceStatus, error) {
	dir := filepath.Join(n.cfg.ServicesDir, name)
	meta, compose, err := loadMetadata(dir)
	if err != nil {
		return protocol.ServiceStatus{}, err
	}
	env, _ := os.ReadFile(filepath.Join(dir, ".env"))
	st := protocol.ServiceStatus{
		Name:        name,
		Title:       firstNonEmpty(meta.Title, name),
		Description: meta.Description,
		Icon:        meta.Icon,
		Version:     meta.Version,
		Installed:   true,
		State:       "stopped",
		Compose:     string(compose),
		Env:         string(env),
	}
	for _, ep := range meta.Endpoints {
		st.Endpoints = append(st.Endpoints, protocol.Endpoint{Label: ep.Label, URL: ep.URL})
	}
	if name == "stream" {
		st.Endpoints = append(st.Endpoints, streamAddressEndpoints()...)
	}
	rows, err := n.composePS(name)
	if err != nil {
		st.State = "error"
		st.Error = err.Error()
		return st, nil
	}
	if len(rows) == 0 {
		return st, nil
	}
	running, starting := false, false
	healths := map[string]int{}
	for _, row := range rows {
		switch strings.ToLower(row.State) {
		case "running":
			running = true
		case "restarting", "created":
			starting = true
		}
		if h := strings.ToLower(strings.TrimSpace(row.Health)); h != "" {
			healths[h]++
		}
	}
	switch {
	case starting && !running:
		st.State = "starting"
	case running:
		st.State = "running"
	default:
		st.State = "stopped"
	}
	if len(healths) > 0 {
		if healths["unhealthy"] > 0 {
			st.Health = "unhealthy"
		} else if healths["starting"] > 0 {
			st.Health = "starting"
		} else if healths["healthy"] > 0 {
			st.Health = "healthy"
		}
	}
	if name == "stream" && st.State == "running" {
		if pairing := n.streamPairingURL(); pairing != "" {
			st.Endpoints = append(st.Endpoints, protocol.Endpoint{Label: "Pairing URL", URL: pairing})
		}
	}
	return st, nil
}

func ensureEnvFile(dir string) {
	envPath := filepath.Join(dir, ".env")
	if _, err := os.Stat(envPath); err == nil {
		return
	}
	defaults, err := os.ReadFile(filepath.Join(dir, ".env.defaults"))
	if err == nil {
		_ = os.WriteFile(envPath, defaults, 0600)
		return
	}
	_ = os.WriteFile(envPath, []byte{}, 0600)
}

func parseEnvFile(data []byte) map[string]string {
	out := make(map[string]string)
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func (n *Node) checkRequirements(dir string) error {
	meta, _, err := loadMetadata(dir)
	if err != nil {
		return err
	}
	for _, req := range meta.Requires {
		kind, value, ok := strings.Cut(req, ":")
		if !ok {
			return fmt.Errorf("invalid requirement %q", req)
		}
		switch kind {
		case "command":
			if _, err := exec.LookPath(value); err != nil {
				return fmt.Errorf("required command not found: %s", value)
			}
		case "device":
			if _, err := os.Stat(value); err != nil {
				return fmt.Errorf("required device not found: %s", value)
			}
		default:
			return fmt.Errorf("unsupported requirement %q", req)
		}
	}
	return nil
}

func (n *Node) runHook(name, hook string) (string, error) {
	dir := filepath.Join(n.cfg.ServicesDir, name)
	path := filepath.Join(dir, "host", hook)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", nil
	}
	ensureEnvFile(dir)
	envData, _ := os.ReadFile(filepath.Join(dir, ".env"))
	env := append([]string(nil), os.Environ()...)
	for k, v := range parseEnvFile(envData) {
		env = append(env, k+"="+v)
	}
	env = append(env, "KYTKIN_SERVICE_NAME="+name, "KYTKIN_SERVICE_DIR="+dir)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if info.Mode()&0111 != 0 {
		cmd = exec.CommandContext(ctx, path)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", path)
	}
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("host/%s failed: %w", hook, err)
	}
	return string(out), nil
}

func (n *Node) installService(name string) (string, error) {
	if !servicespec.ValidateName(name) {
		return "", errors.New("invalid service name")
	}
	src := filepath.Join(n.cfg.CatalogDir, name)
	if info, err := os.Stat(src); err != nil || !info.IsDir() {
		return "", fmt.Errorf("service %q is not in the catalog", name)
	}
	dst := filepath.Join(n.cfg.ServicesDir, name)
	if _, err := os.Stat(dst); err == nil {
		return "", fmt.Errorf("service %q is already installed", name)
	}
	if _, _, err := servicespec.Load(src); err != nil {
		return "", fmt.Errorf("catalog service is invalid: %w", err)
	}
	if err := copyDir(src, dst); err != nil {
		return "", err
	}
	ensureEnvFile(dst)
	n.hookRan[name] = false
	n.setEnabled(name, false)
	n.setServiceError(name, "")
	return "installed " + name, nil
}

func (n *Node) createService(name, compose, env string) (string, error) {
	if !servicespec.ValidateName(name) {
		return "", errors.New("invalid service name")
	}
	dst := filepath.Join(n.cfg.ServicesDir, name)
	if _, err := os.Stat(dst); err == nil {
		return "", fmt.Errorf("service %q already exists", name)
	}
	if err := validateCompose(compose, env, name); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dst, 0755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dst, "compose.yaml"), []byte(compose), 0644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dst, ".env"), []byte(env), 0600); err != nil {
		return "", err
	}
	n.hookRan[name] = false
	n.setEnabled(name, false)
	n.setServiceError(name, "")
	return "created " + name, nil
}

func (n *Node) saveService(name, compose, env string) (string, error) {
	if !servicespec.ValidateName(name) {
		return "", errors.New("invalid service name")
	}
	dir := filepath.Join(n.cfg.ServicesDir, name)
	if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err != nil {
		return "", fmt.Errorf("service %q is not installed", name)
	}
	if err := validateCompose(compose, env, name); err != nil {
		return "", err
	}
	oldCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	oldEnv, _ := os.ReadFile(filepath.Join(dir, ".env"))
	_ = os.WriteFile(filepath.Join(dir, "compose.yaml.bak"), oldCompose, 0644)
	_ = os.WriteFile(filepath.Join(dir, ".env.bak"), oldEnv, 0600)
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(compose), 0644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0600); err != nil {
		return "", err
	}
	var out string
	if n.isEnabled(name) {
		hookOut, err := n.runHook(name, "install")
		if err != nil {
			n.setServiceError(name, err.Error())
			return hookOut, err
		}
		if err := n.checkRequirements(dir); err != nil {
			n.setServiceError(name, err.Error())
			return hookOut, err
		}
		n.hookRan[name] = true
		upOut, err := n.composeUp(name, false)
		out = hookOut + upOut
		if err != nil {
			n.setServiceError(name, err.Error())
			return out, err
		}
	}
	n.setServiceError(name, "")
	return out, nil
}

func (n *Node) startService(name string) (string, error) {
	dir := filepath.Join(n.cfg.ServicesDir, name)
	if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err != nil {
		return "", fmt.Errorf("service %q is not installed", name)
	}
	hookOut, err := n.runHook(name, "install")
	if err != nil {
		n.setServiceError(name, err.Error())
		return hookOut, err
	}
	if err := n.checkRequirements(dir); err != nil {
		n.setServiceError(name, err.Error())
		return hookOut, err
	}
	n.hookRan[name] = true
	n.setEnabled(name, true)
	cleanup := n.cleanupWolfApps(name)
	if cleanup != "" {
		hookOut += cleanup + "\n"
	}
	upOut, err := n.composeUp(name, false)
	if err != nil {
		n.setServiceError(name, err.Error())
		return hookOut + upOut, err
	}
	n.setServiceError(name, "")
	return hookOut + upOut, nil
}

func (n *Node) cleanupWolfApps(name string) string {
	if name != "stream" {
		return ""
	}
	out, err := n.killWolfApps(context.Background())
	if err != nil {
		return "cleanup Wolf apps failed: " + err.Error()
	}
	return out
}

func (n *Node) stopService(name string) (string, error) {
	n.setEnabled(name, false)
	out, err := n.composeDown(name)
	if cleanup := n.cleanupWolfApps(name); cleanup != "" {
		out += "\n" + cleanup
	}
	if err != nil {
		n.setServiceError(name, err.Error())
		return out, err
	}
	n.setServiceError(name, "")
	return out, nil
}

func (n *Node) restartService(name string) (string, error) {
	dir := filepath.Join(n.cfg.ServicesDir, name)
	if _, err := os.Stat(filepath.Join(dir, "compose.yaml")); err != nil {
		return "", fmt.Errorf("service %q is not installed", name)
	}
	hookOut, err := n.runHook(name, "install")
	if err != nil {
		n.setServiceError(name, err.Error())
		return hookOut, err
	}
	if err := n.checkRequirements(dir); err != nil {
		n.setServiceError(name, err.Error())
		return hookOut, err
	}
	n.hookRan[name] = true
	n.setEnabled(name, true)
	cleanup := n.cleanupWolfApps(name)
	if cleanup != "" {
		hookOut += cleanup + "\n"
	}
	upOut, err := n.composeUp(name, true)
	if err != nil {
		n.setServiceError(name, err.Error())
		return hookOut + upOut, err
	}
	n.setServiceError(name, "")
	return hookOut + upOut, nil
}

func (n *Node) uninstallService(name string) (string, error) {
	dir := filepath.Join(n.cfg.ServicesDir, name)
	if _, err := os.Stat(dir); err != nil {
		return "", fmt.Errorf("service %q is not installed", name)
	}
	_, _ = n.runHook(name, "uninstall")
	_ = n.cleanupWolfApps(name)
	_, _ = n.composeDown(name)
	n.setEnabled(name, false)
	n.setServiceError(name, "")
	n.mu.Lock()
	delete(n.enabled, name)
	n.saveStateLocked()
	n.mu.Unlock()
	delete(n.hookRan, name)
	delete(n.startAttempt, name)
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	return "uninstalled " + name, nil
}

func validateCompose(compose, env, name string) error {
	if _, err := servicespec.Parse([]byte(compose)); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "kytkin-validate-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.WriteFile(filepath.Join(tmp, "compose.yaml"), []byte(compose), 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, ".env"), []byte(env), 0600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-p", "kytkin-"+name,
		"--env-file", filepath.Join(tmp, ".env"), "-f", filepath.Join(tmp, "compose.yaml"), "config")
	cmd.Dir = tmp
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("compose validation failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func copyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
		return err
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil || rel == "." {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		srcFile, err := os.Open(path)
		if err != nil {
			return err
		}
		defer srcFile.Close()
		dstFile, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(dstFile, srcFile); err != nil {
			dstFile.Close()
			return err
		}
		return dstFile.Close()
	})
}

func sortedStrings(items []string) []string {
	out := append([]string(nil), items...)
	sort.Strings(out)
	return out
}
