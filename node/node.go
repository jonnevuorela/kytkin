package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"kytkin/protocol"
)

type Node struct {
	cfg      config
	log      *slog.Logger
	version  string
	hostname string
	mac      string
	client   *http.Client

	mu            sync.Mutex
	enabled       map[string]bool
	lastError     map[string]string
	cached        []protocol.ServiceStatus
	inhibitors    []protocol.Inhibitor
	results       []protocol.CommandResult
	lastReportErr string

	execMu sync.Mutex

	pairMu      sync.Mutex
	pairURL     string
	pairChecked time.Time

	inhibitMu         sync.Mutex
	inhibitReason     string
	logindCmd         *exec.Cmd
	screenCmd         *exec.Cmd
	inhibitHelperPath string
	screenLastAttempt time.Time
	screenDisabled    bool

	hookRan      map[string]bool
	startAttempt map[string]time.Time
}

func NewNode(cfg config, logger *slog.Logger, version string) (*Node, error) {
	if logger == nil {
		logger = slog.Default()
	}
	hostname, _ := os.Hostname()
	n := &Node{
		cfg:          cfg,
		log:          logger,
		version:      version,
		hostname:     hostname,
		mac:          detectNodeMAC(),
		client:       &http.Client{Timeout: 15 * time.Second},
		enabled:      make(map[string]bool),
		lastError:    make(map[string]string),
		hookRan:      make(map[string]bool),
		startAttempt: make(map[string]time.Time),
	}
	for _, dir := range []string{cfg.ServicesDir, cfg.StateDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, err
		}
	}
	n.loadState()
	n.writeInhibitHelper()
	if err := n.seedDefaults(); err != nil {
		logger.Warn("seed default services", "err", err)
	}
	if err := n.reconcileOnce(); err != nil {
		logger.Warn("initial reconcile", "err", err)
	}
	return n, nil
}

func (n *Node) statePath() string {
	return filepath.Join(n.cfg.StateDir, "services.json")
}

func (n *Node) loadState() {
	data, err := os.ReadFile(n.statePath())
	if err != nil {
		return
	}
	var saved map[string]bool
	if json.Unmarshal(data, &saved) == nil {
		n.mu.Lock()
		for k, v := range saved {
			n.enabled[k] = v
		}
		n.mu.Unlock()
	}
}

func (n *Node) saveStateLocked() {
	data, _ := json.MarshalIndent(n.enabled, "", "  ")
	tmp := n.statePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		n.log.Warn("save state", "err", err)
		return
	}
	_ = os.Rename(tmp, n.statePath())
}

func (n *Node) seedDefaults() error {
	marker := filepath.Join(n.cfg.StateDir, "seeded-v1")
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	for _, name := range []string{"stream", "llm"} {
		src := filepath.Join(n.cfg.CatalogDir, name)
		if info, err := os.Stat(src); err != nil || !info.IsDir() {
			continue
		}
		dst := filepath.Join(n.cfg.ServicesDir, name)
		if _, err := os.Stat(dst); errors.Is(err, os.ErrNotExist) {
			if err := copyDir(src, dst); err != nil {
				return err
			}
			n.mu.Lock()
			n.enabled[name] = false
			n.saveStateLocked()
			n.mu.Unlock()
		}
	}
	return os.WriteFile(marker, []byte("1\n"), 0644)
}

func (n *Node) Run(ctx context.Context) error {
	defer n.stopInhibitors()
	go func() {
		tick := time.NewTicker(n.cfg.ReconcileInterval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if err := n.reconcileOnce(); err != nil {
					n.log.Warn("reconcile", "err", err)
				}
			}
		}
	}()
	for {
		if err := n.checkinOnce(ctx); err != nil {
			n.log.Warn("check-in failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(n.cfg.PollInterval):
		}
	}
}

