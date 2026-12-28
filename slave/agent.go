//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"kytkin/protocol"
)

var errAborted = errors.New("transition aborted: newer command")

type MasterClient struct {
	base  string
	token string
	http  *http.Client
}

func newMasterClient(base, token string) *MasterClient {
	return &MasterClient{
		base:  base,
		token: token,
		http:  &http.Client{Timeout: 8 * time.Second},
	}
}

func (c *MasterClient) Checkin(ctx context.Context, rep protocol.SlaveReport) (protocol.CheckinResponse, error) {
	var out protocol.CheckinResponse
	body, err := json.Marshal(rep)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/internal/slave/checkin", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("checkin: %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("checkin decode: %w", err)
	}
	return out, nil
}

type Agent struct {
	cfg    config
	client *MasterClient
	log    *slog.Logger
	input  *InputMonitor

	reportMu sync.Mutex

	mu                 sync.Mutex
	mode               protocol.Mode
	phase              protocol.Phase
	desired            protocol.Mode
	appliedVersion     uint64
	power              protocol.PowerAction
	inFlightLLM        int
	graceActive        bool
	graceDeadline      time.Time
	graceTarget        protocol.Mode
	gracePower         protocol.PowerAction
	graceStartActivity uint64
	graceLastSecond    int
	cancelRequested    bool
	lastError          string
	failedTarget       protocol.Mode
	failedVersion      uint64
	escapeRequested    bool

	signalCh chan struct{}
}

func newAgent(cfg config, logger *slog.Logger) *Agent {
	if logger == nil {
		logger = slog.Default()
	}
	a := &Agent{
		cfg:             cfg,
		client:          newMasterClient(cfg.MasterURL, cfg.Token),
		log:             logger,
		input:           NewInputMonitor(cfg.InputDir, cfg.InputJitterPx, cfg.EscapeKeys, logger),
		mode:            protocol.ModeDesktop,
		desired:         protocol.ModeDesktop,
		graceLastSecond: -1,
		signalCh:        make(chan struct{}, 1),
	}
	return a
}

func (a *Agent) Run(ctx context.Context) {
	a.input.Start(ctx)
	go a.executor(ctx)
	a.reportOnce(ctx)
	ticker := time.NewTicker(a.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.reportOnce(ctx)
			a.notifyGrace(ctx)
		}
	}
}

func (a *Agent) signal() {
	select {
	case a.signalCh <- struct{}{}:
	default:
	}
}

func (a *Agent) reportOnce(ctx context.Context) {
	a.reportMu.Lock()
	defer a.reportMu.Unlock()

	now := time.Now()
	a.mu.Lock()
	if a.graceActive && a.input.Activity() > a.graceStartActivity {
		a.cancelRequested = true
	}
	cancel := a.cancelRequested
	a.mu.Unlock()

	rep := a.buildReport(now, cancel)
	resp, err := a.client.Checkin(ctx, rep)
	if err != nil {
		if ctx.Err() == nil {
			a.log.Warn("checkin failed", "err", err)
		}
		return
	}

	ackNow := time.Now()
	graceNow := resp.Override == protocol.OverrideGrace && resp.Deadline != nil && resp.Deadline.After(ackNow)

	a.mu.Lock()
	a.inFlightLLM = resp.InFlightLLM
	if resp.StateVersion >= a.appliedVersion {
		a.appliedVersion = resp.StateVersion
		if a.escapeRequested && resp.DesiredMode == protocol.ModeDesktop {
			a.escapeRequested = false
		}
		if !a.escapeRequested {
			a.desired = resp.DesiredMode
		}
		a.power = resp.PowerAction
		if graceNow {
			if !a.graceActive || !a.graceDeadline.Equal(*resp.Deadline) {
				a.graceActive = true
				a.graceDeadline = *resp.Deadline
				a.graceTarget = resp.GraceTarget
				a.gracePower = resp.PowerAction
				a.graceStartActivity = a.input.Activity()
				a.graceLastSecond = -1
				a.cancelRequested = false
				a.log.Info("grace period started", "target", resp.GraceTarget, "power", resp.PowerAction, "deadline", resp.Deadline.UTC().Format(time.RFC3339))
			}
		} else if a.graceActive {
			a.graceActive = false
			a.graceDeadline = time.Time{}
			a.graceTarget = ""
			a.gracePower = protocol.PowerNone
			a.graceLastSecond = -1
		}
		if rep.CancelOverride && !graceNow {
			a.cancelRequested = false
		}
	}
	a.mu.Unlock()
	a.signal()
}

