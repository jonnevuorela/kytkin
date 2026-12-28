// Package state is the deterministic control-plane state machine. It
// performs no I/O; callers supply the clock and feed in slave reports.
package state

import (
	"fmt"
	"math"
	"strings"
	"time"

	"kytkin/protocol"
)

// Config holds the transition policy. Zero values fall back to defaults.
type Config struct {
	IdleTimeout        time.Duration
	GraceDuration      time.Duration
	ManualHoldDuration time.Duration
	HeartbeatTimeout   time.Duration
	WakeTimeout        time.Duration
	AutoSleep          time.Duration
	RouteHint          string
	MaxTimeline        int
	InitialVersion     uint64
}

func (c Config) withDefaults() Config {
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = 15 * time.Minute
	}
	if c.GraceDuration <= 0 {
		c.GraceDuration = 5 * time.Second
	}
	if c.ManualHoldDuration <= 0 {
		c.ManualHoldDuration = 30 * time.Minute
	}
	if c.HeartbeatTimeout <= 0 {
		c.HeartbeatTimeout = 20 * time.Second
	}
	if c.WakeTimeout <= 0 {
		c.WakeTimeout = 2 * time.Minute
	}
	if c.MaxTimeline <= 0 {
		c.MaxTimeline = 100
	}
	return c
}