func (n *Node) checkinOnce(ctx context.Context) error {
	n.mu.Lock()
	reportedResults := append([]protocol.CommandResult(nil), n.results...)
	rep := protocol.NodeReport{
		Version:        n.version,
		Hostname:       n.hostname,
		MAC:            n.mac,
		Addresses:      detectNodeAddresses(),
		Services:       append([]protocol.ServiceStatus(nil), n.cached...),
		Inhibitors:     append([]protocol.Inhibitor(nil), n.inhibitors...),
		CommandResults: reportedResults,
		LastError:      n.lastReportErr,
	}
	n.mu.Unlock()
	body, _ := json.Marshal(rep)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.cfg.HubURL+"/internal/node/checkin", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+n.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("hub returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out protocol.CheckinResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return err
	}
	n.mu.Lock()
	if len(reportedResults) > 0 && len(n.results) >= len(reportedResults) {
		n.results = append([]protocol.CommandResult(nil), n.results[len(reportedResults):]...)
	}
	n.mu.Unlock()
	for _, cmd := range out.Commands {
		res := n.executeCommand(ctx, cmd)
		n.mu.Lock()
		n.results = append(n.results, res)
		n.mu.Unlock()
		if !res.OK {
			n.log.Warn("command failed", "type", cmd.Type, "name", cmd.Name, "err", res.Error)
		}
	}
	return nil
}

func (n *Node) executeCommand(ctx context.Context, cmd protocol.Command) protocol.CommandResult {
	n.log.Info("executing command", "type", cmd.Type, "name", cmd.Name)
	res := protocol.CommandResult{ID: cmd.ID}
	if cmd.Type == "power" {
		out, err := n.runPowerAction(ctx, cmd.Name)
		res.Output = out
		if err != nil {
			res.Error = err.Error()
			n.setReportError(err.Error())
		} else {
			n.setReportError("")
		}
		return res
	}
	n.execMu.Lock()
	defer n.execMu.Unlock()
	var err error
	var output string
	switch cmd.Type {
	case "install":
		output, err = n.installService(cmd.Name)
	case "create":
		output, err = n.createService(cmd.Name, cmd.Compose, cmd.Env)
	case "uninstall":
		output, err = n.uninstallService(cmd.Name)
	case "save":
		output, err = n.saveService(cmd.Name, cmd.Compose, cmd.Env)
	case "start":
		output, err = n.startService(cmd.Name)
	case "stop":
		output, err = n.stopService(cmd.Name)
	case "restart":
		output, err = n.restartService(cmd.Name)
	case "kill-wolf-apps":
		if cmd.Name != "stream" {
			err = fmt.Errorf("command %s is only supported for the stream service", cmd.Type)
		} else {
			output, err = n.killWolfApps(ctx)
		}
	case "epic-login-link":
		if cmd.Name != "stream" {
			err = fmt.Errorf("command %s is only supported for the stream service", cmd.Type)
		} else {
			output, err = n.epicLoginLink(ctx)
		}
	case "epic-login-complete":
		if cmd.Name != "stream" {
			err = fmt.Errorf("command %s is only supported for the stream service", cmd.Type)
		} else {
			output, err = n.completeEpicLogin(ctx, cmd.URL)
		}
	default:
		err = fmt.Errorf("unknown command %q", cmd.Type)
	}
	res.OK = err == nil
	res.Output = output
	if err != nil {
		res.Error = err.Error()
	}
	_ = n.reconcileOnceLocked()
	return res
}

func (n *Node) setReportError(msg string) {
	n.mu.Lock()
	n.lastReportErr = msg
	n.mu.Unlock()
}