func (a *Agent) buildReport(now time.Time, cancel bool) protocol.SlaveReport {
	a.mu.Lock()
	mode := a.mode
	phase := a.phase
	version := a.appliedVersion
	inFlight := a.inFlightLLM
	errText := a.lastError
	escape := a.escapeRequested
	a.mu.Unlock()

	age := a.input.Age(now).Seconds()
	inhibitors := probeInhibitors(a.cfg, mode, inFlight)
	idle := mode == protocol.ModeDesktop && phase == "" && len(inhibitors) == 0 && age >= a.cfg.IdleTimeout.Seconds()

	return protocol.SlaveReport{
		Mode:            mode,
		AppliedVersion:  version,
		LastInputAgeS:   age,
		DesktopIdle:     idle,
		Inhibitors:      inhibitors,
		WolfReady:       mode == protocol.ModeStream && tcpReady(a.cfg.WolfReadyAddr),
		StrataReady:     mode == protocol.ModeLLM && strataReady(a.cfg.StrataURL),
		Phase:           phase,
		CancelOverride:  cancel,
		EscapeRequested: escape,
		Error:           errText,
	}
}

// checkEscape returns to the desktop when a configured key (Esc by default)
// is held while streaming. The local transition starts immediately; the
// EscapeRequested flag tells the master to adopt the desktop.
func (a *Agent) checkEscape() {
	if a.cfg.EscapeHold <= 0 || len(a.cfg.EscapeKeys) == 0 {
		return
	}
	if a.input.EscapeHeld(time.Now()) < a.cfg.EscapeHold {
		return
	}
	a.mu.Lock()
	if a.escapeRequested || a.graceActive || a.mode != protocol.ModeStream || a.desired != protocol.ModeStream {
		a.mu.Unlock()
		return
	}
	a.escapeRequested = true
	a.desired = protocol.ModeDesktop
	a.mu.Unlock()
	a.input.ResetKeys()
	a.log.Info("escape gesture detected; returning to desktop", "hold", a.cfg.EscapeHold.String())
	a.signal()
}

func (a *Agent) notifyGrace(ctx context.Context) {
	a.mu.Lock()
	active := a.graceActive
	deadline := a.graceDeadline
	target := a.graceTarget
	power := a.gracePower
	last := a.graceLastSecond
	a.mu.Unlock()
	if !active || !deadline.After(time.Now()) {
		return
	}
	sec := int(math.Ceil(time.Until(deadline).Seconds()))
	if sec < 0 {
		sec = 0
	}
	if sec == last {
		return
	}
	a.mu.Lock()
	a.graceLastSecond = sec
	a.mu.Unlock()
	label := "Power change"
	switch {
	case target == protocol.ModeStream:
		label = "STREAM switch"
	case target == protocol.ModeLLM:
		label = "LLM switch"
	case power == protocol.PowerSuspend:
		label = "Suspend"
	case power == protocol.PowerPoweroff:
		label = "Power off"
	}
	a.notify(ctx, fmt.Sprintf("%s in %d s", label, sec), "Move the mouse or press a key to cancel. Manual hold lasts 30 minutes.")
}

func (a *Agent) executor(ctx context.Context) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		a.checkEscape()
		select {
		case <-ctx.Done():
			return
		case <-a.signalCh:
		case <-ticker.C:
		}
		a.step(ctx)
	}
}