// ConflictError is returned when a request cannot be executed safely.
type ConflictError struct {
	Code    string
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

// Outcome tells the caller whether it should send a Wake-on-LAN packet.
type Outcome struct {
	Wake bool
}

// Machine is not safe for concurrent use. The server serialises access.
type Machine struct {
	cfg Config
	now func() time.Time

	presence  protocol.Presence
	desired   protocol.Mode
	version   uint64
	lastSeen  time.Time
	report    protocol.SlaveReport
	haveRep   bool
	phase     protocol.Phase
	lastError string

	graceDeadline time.Time
	graceTarget   protocol.Mode
	gracePower    protocol.PowerAction
	gracePrevMode protocol.Mode
	graceTotal    time.Duration

	manualHoldUntil time.Time
	wakingSince     time.Time
	idleSince       time.Time

	pendingPower protocol.PowerAction
	inFlightLLM  int

	timeline       []protocol.TimelineEntry
	nextTimelineID uint64
}

// New creates a machine in the OFFLINE state, waiting for the first check-in.
func New(cfg Config, clock func() time.Time) *Machine {
	if clock == nil {
		clock = time.Now
	}
	return &Machine{
		cfg:      cfg.withDefaults(),
		now:      clock,
		presence: protocol.PresenceOffline,
		desired:  protocol.ModeDesktop,
		version:  cfg.InitialVersion,
		timeline: make([]protocol.TimelineEntry, 0, 16),
	}
}

// SetInFlightLLM updates the number of proxied LLM requests in flight.
func (m *Machine) SetInFlightLLM(n int) {
	if n < 0 {
		n = 0
	}
	m.inFlightLLM = n
}

// InFlightLLM returns the current number of proxied LLM requests.
func (m *Machine) InFlightLLM() int { return m.inFlightLLM }

// NoteError records an externally detected error (for example a failed
// Wake-on-LAN send) without changing the command state.
func (m *Machine) NoteError(msg string, now time.Time) {
	m.lastError = msg
	m.log("error", msg, now)
}

// Note appends an informational entry to the timeline.
func (m *Machine) Note(kind, msg string, now time.Time) {
	m.log(kind, msg, now)
}

// Timeline returns a copy of the event log, oldest first.
func (m *Machine) Timeline() []protocol.TimelineEntry {
	out := make([]protocol.TimelineEntry, len(m.timeline))
	copy(out, m.timeline)
	return out
}

// Status returns a snapshot of the machine.
func (m *Machine) Status(now time.Time) protocol.Status {
	s := protocol.Status{
		Presence:     m.presence,
		DesiredMode:  m.desired,
		StateVersion: m.version,
		Inhibitors:   []protocol.Inhibitor{},
		InFlightLLM:  m.inFlightLLM,
		LastError:    m.lastError,
		Phase:        m.phase,
		RouteHint:    m.cfg.RouteHint,
		WolfReady:    m.report.WolfReady,
		StrataReady:  m.report.StrataReady,
	}
	if !m.lastSeen.IsZero() {
		t := m.lastSeen
		s.LastSeen = &t
	}
	if m.haveRep {
		age := m.report.LastInputAgeS
		s.LastInputAgeS = &age
		s.Inhibitors = append(s.Inhibitors, m.report.Inhibitors...)
	}
	if m.presence == protocol.PresenceGraceCountdown {
		rem := m.graceDeadline.Sub(now).Seconds()
		if rem < 0 {
			rem = 0
		}
		total := m.graceTotal.Seconds()
		deadline := m.graceDeadline
		s.GraceRemainingS = &rem
		s.GraceTotalS = &total
		s.GraceDeadline = &deadline
		s.GraceTarget = m.graceTarget
		if m.gracePower != "" {
			s.PendingPower = m.gracePower
		}
	} else if m.desired == protocol.ModeSleep && m.pendingPower != "" {
		s.PendingPower = m.pendingPower
	}
	if !m.manualHoldUntil.IsZero() && now.Before(m.manualHoldUntil) {
		t := m.manualHoldUntil
		s.ManualHoldUntil = &t
	}
	return s
}

// HandleCheckin ingests a slave report and returns the next command.
func (m *Machine) HandleCheckin(rep protocol.SlaveReport, now time.Time) protocol.CheckinResponse {
	m.expire(now)

	if rep.Inhibitors == nil {
		rep.Inhibitors = []protocol.Inhibitor{}
	}
	m.lastSeen = now
	m.report = rep
	m.haveRep = true

	if rep.Error != "" && rep.Error != m.lastError {
		m.lastError = rep.Error
		m.log("error", rep.Error, now)
	} else if rep.Error == "" {
		m.lastError = ""
	}

	if rep.CancelOverride && m.presence == protocol.PresenceGraceCountdown {
		m.cancelGraceToHold(now, "override cancelled on the machine")
	}

	// A local escape gesture while streaming asks the control plane to abandon
	// the stream and bring the desktop back. The slave already starts its
	// local transition; the master adopts the desktop as soon as it reports it.
	if rep.EscapeRequested {
		switch m.presence {
		case protocol.PresenceStream, protocol.PresenceLLM, protocol.PresenceWaking, protocol.PresenceGraceCountdown:
			_, _ = m.returnToDesktop(protocol.OverrideNone, "escape gesture on machine", now)
		}
	}

	m.reconcile(now)
	return m.response(now)
}

// RequestMode asks the machine to enter STREAM or LLM.
func (m *Machine) RequestMode(mode protocol.Mode, override protocol.Override, reason string, now time.Time) (Outcome, error) {
	if mode != protocol.ModeStream && mode != protocol.ModeLLM && mode != protocol.ModeDesktop {
		return Outcome{}, &ConflictError{Code: "invalid_request", Message: "mode must be DESKTOP, STREAM or LLM"}
	}
	if err := validOverride(override); err != nil {
		return Outcome{}, err
	}

	m.expire(now)

	if mode == protocol.ModeDesktop {
		return m.returnToDesktop(override, reason, now)
	}

	if m.desired == mode && (m.presence == protocol.PresenceWaking || m.presence == presenceFor(mode)) {
		return Outcome{}, nil
	}

	switch m.presence {
	case protocol.PresenceDesktopActive:
		switch override {
		case protocol.OverrideNone:
			return Outcome{}, m.desktopConflict(now)
		case protocol.OverrideGrace:
			m.startGraceMode(mode, reason, now)
			return Outcome{}, nil
		default:
			m.switchNow(mode, override, reason, now)
			return Outcome{}, nil
		}
	case protocol.PresenceDesktopIdle:
		switch override {
		case protocol.OverrideGrace:
			m.startGraceMode(mode, reason, now)
		default:
			m.switchNow(mode, override, reason, now)
		}
		return Outcome{}, nil
	case protocol.PresenceGraceCountdown:
		if override == protocol.OverrideHard {
			m.clearGrace()
			m.switchNow(mode, override, reason, now)
			return Outcome{}, nil
		}
		return Outcome{}, &ConflictError{Code: "grace_active", Message: "A grace countdown is already running"}
	case protocol.PresenceManualHold:
		if override == protocol.OverrideHard {
			m.switchNow(mode, override, reason, now)
			return Outcome{}, nil
		}
		until := m.manualHoldUntil.Format(time.RFC3339)
		return Outcome{}, &ConflictError{Code: "manual_hold", Message: "Manual hold is active until " + until}
	case protocol.PresenceSleep, protocol.PresenceOffline, protocol.PresenceError:
		m.wakeFor(mode, override, reason, now)
		return Outcome{Wake: true}, nil
	case protocol.PresenceWaking:
		m.desired = mode
		m.pendingPower = protocol.PowerNone
		m.phase = ""
		m.bump()
		m.log("command", commandText(mode, override, reason), now)
		return Outcome{}, nil
	default: // STREAM or LLM: switching between awake owners
		m.switchNow(mode, override, reason, now)
		return Outcome{}, nil
	}
}

// returnToDesktop brings the machine back to its local desktop. It cancels a
// running grace countdown without activating a manual hold, because returning
// to the desktop is already the safe state.
func (m *Machine) returnToDesktop(override protocol.Override, reason string, now time.Time) (Outcome, error) {
	switch m.presence {
	case protocol.PresenceDesktopActive, protocol.PresenceDesktopIdle, protocol.PresenceManualHold:
		return Outcome{}, nil
	case protocol.PresenceGraceCountdown:
		m.clearGrace()
		m.manualHoldUntil = time.Time{}
		m.pendingPower = protocol.PowerNone
		m.lastError = ""
		m.desired = protocol.ModeDesktop
		m.phase = ""
		m.bump()
		m.log("command", "Return to desktop requested", now)
		m.applyPresence(protocol.PresenceWaking, now)
		if m.haveRep {
			m.reconcile(now)
		}
		return Outcome{}, nil
	case protocol.PresenceWaking:
		if m.desired == protocol.ModeDesktop {
			return Outcome{}, nil
		}
		m.desired = protocol.ModeDesktop
		m.pendingPower = protocol.PowerNone
		m.phase = ""
		m.bump()
		m.log("command", "Return to desktop requested", now)
		if m.haveRep {
			m.reconcile(now)
		}
		return Outcome{}, nil
	case protocol.PresenceStream, protocol.PresenceLLM:
		m.switchNow(protocol.ModeDesktop, override, nonEmpty(reason, "return to desktop"), now)
		return Outcome{}, nil
	case protocol.PresenceSleep, protocol.PresenceOffline, protocol.PresenceError:
		m.wakeFor(protocol.ModeDesktop, override, nonEmpty(reason, "start desktop"), now)
		return Outcome{Wake: true}, nil
	}
	return Outcome{}, nil
}

// RequestPower asks the machine to suspend or power off.
func (m *Machine) RequestPower(action protocol.PowerAction, override protocol.Override, reason string, now time.Time) (Outcome, error) {
	if action != protocol.PowerSuspend && action != protocol.PowerPoweroff && action != protocol.PowerReboot {
		return Outcome{}, &ConflictError{Code: "invalid_request", Message: "action must be suspend, poweroff or reboot"}
	}
	if err := validOverride(override); err != nil {
		return Outcome{}, err
	}

	m.expire(now)

	switch m.presence {
	case protocol.PresenceSleep:
		return Outcome{}, nil
	case protocol.PresenceOffline:
		return Outcome{}, &ConflictError{Code: "offline", Message: "Slave is offline"}
	case protocol.PresenceError:
		msg := "Slave is in an error state"
		if m.lastError != "" {
			msg += ": " + m.lastError
		}
		return Outcome{}, &ConflictError{Code: "slave_error", Message: msg}
	case protocol.PresenceDesktopActive:
		switch override {
		case protocol.OverrideNone:
			return Outcome{}, m.desktopConflict(now)
		case protocol.OverrideGrace:
			m.startGracePower(action, reason, now)
			return Outcome{}, nil
		default:
			m.powerNow(action, override, reason, now)
			return Outcome{}, nil
		}
	case protocol.PresenceDesktopIdle:
		switch override {
		case protocol.OverrideGrace:
			m.startGracePower(action, reason, now)
		default:
			m.powerNow(action, override, reason, now)
		}
		return Outcome{}, nil
	case protocol.PresenceGraceCountdown:
		if override == protocol.OverrideHard {
			m.clearGrace()
			m.powerNow(action, override, reason, now)
			return Outcome{}, nil
		}
		return Outcome{}, &ConflictError{Code: "grace_active", Message: "A grace countdown is already running"}
	case protocol.PresenceManualHold:
		if override == protocol.OverrideHard {
			m.powerNow(action, override, reason, now)
			return Outcome{}, nil
		}
		until := m.manualHoldUntil.Format(time.RFC3339)
		return Outcome{}, &ConflictError{Code: "manual_hold", Message: "Manual hold is active until " + until}
	case protocol.PresenceStream, protocol.PresenceLLM:
		if override == protocol.OverrideNone {
			return Outcome{}, &ConflictError{Code: "session_active", Message: "An active session is using the machine"}
		}
		if override == protocol.OverrideGrace {
			m.startGracePower(action, reason, now)
			return Outcome{}, nil
		}
		m.powerNow(action, override, reason, now)
		return Outcome{}, nil
	case protocol.PresenceWaking:
		switch override {
		case protocol.OverrideHard:
			m.powerNow(action, override, reason, now)
			return Outcome{}, nil
		case protocol.OverrideGrace:
			m.startGracePower(action, reason, now)
			return Outcome{}, nil
		default:
			return Outcome{}, &ConflictError{Code: "transition_active", Message: "A transition is already in progress"}
		}
	}
	return Outcome{}, &ConflictError{Code: "invalid_state", Message: "Cannot handle power request in the current state"}
}

// CancelOverride cancels a running grace countdown and holds automation.
func (m *Machine) CancelOverride(now time.Time) (Outcome, error) {
	m.expire(now)
	if m.presence != protocol.PresenceGraceCountdown {
		return Outcome{}, &ConflictError{Code: "no_grace", Message: "No grace countdown is active"}
	}
	m.cancelGraceToHold(now, "override cancelled from client")
	return Outcome{}, nil
}

// Tick performs time-based transitions. The server calls it periodically.
func (m *Machine) Tick(now time.Time) {
	m.expire(now)

	if m.presence == protocol.PresenceWaking && !m.wakingSince.IsZero() && now.Sub(m.wakingSince) > m.cfg.WakeTimeout {
		m.lastError = "slave did not become ready after wake"
		m.phase = ""
		m.log("error", m.lastError, now)
		m.applyPresence(protocol.PresenceError, now)
		return
	}

	switch m.presence {
	case protocol.PresenceOffline, protocol.PresenceSleep, protocol.PresenceError, protocol.PresenceWaking:
		return
	}
	if m.lastSeen.IsZero() || now.Sub(m.lastSeen) > m.cfg.HeartbeatTimeout {
		if m.presence == protocol.PresenceGraceCountdown {
			m.restoreAfterGraceCancel("grace cancelled: slave heartbeat expired", now)
		}
		m.lastError = "slave heartbeat expired"
		m.log("error", m.lastError, now)
		m.applyPresence(protocol.PresenceOffline, now)
	}
}

func (m *Machine) expire(now time.Time) {
	if m.presence == protocol.PresenceGraceCountdown && !m.graceDeadline.IsZero() && !now.Before(m.graceDeadline) {
		m.commitGrace(now)
	}
	if m.presence == protocol.PresenceManualHold && !m.manualHoldUntil.IsZero() && !now.Before(m.manualHoldUntil) {
		m.manualHoldUntil = time.Time{}
		if m.haveRep {
			m.reconcile(now)
		}
	}
	if m.presence == protocol.PresenceDesktopIdle && m.desired == protocol.ModeDesktop &&
		m.cfg.AutoSleep > 0 && !m.idleSince.IsZero() && now.Sub(m.idleSince) >= m.cfg.AutoSleep {
		m.pendingPower = protocol.PowerSuspend
		m.desired = protocol.ModeSleep
		m.phase = protocol.PhaseSuspending
		m.bump()
		m.log("command", "Auto-suspend: desktop idle", now)
		m.applyPresence(protocol.PresenceWaking, now)
	}
}

func (m *Machine) reconcile(now time.Time) {
	if !m.haveRep {
		return
	}
	if m.presence == protocol.PresenceGraceCountdown && now.Before(m.graceDeadline) {
		return
	}
	if m.presence == protocol.PresenceManualHold && now.Before(m.manualHoldUntil) {
		return
	}

	rep := m.report
	wokeFromPower := m.presence == protocol.PresenceSleep || m.presence == protocol.PresenceOffline ||
		m.presence == protocol.PresenceError ||
		(m.presence == protocol.PresenceWaking && rep.Phase == "" && rep.AppliedVersion >= m.version)
	if m.desired == protocol.ModeSleep && m.pendingPower != "" && rep.Mode != protocol.ModeSleep && wokeFromPower {
		// The machine woke up locally (or finished rebooting) after the slave had
		// reported SLEEP. The heartbeat expires while the host is suspended or
		// rebooting, so adopt the reported mode from OFFLINE as well.
		m.desired = rep.Mode
		m.pendingPower = protocol.PowerNone
		m.phase = ""
		m.bump()
		m.log("state", "Machine woke locally; adopting "+string(rep.Mode), now)
	}
	if rep.Error != "" && rep.AppliedVersion >= m.version && rep.Mode != m.desired {
		// The slave failed to reach the requested target and rolled back to a
		// usable mode. Adopt that mode so it does not retry the broken command.
		m.desired = rep.Mode
		m.pendingPower = protocol.PowerNone
		m.phase = ""
		m.bump()
		m.log("state", "Transition failed; machine is back in "+string(rep.Mode), now)
	}
	switch rep.Mode {
	case protocol.ModeSleep:
		if m.desired == protocol.ModeSleep {
			m.phase = ""
			m.applyPresence(protocol.PresenceSleep, now)
			return
		}
		m.waking(now, rep.Phase, protocol.PhaseHostBooting)
	case protocol.ModeDesktop:
		switch m.desired {
		case protocol.ModeDesktop:
			m.phase = ""
			p := protocol.PresenceDesktopActive
			if rep.DesktopIdle && len(rep.Inhibitors) == 0 {
				p = protocol.PresenceDesktopIdle
			}
			m.applyPresence(p, now)
		case protocol.ModeStream:
			m.waking(now, rep.Phase, protocol.PhaseUnloadingDesktop)
		case protocol.ModeLLM:
			m.waking(now, rep.Phase, protocol.PhaseUnloadingDesktop)
		case protocol.ModeSleep:
			fallback := protocol.PhaseSuspending
			if m.pendingPower == protocol.PowerPoweroff {
				fallback = protocol.PhasePoweroff
			}
			m.waking(now, rep.Phase, fallback)
		}
	case protocol.ModeStream:
		switch m.desired {
		case protocol.ModeStream:
			if rep.WolfReady {
				m.phase = ""
				m.applyPresence(protocol.PresenceStream, now)
			} else {
				m.waking(now, rep.Phase, protocol.PhaseStartingWolf)
			}
		case protocol.ModeLLM:
			m.waking(now, rep.Phase, protocol.PhaseStoppingStream)
		case protocol.ModeDesktop, protocol.ModeSleep:
			m.waking(now, rep.Phase, protocol.PhaseStoppingStream)
		}
	case protocol.ModeLLM:
		switch m.desired {
		case protocol.ModeLLM:
			if rep.StrataReady {
				m.phase = ""
				m.applyPresence(protocol.PresenceLLM, now)
			} else {
				m.waking(now, rep.Phase, protocol.PhaseStartingStrata)
			}
		case protocol.ModeStream:
			m.waking(now, rep.Phase, protocol.PhaseStoppingStrata)
		case protocol.ModeDesktop, protocol.ModeSleep:
			m.waking(now, rep.Phase, protocol.PhaseStoppingStrata)
		}
	}
}

func (m *Machine) waking(now time.Time, reported, fallback protocol.Phase) {
	m.applyPresence(protocol.PresenceWaking, now)
	if reported != "" {
		m.phase = reported
	} else if m.phase == "" {
		m.phase = fallback
	}
}

func (m *Machine) wakeFor(target protocol.Mode, override protocol.Override, reason string, now time.Time) {
	m.clearGrace()
	m.manualHoldUntil = time.Time{}
	m.pendingPower = protocol.PowerNone
	m.lastError = ""
	m.desired = target
	m.phase = protocol.PhaseWolSent
	m.bump()
	m.log("command", commandText(target, override, reason), now)
	m.applyPresence(protocol.PresenceWaking, now)
}

func (m *Machine) switchNow(target protocol.Mode, override protocol.Override, reason string, now time.Time) {
	m.clearGrace()
	m.manualHoldUntil = time.Time{}
	m.pendingPower = protocol.PowerNone
	m.lastError = ""
	m.desired = target
	m.phase = phaseForMode(target)
	m.bump()
	m.log("command", commandText(target, override, reason), now)
	m.applyPresence(protocol.PresenceWaking, now)
}

func (m *Machine) powerNow(action protocol.PowerAction, override protocol.Override, reason string, now time.Time) {
	m.clearGrace()
	m.manualHoldUntil = time.Time{}
	m.lastError = ""
	m.desired = protocol.ModeSleep
	m.pendingPower = action
	m.phase = phaseForPower(action)
	m.bump()
	text := fmt.Sprintf("Power %s requested (%s)", action, override)
	if reason != "" {
		text += ": " + reason
	}
	m.log("command", text, now)
	m.applyPresence(protocol.PresenceWaking, now)
}

func (m *Machine) startGraceMode(target protocol.Mode, reason string, now time.Time) {
	m.graceDeadline = now.Add(m.cfg.GraceDuration)
	m.graceTarget = target
	m.gracePower = ""
	m.gracePrevMode = m.desired
	m.graceTotal = m.cfg.GraceDuration
	m.pendingPower = protocol.PowerNone
	m.bump()
	m.phase = ""
	m.log("command", fmt.Sprintf("Grace period started for %s: %s", target, nonEmpty(reason, "no reason")), now)
	m.applyPresence(protocol.PresenceGraceCountdown, now)
}

func (m *Machine) startGracePower(action protocol.PowerAction, reason string, now time.Time) {
	m.graceDeadline = now.Add(m.cfg.GraceDuration)
	m.graceTarget = ""
	m.gracePower = action
	m.gracePrevMode = m.desired
	m.graceTotal = m.cfg.GraceDuration
	m.pendingPower = protocol.PowerNone
	m.bump()
	m.phase = ""
	m.log("command", fmt.Sprintf("Grace period started for %s: %s", action, nonEmpty(reason, "no reason")), now)
	m.applyPresence(protocol.PresenceGraceCountdown, now)
}

func (m *Machine) commitGrace(now time.Time) {
	target := m.graceTarget
	power := m.gracePower
	m.clearGrace()
	if power != "" {
		m.desired = protocol.ModeSleep
		m.pendingPower = power
		m.phase = phaseForPower(power)
		m.bump()
		m.log("state", "Grace period elapsed: "+string(power), now)
		m.applyPresence(protocol.PresenceWaking, now)
	} else {
		m.desired = target
		m.phase = phaseForMode(target)
		m.bump()
		m.log("state", "Grace period elapsed: switching to "+string(target), now)
		m.applyPresence(protocol.PresenceWaking, now)
	}
	if m.haveRep {
		m.reconcile(now)
	}
}

func (m *Machine) cancelGraceToHold(now time.Time, why string) {
	prev := m.gracePrevMode
	m.clearGrace()
	m.manualHoldUntil = now.Add(m.cfg.ManualHoldDuration)
	m.desired = prev
	m.phase = ""
	m.bump()
	m.log("command", fmt.Sprintf("Manual hold activated (%s)", why), now)
	m.applyPresence(protocol.PresenceManualHold, now)
}

func (m *Machine) restoreAfterGraceCancel(why string, now time.Time) {
	prev := m.gracePrevMode
	m.clearGrace()
	m.desired = prev
	m.pendingPower = protocol.PowerNone
	m.phase = ""
	m.bump()
	m.log("state", why, now)
}

func (m *Machine) clearGrace() {
	m.graceDeadline = time.Time{}
	m.graceTarget = ""
	m.gracePower = ""
	m.gracePrevMode = ""
	m.graceTotal = 0
}

func (m *Machine) response(now time.Time) protocol.CheckinResponse {
	resp := protocol.CheckinResponse{
		DesiredMode:  m.desired,
		Override:     protocol.OverrideNone,
		StateVersion: m.version,
		PowerAction:  protocol.PowerNone,
		InFlightLLM:  m.inFlightLLM,
	}
	if m.presence == protocol.PresenceGraceCountdown && now.Before(m.graceDeadline) {
		resp.Override = protocol.OverrideGrace
		deadline := m.graceDeadline
		resp.Deadline = &deadline
		resp.GraceTarget = m.graceTarget
		if m.gracePower != "" {
			resp.PowerAction = m.gracePower
		} else {
			resp.PowerAction = protocol.PowerNone
		}
		return resp
	}
	if m.desired == protocol.ModeSleep && m.pendingPower != "" {
		resp.PowerAction = m.pendingPower
	}
	return resp
}

func (m *Machine) desktopConflict(now time.Time) error {
	parts := []string{"Desktop active"}
	if m.haveRep {
		secs := int(math.Round(m.report.LastInputAgeS))
		if secs < 0 {
			secs = 0
		}
		parts = append(parts, fmt.Sprintf("input %d s ago", secs))
		for _, inh := range m.report.Inhibitors {
			if inh.Detail != "" {
				parts = append(parts, inh.Detail)
			} else if inh.Kind != "" {
				parts = append(parts, inh.Kind)
			}
		}
	}
	return &ConflictError{Code: "desktop_active", Message: strings.Join(parts, " · ")}
}

func (m *Machine) applyPresence(p protocol.Presence, now time.Time) {
	if m.presence == p {
		return
	}
	m.presence = p
	if p == protocol.PresenceWaking {
		if m.wakingSince.IsZero() {
			m.wakingSince = now
		}
	} else {
		m.wakingSince = time.Time{}
	}
	if p == protocol.PresenceDesktopIdle {
		if m.idleSince.IsZero() {
			m.idleSince = now
		}
	} else {
		m.idleSince = time.Time{}
	}
	m.log("state", "Presence "+string(p), now)
}

func (m *Machine) bump() { m.version++ }

func (m *Machine) log(kind, msg string, now time.Time) {
	m.nextTimelineID++
	m.timeline = append(m.timeline, protocol.TimelineEntry{
		ID:       m.nextTimelineID,
		Time:     now,
		Kind:     kind,
		Presence: m.presence,
		Message:  msg,
	})
	if len(m.timeline) > m.cfg.MaxTimeline {
		m.timeline = m.timeline[len(m.timeline)-m.cfg.MaxTimeline:]
	}
}

func validOverride(o protocol.Override) error {
	switch o {
	case protocol.OverrideNone, protocol.OverrideGrace, protocol.OverrideHard:
		return nil
	}
	return &ConflictError{Code: "invalid_request", Message: "override must be none, grace or hard"}
}

func commandText(mode protocol.Mode, override protocol.Override, reason string) string {
	text := fmt.Sprintf("Mode %s requested (%s)", mode, override)
	if reason != "" {
		text += ": " + reason
	}
	return text
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func presenceFor(mode protocol.Mode) protocol.Presence {
	switch mode {
	case protocol.ModeStream:
		return protocol.PresenceStream
	case protocol.ModeLLM:
		return protocol.PresenceLLM
	case protocol.ModeSleep:
		return protocol.PresenceSleep
	}
	return protocol.PresenceDesktopActive
}

func phaseForMode(mode protocol.Mode) protocol.Phase {
	switch mode {
	case protocol.ModeStream:
		return protocol.PhaseStartingWolf
	case protocol.ModeLLM:
		return protocol.PhaseStartingStrata
	case protocol.ModeSleep:
		return protocol.PhaseSuspending
	}
	return ""
}

func phaseForPower(action protocol.PowerAction) protocol.Phase {
	switch action {
	case protocol.PowerPoweroff:
		return protocol.PhasePoweroff
	case protocol.PowerReboot:
		return protocol.PhaseRebooting
	default:
		return protocol.PhaseSuspending
	}
}