func (n *Node) serviceDirs() []string {
	entries, err := os.ReadDir(n.cfg.ServicesDir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if _, err := os.Stat(filepath.Join(n.cfg.ServicesDir, name, "compose.yaml")); err == nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func (n *Node) reconcileOnce() error {
	n.execMu.Lock()
	defer n.execMu.Unlock()
	return n.reconcileOnceLocked()
}

func (n *Node) reconcileOnceLocked() error {
	names := n.serviceDirs()
	var statuses []protocol.ServiceStatus
	var reasons []string
	for _, name := range names {
		status, err := n.collectServiceStatus(name)
		if err != nil {
			n.log.Warn("collect status", "service", name, "err", err)
			status = protocol.ServiceStatus{Name: name, Installed: true, State: "error", Error: err.Error()}
		}
		enabled := n.isEnabled(name)
		if enabled && status.State != "running" {
			if time.Since(n.startAttempt[name]) > 6*time.Second {
				n.startAttempt[name] = time.Now()
				if !n.hookRan[name] {
					if out, err := n.runHook(name, "install"); err != nil {
						n.setServiceError(name, "setup hook failed: "+err.Error()+" "+out)
					} else {
						n.hookRan[name] = true
					}
				}
				if n.getServiceError(name) != "" && !n.hookRan[name] {
					status.Error = n.getServiceError(name)
				} else if out, err := n.composeUp(name, false); err != nil {
					n.setServiceError(name, err.Error()+" "+out)
					status.State = "error"
					status.Error = n.getServiceError(name)
				} else {
					n.setServiceError(name, "")
					if fresh, err := n.collectServiceStatus(name); err == nil {
						status = fresh
					}
				}
			}
		} else if !enabled && status.State == "running" {
			if out, err := n.composeDown(name); err != nil {
				n.setServiceError(name, err.Error()+" "+out)
			} else {
				n.setServiceError(name, "")
				if fresh, err := n.collectServiceStatus(name); err == nil {
					status = fresh
				}
			}
		} else if enabled && status.State == "running" {
			n.setServiceError(name, "")
		}
		status.Enabled = enabled
		status.Error = firstNonEmpty(status.Error, n.getServiceError(name))
		statuses = append(statuses, status)
		if enabled && (status.State == "running" || !strings.EqualFold(status.Error, "")) {
			if reason := n.serviceInhibitReason(name, status); reason != "" {
				reasons = append(reasons, reason)
			}
		}
	}
	var inhibitors []protocol.Inhibitor
	for _, r := range reasons {
		inhibitors = append(inhibitors, protocol.Inhibitor{Kind: "service", Detail: r})
	}
	n.mu.Lock()
	n.cached = statuses
	n.inhibitors = inhibitors
	n.mu.Unlock()
	n.applyInhibitors(reasons)
	return nil
}

func (n *Node) isEnabled(name string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.enabled[name]
}

func (n *Node) setEnabled(name string, enabled bool) {
	n.mu.Lock()
	n.enabled[name] = enabled
	n.saveStateLocked()
	n.mu.Unlock()
}

func (n *Node) setServiceError(name, msg string) {
	n.mu.Lock()
	if strings.TrimSpace(msg) == "" {
		delete(n.lastError, name)
	} else {
		n.lastError[name] = strings.TrimSpace(msg)
	}
	n.mu.Unlock()
}

func (n *Node) getServiceError(name string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.lastError[name]
}

func (n *Node) serviceInhibitReason(name string, status protocol.ServiceStatus) string {
	dir := filepath.Join(n.cfg.ServicesDir, name)
	meta, _, err := loadMetadata(dir)
	if err != nil {
		return ""
	}
	switch meta.EffectiveInhibit() {
	case "false":
		return ""
	case "activity":
		check := meta.InhibitCheck
		if check == "" {
			check = filepath.Join("host", "activity")
		}
		script := filepath.Join(dir, check)
		if info, err := os.Stat(script); err == nil && !info.IsDir() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			err := exec.CommandContext(ctx, script).Run()
			cancel()
			if err == nil {
				return firstNonEmpty(meta.Title, name) + " is active"
			}
			return ""
		}
		fallthrough
	default:
		if status.State == "running" {
			return firstNonEmpty(meta.Title, name) + " is running"
		}
		return ""
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