func (a *Agent) step(ctx context.Context) {
	now := time.Now()
	a.mu.Lock()
	if a.graceActive && now.Before(a.graceDeadline) {
		a.mu.Unlock()
		return
	}
	mode, desired, version, power := a.mode, a.desired, a.appliedVersion, a.power
	if desired == mode {
		a.mu.Unlock()
		return
	}
	if a.failedTarget != "" && (a.failedTarget != desired || a.failedVersion != version) {
		a.failedTarget = ""
		a.failedVersion = 0
		a.lastError = ""
	}
	if a.failedTarget == desired && a.failedVersion == version {
		// Do not retry a failed command on our own; wait for the master to send
		// a new state version (or let it adopt the rolled-back mode).
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()

	var err error
	switch desired {
	case protocol.ModeDesktop:
		err = a.toDesktop(ctx, mode, version)
	case protocol.ModeStream:
		err = a.toStream(ctx, mode, version)
	case protocol.ModeLLM:
		err = a.toLLM(ctx, mode, version)
	case protocol.ModeSleep:
		err = a.toSleep(ctx, mode, version, power)
	default:
		err = fmt.Errorf("unknown desired mode %q", desired)
	}
	if err == nil {
		return
	}
	if errors.Is(err, errAborted) || errors.Is(err, context.Canceled) {
		if desired == protocol.ModeStream || desired == protocol.ModeLLM {
			a.restoreDesktop(ctx)
		}
		a.mu.Lock()
		a.phase = ""
		a.mu.Unlock()
		a.reportOnce(ctx)
		return
	}
	a.fail(ctx, desired, version, err)
}

// restoreDesktop is the best-effort rollback for a failed or aborted session
// transition: stop whatever was starting and bring the desktop back.
func (a *Agent) restoreDesktop(ctx context.Context) {
	_ = a.runCmd(ctx, a.cfg.WolfDownCmd, 90*time.Second)
	_ = a.runCmd(ctx, a.cfg.StrataStopCmd, 60*time.Second)
	_ = a.runCmd(ctx, a.cfg.DesktopStartCmd, 30*time.Second)
	a.mu.Lock()
	a.mode = protocol.ModeDesktop
	a.phase = ""
	a.power = protocol.PowerNone
	a.mu.Unlock()
}

func (a *Agent) toDesktop(ctx context.Context, from protocol.Mode, version uint64) error {
	switch from {
	case protocol.ModeStream:
		a.updatePhase(ctx, protocol.PhaseStoppingStream)
		if err := a.runCmd(ctx, a.cfg.WolfDownCmd, 90*time.Second); err != nil {
			return err
		}
	case protocol.ModeLLM:
		a.updatePhase(ctx, protocol.PhaseStoppingStrata)
		if err := a.runCmd(ctx, a.cfg.StrataStopCmd, 60*time.Second); err != nil {
			return err
		}
	case protocol.ModeSleep:
		// Resumed from suspend; the desktop session is already back.
	}
	if !a.stillWants(version, protocol.ModeDesktop) {
		return errAborted
	}
	if err := a.runCmd(ctx, a.cfg.DesktopStartCmd, 30*time.Second); err != nil {
		return err
	}
	if !a.stillWants(version, protocol.ModeDesktop) {
		return errAborted
	}
	a.setMode(ctx, protocol.ModeDesktop)
	return nil
}

func (a *Agent) toStream(ctx context.Context, from protocol.Mode, version uint64) error {
	switch from {
	case protocol.ModeDesktop, protocol.ModeSleep:
		a.updatePhase(ctx, protocol.PhaseUnloadingDesktop)
		if err := a.runCmd(ctx, a.cfg.DesktopStopCmd, 30*time.Second); err != nil {
			return err
		}
	case protocol.ModeLLM:
		a.updatePhase(ctx, protocol.PhaseStoppingStrata)
		if err := a.runCmd(ctx, a.cfg.StrataStopCmd, 60*time.Second); err != nil {
			return err
		}
	case protocol.ModeStream:
		return nil
	}
	if !a.stillWants(version, protocol.ModeStream) {
		return errAborted
	}
	a.updatePhase(ctx, protocol.PhaseStartingWolf)
	if err := a.runCmd(ctx, a.cfg.WolfUpCmd, 180*time.Second); err != nil {
		return err
	}
	if !a.stillWants(version, protocol.ModeStream) {
		return errAborted
	}
	if err := a.waitReady(ctx, version, protocol.ModeStream, "Wolf", 90*time.Second, func() bool {
		return tcpReady(a.cfg.WolfReadyAddr)
	}); err != nil {
		return err
	}
	a.setMode(ctx, protocol.ModeStream)
	return nil
}

func (a *Agent) toLLM(ctx context.Context, from protocol.Mode, version uint64) error {
	switch from {
	case protocol.ModeDesktop, protocol.ModeSleep:
		a.updatePhase(ctx, protocol.PhaseUnloadingDesktop)
		if err := a.runCmd(ctx, a.cfg.DesktopStopCmd, 30*time.Second); err != nil {
			return err
		}
	case protocol.ModeStream:
		a.updatePhase(ctx, protocol.PhaseStoppingStream)
		if err := a.runCmd(ctx, a.cfg.WolfDownCmd, 90*time.Second); err != nil {
			return err
		}
	case protocol.ModeLLM:
		return nil
	}
	if !a.stillWants(version, protocol.ModeLLM) {
		return errAborted
	}
	a.updatePhase(ctx, protocol.PhaseStartingStrata)
	if err := a.runCmd(ctx, a.cfg.StrataStartCmd, 120*time.Second); err != nil {
		return err
	}
	if !a.stillWants(version, protocol.ModeLLM) {
		return errAborted
	}
	if err := a.waitReady(ctx, version, protocol.ModeLLM, "Strata", 120*time.Second, func() bool {
		return strataReady(a.cfg.StrataURL)
	}); err != nil {
		return err
	}
	a.setMode(ctx, protocol.ModeLLM)
	return nil
}

func (a *Agent) toSleep(ctx context.Context, _ protocol.Mode, version uint64, power protocol.PowerAction) error {
	phase := protocol.PhaseSuspending
	cmd := a.cfg.SuspendCmd
	switch power {
	case protocol.PowerPoweroff:
		phase = protocol.PhasePoweroff
		cmd = a.cfg.PoweroffCmd
	case protocol.PowerReboot:
		phase = protocol.PhaseRebooting
		cmd = a.cfg.RebootCmd
	}
	a.updatePhase(ctx, phase)
	if !a.stillWants(version, protocol.ModeSleep) {
		return errAborted
	}

	// Announce SLEEP before actually suspending so the master stops expecting heartbeats.
	a.mu.Lock()
	a.mode = protocol.ModeSleep
	a.phase = ""
	a.power = protocol.PowerNone
	a.lastError = ""
	a.mu.Unlock()
	a.reportOnce(ctx)

	a.mu.Lock()
	proceed := a.desired == protocol.ModeSleep && a.appliedVersion == version
	a.mu.Unlock()
	if !proceed {
		// A newer command arrived while we announced sleep.
		a.mu.Lock()
		a.mode = protocol.ModeDesktop
		a.phase = ""
		a.mu.Unlock()
		a.reportOnce(ctx)
		return nil
	}

	if strings.TrimSpace(cmd) == "" {
		a.mu.Lock()
		a.mode = protocol.ModeDesktop
		a.phase = ""
		a.mu.Unlock()
		return fmt.Errorf("%s command is not configured", power)
	}
	a.log.Info("executing power command", "phase", phase)
	if err := a.runCmdLong(ctx, cmd); err != nil {
		a.mu.Lock()
		a.mode = protocol.ModeDesktop
		a.phase = ""
		a.mu.Unlock()
		return err
	}
	// systemctl suspend returns after resume.
	a.mu.Lock()
	a.mode = protocol.ModeDesktop
	a.phase = ""
	a.power = protocol.PowerNone
	a.mu.Unlock()
	a.reportOnce(ctx)
	return nil
}

func (a *Agent) updatePhase(ctx context.Context, phase protocol.Phase) {
	a.mu.Lock()
	a.phase = phase
	a.lastError = ""
	a.mu.Unlock()
	a.reportOnce(ctx)
}

func (a *Agent) setMode(ctx context.Context, mode protocol.Mode) {
	a.mu.Lock()
	a.mode = mode
	a.phase = ""
	a.lastError = ""
	a.failedTarget = ""
	a.failedVersion = 0
	a.mu.Unlock()
	a.reportOnce(ctx)
	a.signal()
}

func (a *Agent) fail(ctx context.Context, target protocol.Mode, version uint64, err error) {
	if target == protocol.ModeStream || target == protocol.ModeLLM {
		a.restoreDesktop(ctx)
	}
	a.mu.Lock()
	a.lastError = err.Error()
	a.phase = ""
	a.power = protocol.PowerNone
	if target == protocol.ModeStream || target == protocol.ModeLLM {
		a.mode = protocol.ModeDesktop
	}
	a.failedTarget = target
	a.failedVersion = version
	a.mu.Unlock()
	a.log.Warn("transition failed", "target", target, "err", err)
	a.reportOnce(ctx)
}

func (a *Agent) stillWants(version uint64, target protocol.Mode) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.appliedVersion == version && a.desired == target
}

func (a *Agent) waitReady(ctx context.Context, version uint64, target protocol.Mode, what string, timeout time.Duration, check func() bool) error {
	deadline := time.Now().Add(timeout)
	for {
		if check() {
			return nil
		}
		if !a.stillWants(version, target) {
			return errAborted
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s did not become ready within %s", what, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (a *Agent) runCmd(ctx context.Context, cmd string, timeout time.Duration) error {
	if strings.TrimSpace(cmd) == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := exec.CommandContext(cctx, "sh", "-c", cmd)
	out, err := c.CombinedOutput()
	if err != nil {
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("command timed out after %s: %s", timeout, cmd)
		}
		return fmt.Errorf("command failed: %v: %s", err, tail(string(out), 240))
	}
	return nil
}

func (a *Agent) runCmdLong(ctx context.Context, cmd string) error {
	if strings.TrimSpace(cmd) == "" {
		return nil
	}
	c := exec.CommandContext(ctx, "sh", "-c", cmd)
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("command failed: %v: %s", err, tail(string(out), 240))
	}
	return nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " | "))
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
