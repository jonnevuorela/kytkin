package state

import (
	"errors"
	"strings"
	"testing"
	"time"

	"kytkin/protocol"
)

const (
	testGrace   = 25 * time.Second
	testHold    = 30 * time.Minute
	testIdle    = 15 * time.Minute
	testBeat    = 20 * time.Second
	testWakeMax = 2 * time.Minute
)

type fixture struct {
	t   *testing.T
	m   *Machine
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, now: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)}
	f.m = New(Config{
		IdleTimeout:        testIdle,
		GraceDuration:      testGrace,
		ManualHoldDuration: testHold,
		HeartbeatTimeout:   testBeat,
		WakeTimeout:        testWakeMax,
	}, func() time.Time { return f.now })
	return f
}

func (f *fixture) advance(d time.Duration) { f.now = f.now.Add(d) }

func (f *fixture) checkin(rep protocol.SlaveReport) protocol.CheckinResponse {
	f.t.Helper()
	return f.m.HandleCheckin(rep, f.now)
}

func activeReport(age float64, inhibitors ...protocol.Inhibitor) protocol.SlaveReport {
	return protocol.SlaveReport{
		Mode:          protocol.ModeDesktop,
		LastInputAgeS: age,
		DesktopIdle:   false,
		Inhibitors:    inhibitors,
	}
}

func idleReport(age float64) protocol.SlaveReport {
	return protocol.SlaveReport{
		Mode:          protocol.ModeDesktop,
		LastInputAgeS: age,
		DesktopIdle:   true,
	}
}

func streamReport(ready bool, phase protocol.Phase) protocol.SlaveReport {
	return protocol.SlaveReport{Mode: protocol.ModeStream, WolfReady: ready, Phase: phase, DesktopIdle: false}
}

func llmReport(ready bool, phase protocol.Phase) protocol.SlaveReport {
	return protocol.SlaveReport{Mode: protocol.ModeLLM, StrataReady: ready, Phase: phase, DesktopIdle: false}
}

func requireConflict(t *testing.T, err error, code string) *ConflictError {
	t.Helper()
	var ce *ConflictError
	if !errors.As(err, &ce) {
		t.Fatalf("expected ConflictError, got %v", err)
	}
	if ce.Code != code {
		t.Fatalf("conflict code = %q, want %q (%s)", ce.Code, code, ce.Message)
	}
	return ce
}

func TestDesktopClassification(t *testing.T) {
	f := newFixture(t)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceOffline {
		t.Fatalf("initial presence = %s", s.Presence)
	}

	resp := f.checkin(activeReport(5))
	if resp.DesiredMode != protocol.ModeDesktop || resp.StateVersion != 0 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive {
		t.Fatalf("presence = %s, want DESKTOP_ACTIVE", s.Presence)
	}

	f.checkin(idleReport(1200))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopIdle {
		t.Fatalf("presence = %s, want DESKTOP_IDLE", s.Presence)
	}

	f.checkin(activeReport(3, protocol.Inhibitor{Kind: "game", Detail: "Steam running"}))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive {
		t.Fatalf("presence = %s, want DESKTOP_ACTIVE", s.Presence)
	}
	if len(f.m.Status(f.now).Inhibitors) != 1 {
		t.Fatalf("inhibitors not exposed in status")
	}

	// The slave flags idle, but an active inhibitor overrides it.
	f.checkin(protocol.SlaveReport{
		Mode:          protocol.ModeDesktop,
		LastInputAgeS: 3600,
		DesktopIdle:   true,
		Inhibitors:    []protocol.Inhibitor{{Kind: "audio", Detail: "PipeWire stream"}},
	})
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive {
		t.Fatalf("presence = %s, want DESKTOP_ACTIVE with inhibitor", s.Presence)
	}
}

func TestModeRequestFromActiveConflicts(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(42, protocol.Inhibitor{Kind: "game", Detail: "Steam running"}))

	_, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "test", f.now)
	ce := requireConflict(t, err, "desktop_active")
	if ce.Message != "Desktop active · input 42 s ago · Steam running" {
		t.Fatalf("message = %q", ce.Message)
	}
	s := f.m.Status(f.now)
	if s.StateVersion != 0 || s.DesiredMode != protocol.ModeDesktop || s.Presence != protocol.PresenceDesktopActive {
		t.Fatalf("conflict changed state: %+v", s)
	}
}

func TestModeRequestFromIdleSwitches(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))

	out, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "play", f.now)
	if err != nil {
		t.Fatal(err)
	}
	if out.Wake {
		t.Fatal("idle desktop should not need a wake packet")
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeStream || s.StateVersion != 1 {
		t.Fatalf("status = %+v", s)
	}
	if s.Phase != protocol.PhaseStartingWolf {
		t.Fatalf("phase = %q", s.Phase)
	}

	// A check-in from the still-running desktop keeps WAKING and adopts the slave phase.
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseUnloadingDesktop})
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.Phase != protocol.PhaseUnloadingDesktop || s.StateVersion != 1 {
		t.Fatalf("status = %+v", s)
	}

	// Stream is not ready yet.
	f.checkin(streamReport(false, protocol.PhaseStartingWolf))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.Phase != protocol.PhaseStartingWolf {
		t.Fatalf("status = %+v", s)
	}

	// Ready stream completes the transition without bumping the command version.
	f.checkin(streamReport(true, ""))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceStream || s.DesiredMode != protocol.ModeStream || s.StateVersion != 1 || s.Phase != "" {
		t.Fatalf("status = %+v", s)
	}
}

func TestEscapeGestureReturnsToDesktop(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(streamReport(true, ""))
	before := f.m.Status(f.now)
	if before.Presence != protocol.PresenceStream {
		t.Fatalf("presence = %s", before.Presence)
	}

	// The slave reports the escape gesture while it is still stopping Wolf.
	resp := f.checkin(protocol.SlaveReport{
		Mode:            protocol.ModeStream,
		WolfReady:       true,
		Phase:           protocol.PhaseStoppingStream,
		EscapeRequested: true,
	})
	if resp.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("desired = %s, want DESKTOP", resp.DesiredMode)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeDesktop || s.StateVersion != before.StateVersion+1 {
		t.Fatalf("status = %+v", s)
	}
	found := false
	for _, e := range f.m.Timeline() {
		if strings.Contains(e.Message, "escape gesture on machine") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("timeline does not mention the escape gesture")
	}

	f.checkin(activeReport(1))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("status after desktop returns = %+v", s)
	}

	// Repeating the flag on the desktop must not change anything or wake the machine.
	version := f.m.Status(f.now).StateVersion
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, EscapeRequested: true})
	if s := f.m.Status(f.now); s.StateVersion != version || s.Presence != protocol.PresenceDesktopActive {
		t.Fatalf("repeated escape changed state: %+v", s)
	}
}

func TestReturnToDesktopFromStream(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(streamReport(true, ""))
	before := f.m.Status(f.now)
	if before.Presence != protocol.PresenceStream {
		t.Fatalf("presence = %s", before.Presence)
	}

	out, err := f.m.RequestMode(protocol.ModeDesktop, protocol.OverrideNone, "", f.now)
	if err != nil || out.Wake {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeDesktop || s.StateVersion != before.StateVersion+1 {
		t.Fatalf("status = %+v", s)
	}
	f.checkin(streamReport(true, protocol.PhaseStoppingStream))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.Phase != protocol.PhaseStoppingStream {
		t.Fatalf("status = %+v", s)
	}
	f.checkin(activeReport(1))
	s = f.m.Status(f.now)
	if s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("status = %+v", s)
	}

	// Already on the desktop: no-op.
	version := s.StateVersion
	if out, err := f.m.RequestMode(protocol.ModeDesktop, protocol.OverrideNone, "", f.now); err != nil || out.Wake {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if s := f.m.Status(f.now); s.StateVersion != version || len(f.m.Timeline()) == 0 {
		t.Fatalf("desktop no-op changed state: %+v", s)
	}
}

func TestReturnToDesktopFromLLM(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestMode(protocol.ModeLLM, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(llmReport(true, ""))
	if _, err := f.m.RequestMode(protocol.ModeDesktop, protocol.OverrideNone, "done", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(llmReport(true, protocol.PhaseStoppingStrata))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.Phase != protocol.PhaseStoppingStrata {
		t.Fatalf("status = %+v", s)
	}
	f.checkin(activeReport(2))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive {
		t.Fatalf("status = %+v", s)
	}
}

func TestReturnToDesktopCancelsGraceWithoutHold(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideGrace, "play", f.now); err != nil {
		t.Fatal(err)
	}
	version := f.m.Status(f.now).StateVersion
	if _, err := f.m.RequestMode(protocol.ModeDesktop, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("status = %+v", s)
	}
	if s.GraceRemainingS != nil || s.ManualHoldUntil != nil || s.StateVersion != version+1 {
		t.Fatalf("status after cancel = %+v", s)
	}
	// The cancelled countdown must not fire later.
	f.checkin(activeReport(35))
	f.advance(testGrace)
	f.checkin(activeReport(60))
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("grace fired after cancel: %+v", s)
	}
}

func TestReturnToDesktopFromSleepWakes(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestPower(protocol.PowerSuspend, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseSuspending})
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceSleep {
		t.Fatalf("presence = %s", s.Presence)
	}
	out, err := f.m.RequestMode(protocol.ModeDesktop, protocol.OverrideNone, "", f.now)
	if err != nil || !out.Wake {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeDesktop || s.Phase != protocol.PhaseWolSent {
		t.Fatalf("status = %+v", s)
	}
	f.checkin(activeReport(1))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive {
		t.Fatalf("status = %+v", s)
	}
}

func TestNoopWhenAlreadyInTarget(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(streamReport(true, ""))
	before := f.m.Status(f.now)

	out, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "", f.now)
	if err != nil || out.Wake {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	after := f.m.Status(f.now)
	if after.StateVersion != before.StateVersion || after.Presence != before.Presence {
		t.Fatalf("noop changed state: %+v -> %+v", before, after)
	}

	// Switching between awake owners needs no wake and no grace.
	if _, err := f.m.RequestMode(protocol.ModeLLM, protocol.OverrideNone, "ask", f.now); err != nil {
		t.Fatal(err)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeLLM || s.StateVersion != before.StateVersion+1 {
		t.Fatalf("status = %+v", s)
	}
	f.checkin(llmReport(true, ""))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceLLM {
		t.Fatalf("presence = %s", s.Presence)
	}
}

func TestGraceFlow(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10, protocol.Inhibitor{Kind: "game", Detail: "Steam running"}))

	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideGrace, "play", f.now); err != nil {
		t.Fatal(err)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceGraceCountdown || s.DesiredMode != protocol.ModeDesktop || s.StateVersion != 1 {
		t.Fatalf("status = %+v", s)
	}
	if s.GraceRemainingS == nil || *s.GraceRemainingS != 25 || s.GraceTarget != protocol.ModeStream {
		t.Fatalf("grace fields = %+v", s)
	}

	resp := f.checkin(activeReport(11))
	if resp.DesiredMode != protocol.ModeDesktop || resp.Override != protocol.OverrideGrace || resp.Deadline == nil {
		t.Fatalf("checkin during grace = %+v", resp)
	}
	if !resp.Deadline.Equal(f.now.Add(testGrace)) {
		t.Fatalf("deadline = %v, want %v", resp.Deadline, f.now.Add(testGrace))
	}

	f.advance(24 * time.Second)
	f.checkin(activeReport(35))
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceGraceCountdown {
		t.Fatalf("grace expired early: %s", s.Presence)
	}
	if s := f.m.Status(f.now); s.GraceRemainingS == nil || *s.GraceRemainingS != 1 {
		t.Fatalf("remaining = %v", s.GraceRemainingS)
	}

	f.advance(time.Second)
	f.m.Tick(f.now)
	s = f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeStream || s.StateVersion != 2 {
		t.Fatalf("after grace status = %+v", s)
	}
	if s.GraceRemainingS != nil || s.GraceTarget != "" {
		t.Fatalf("grace fields not cleared: %+v", s)
	}

	resp = f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseUnloadingDesktop})
	if resp.DesiredMode != protocol.ModeStream || resp.Override != protocol.OverrideNone || resp.Deadline != nil {
		t.Fatalf("post-grace checkin = %+v", resp)
	}
}

func TestGraceHardOverrideCancelsCountdown(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	if _, err := f.m.RequestMode(protocol.ModeLLM, protocol.OverrideGrace, "", f.now); err != nil {
		t.Fatal(err)
	}
	// A second non-hard request during the same grace countdown is a conflict.
	_, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideGrace, "", f.now)
	requireConflict(t, err, "grace_active")
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideHard, "force", f.now); err != nil {
		t.Fatal(err)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeStream || s.StateVersion != 2 || s.GraceRemainingS != nil {
		t.Fatalf("status = %+v", s)
	}
}

func TestRemoteCancelActivatesManualHold(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideGrace, "play", f.now); err != nil {
		t.Fatal(err)
	}
	f.advance(5 * time.Second)
	if _, err := f.m.CancelOverride(f.now); err != nil {
		t.Fatal(err)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceManualHold || s.DesiredMode != protocol.ModeDesktop || s.StateVersion != 2 {
		t.Fatalf("status = %+v", s)
	}
	if s.ManualHoldUntil == nil || !s.ManualHoldUntil.Equal(f.now.Add(testHold)) {
		t.Fatalf("hold until = %v, want %v", s.ManualHoldUntil, f.now.Add(testHold))
	}

	// Further requests are blocked during the hold.
	_, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideGrace, "", f.now)
	requireConflict(t, err, "manual_hold")
	_, err = f.m.RequestPower(protocol.PowerSuspend, protocol.OverrideNone, "", f.now)
	requireConflict(t, err, "manual_hold")

	// The countdown must not fire.
	f.checkin(activeReport(30))
	f.advance(25 * time.Second)
	f.checkin(activeReport(30))
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceManualHold || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("hold released early: %+v", s)
	}

	// Once the hold expires the desktop returns, still idle-aware.
	f.advance(testHold - 31*time.Second)
	f.checkin(activeReport(5))
	f.advance(time.Second)
	f.m.Tick(f.now)
	f.checkin(activeReport(5))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceManualHold {
		t.Fatalf("hold released before expiry: %s", s.Presence)
	}
	f.advance(4 * time.Second)
	if s := f.m.Status(f.now); s.ManualHoldUntil == nil {
		t.Fatalf("hold deadline missing")
	}
	f.advance(time.Second)
	f.checkin(activeReport(5))
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive || s.ManualHoldUntil != nil {
		t.Fatalf("after hold expiry: %+v", s)
	}
}

func TestLocalCancelActivatesManualHold(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideGrace, "", f.now); err != nil {
		t.Fatal(err)
	}
	rep := activeReport(10)
	rep.CancelOverride = true
	f.checkin(rep)
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceManualHold || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("status = %+v", s)
	}
	if s.ManualHoldUntil == nil || !s.ManualHoldUntil.Equal(f.now.Add(testHold)) {
		t.Fatalf("hold until = %v", s.ManualHoldUntil)
	}

	// A repeated CancelOverride outside a grace period does nothing.
	f.advance(2 * time.Second)
	f.checkin(rep)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceManualHold {
		t.Fatalf("presence = %s", s.Presence)
	}
	// Hard override is still allowed and clears the hold.
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideHard, "force", f.now); err != nil {
		t.Fatal(err)
	}
	s = f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeStream || s.ManualHoldUntil != nil || s.StateVersion != 3 {
		t.Fatalf("after hard override: %+v", s)
	}
}

func TestCancelWithoutGraceConflicts(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	_, err := f.m.CancelOverride(f.now)
	requireConflict(t, err, "no_grace")
}

func TestWakeWithIntentFromSleep(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestPower(protocol.PowerSuspend, protocol.OverrideNone, "sleep", f.now); err != nil {
		t.Fatal(err)
	}
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeSleep || s.Phase != protocol.PhaseSuspending {
		t.Fatalf("status = %+v", s)
	}
	resp := f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseSuspending})
	if resp.DesiredMode != protocol.ModeSleep || resp.PowerAction != protocol.PowerSuspend {
		t.Fatalf("response = %+v", resp)
	}
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceSleep || s.DesiredMode != protocol.ModeSleep {
		t.Fatalf("status = %+v", s)
	}
	sleepVersion := s.StateVersion

	// While asleep the heartbeat is allowed to expire without OFFLINE.
	f.advance(10 * time.Minute)
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceSleep {
		t.Fatalf("sleep presence changed: %s", s.Presence)
	}

	// Wake with intent.
	f.advance(time.Minute)
	out, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "play", f.now)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Wake {
		t.Fatal("expected Wake outcome")
	}
	s = f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeStream || s.StateVersion != sleepVersion+1 || s.Phase != protocol.PhaseWolSent {
		t.Fatalf("status = %+v", s)
	}
	resp = f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	if resp.DesiredMode != protocol.ModeStream || resp.PowerAction != protocol.PowerNone || resp.Override != protocol.OverrideNone {
		t.Fatalf("response = %+v", resp)
	}
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking {
		t.Fatalf("presence = %s", s.Presence)
	}

	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseHostBooting})
	f.checkin(streamReport(false, protocol.PhaseStartingWolf))
	f.checkin(streamReport(true, ""))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceStream || s.DesiredMode != protocol.ModeStream {
		t.Fatalf("status = %+v", s)
	}
}

func TestPowerGraceAndCancelRestoresStream(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(streamReport(true, ""))
	version := f.m.Status(f.now).StateVersion

	_, err := f.m.RequestPower(protocol.PowerPoweroff, protocol.OverrideNone, "", f.now)
	requireConflict(t, err, "session_active")

	if _, err := f.m.RequestPower(protocol.PowerPoweroff, protocol.OverrideGrace, "", f.now); err != nil {
		t.Fatal(err)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceGraceCountdown || s.PendingPower != protocol.PowerPoweroff || s.DesiredMode != protocol.ModeStream {
		t.Fatalf("status = %+v", s)
	}
	if s.StateVersion != version+1 {
		t.Fatalf("version = %d, want %d", s.StateVersion, version+1)
	}
	resp := f.checkin(streamReport(true, ""))
	if resp.PowerAction != protocol.PowerPoweroff || resp.Deadline == nil {
		t.Fatalf("response = %+v", resp)
	}

	// Cancel while streaming restores the previous desired mode.
	if _, err := f.m.CancelOverride(f.now); err != nil {
		t.Fatal(err)
	}
	s = f.m.Status(f.now)
	if s.Presence != protocol.PresenceManualHold || s.DesiredMode != protocol.ModeStream || s.PendingPower != "" {
		t.Fatalf("status after cancel = %+v", s)
	}

	// Stream stays the actual mode during the hold.
	f.checkin(streamReport(true, ""))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceManualHold {
		t.Fatalf("presence = %s", s.Presence)
	}
	f.advance(testHold)
	f.checkin(streamReport(true, ""))
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceStream {
		t.Fatalf("presence after hold = %+v", s)
	}
}

func TestPowerGraceExecutes(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	if _, err := f.m.RequestPower(protocol.PowerSuspend, protocol.OverrideGrace, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.advance(testGrace)
	f.m.Tick(f.now)
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeSleep || s.PendingPower != protocol.PowerSuspend || s.Phase != protocol.PhaseSuspending {
		t.Fatalf("status = %+v", s)
	}
	resp := f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseSuspending})
	if resp.DesiredMode != protocol.ModeSleep || resp.PowerAction != protocol.PowerSuspend {
		t.Fatalf("response = %+v", resp)
	}
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.Phase != protocol.PhaseSuspending {
		t.Fatalf("status = %+v", s)
	}
}

func TestPowerFromSleepIsNoop(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestPower(protocol.PowerPoweroff, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	before := f.m.Status(f.now).StateVersion
	if _, err := f.m.RequestPower(protocol.PowerPoweroff, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatalf("noop poweroff returned error: %v", err)
	}
	if after := f.m.Status(f.now).StateVersion; after != before {
		t.Fatalf("version changed: %d -> %d", before, after)
	}
}

func TestHeartbeatTimeoutAndRecovery(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(5))
	f.advance(testBeat + time.Second)
	f.m.Tick(f.now)
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceOffline || !strings.Contains(s.LastError, "heartbeat") {
		t.Fatalf("status = %+v", s)
	}
	f.advance(time.Second)
	f.checkin(activeReport(20))
	s = f.m.Status(f.now)
	if s.Presence != protocol.PresenceDesktopActive || s.LastError != "" {
		t.Fatalf("status after recovery = %+v", s)
	}
}

func TestHeartbeatTimeoutCancelsGrace(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideGrace, "", f.now); err != nil {
		t.Fatal(err)
	}
	// Let heartbeat expire before the grace deadline (grace 25s, heartbeat 20s).
	f.advance(testBeat + time.Second)
	f.m.Tick(f.now)
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceOffline || s.DesiredMode != protocol.ModeDesktop || s.GraceRemainingS != nil {
		t.Fatalf("status = %+v", s)
	}
	// The deadline must not fire after the grace was cancelled.
	f.advance(10 * time.Second)
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceOffline || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("status = %+v", s)
	}
	f.checkin(activeReport(40))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("status after reconnect = %+v", s)
	}
}

func TestWakeTimeoutEntersError(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestPower(protocol.PowerSuspend, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	if _, err := f.m.RequestMode(protocol.ModeLLM, protocol.OverrideNone, "", f.now); err != nil {
		t.Fatal(err)
	}
	f.advance(testWakeMax + time.Second)
	f.m.Tick(f.now)
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceError || !strings.Contains(s.LastError, "did not become ready") {
		t.Fatalf("status = %+v", s)
	}
	// A fresh check-in starts reconciliation toward the desired mode again.
	f.checkin(streamReport(true, ""))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeLLM {
		t.Fatalf("status = %+v", s)
	}
	f.checkin(llmReport(true, ""))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceLLM {
		t.Fatalf("presence = %s", s.Presence)
	}
}

func TestLocalWakeAdoptsDesktop(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestPower(protocol.PowerSuspend, protocol.OverrideNone, "sleep", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseSuspending})
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	sleepVersion := f.m.Status(f.now).StateVersion

	f.advance(5 * time.Minute)
	f.m.Tick(f.now)
	// The user wakes the machine locally while master still desires sleep.
	f.checkin(activeReport(1))
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("status = %+v", s)
	}
	if s.StateVersion != sleepVersion+1 {
		t.Fatalf("state version = %d, want %d", s.StateVersion, sleepVersion+1)
	}
	resp := f.checkin(activeReport(2))
	if resp.DesiredMode != protocol.ModeDesktop || resp.PowerAction != protocol.PowerNone {
		t.Fatalf("response = %+v", resp)
	}
}

func TestAutoSleep(t *testing.T) {
	f := newFixture(t)
	f.m.cfg.AutoSleep = 5 * time.Minute
	f.checkin(idleReport(900))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopIdle {
		t.Fatalf("presence = %s", s.Presence)
	}
	f.advance(4 * time.Minute)
	f.checkin(idleReport(1140))
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopIdle {
		t.Fatalf("slept early: %s", s.Presence)
	}
	f.advance(time.Minute)
	f.checkin(idleReport(1200))
	f.m.Tick(f.now)
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeSleep || s.PendingPower != protocol.PowerSuspend {
		t.Fatalf("status = %+v", s)
	}

	// Activity cancels the idle clock.
	f2 := newFixture(t)
	f2.m.cfg.AutoSleep = 5 * time.Minute
	f2.checkin(idleReport(900))
	f2.advance(3 * time.Minute)
	f2.checkin(activeReport(0))
	f2.advance(3 * time.Minute)
	f2.checkin(activeReport(0))
	f2.m.Tick(f2.now)
	if s := f2.m.Status(f2.now); s.Presence != protocol.PresenceDesktopActive {
		t.Fatalf("auto-slept active desktop: %+v", s)
	}
}

func TestRebootPowerAction(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	_, err := f.m.RequestPower(protocol.PowerReboot, protocol.OverrideNone, "", f.now)
	ce := requireConflict(t, err, "desktop_active")
	if !strings.Contains(ce.Message, "Desktop active") {
		t.Fatalf("message = %q", ce.Message)
	}
	if _, err := f.m.RequestPower(protocol.PowerReboot, protocol.OverrideGrace, "restart", f.now); err != nil {
		t.Fatal(err)
	}
	f.advance(testGrace)
	f.m.Tick(f.now)
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeSleep || s.PendingPower != protocol.PowerReboot || s.Phase != protocol.PhaseRebooting {
		t.Fatalf("status = %+v", s)
	}
	resp := f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseRebooting})
	if resp.DesiredMode != protocol.ModeSleep || resp.PowerAction != protocol.PowerReboot {
		t.Fatalf("response = %+v", resp)
	}
	// The slave announces SLEEP right before running the reboot command.
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceSleep {
		t.Fatalf("status before reboot = %+v", s)
	}
	// Sleep/reboot states do not expire on the heartbeat timeout; the master
	// waits for the slave to come back and report a mode.
	f.advance(testBeat + time.Second)
	f.m.Tick(f.now)
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceSleep || s.DesiredMode != protocol.ModeSleep || s.PendingPower != protocol.PowerReboot {
		t.Fatalf("status while rebooting = %+v", s)
	}
	// After the reboot the slave starts on the desktop and the master adopts it
	// instead of issuing the reboot again.
	resp = f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop})
	if resp.DesiredMode != protocol.ModeDesktop || resp.PowerAction == protocol.PowerReboot {
		t.Fatalf("response after reboot = %+v", resp)
	}
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop || s.PendingPower != "" {
		t.Fatalf("status after reboot = %+v", s)
	}
}

func TestSleepSurvivesHeartbeatAndResumes(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestPower(protocol.PowerSuspend, protocol.OverrideNone, "sleep", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseSuspending})
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	f.advance(testBeat + time.Second)
	f.m.Tick(f.now)
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceSleep || s.DesiredMode != protocol.ModeSleep || s.PendingPower != protocol.PowerSuspend {
		t.Fatalf("status while sleeping = %+v", s)
	}
	resp := f.checkin(activeReport(1))
	if resp.DesiredMode != protocol.ModeDesktop || resp.PowerAction == protocol.PowerSuspend {
		t.Fatalf("response after resume = %+v", resp)
	}
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop || s.PendingPower != "" {
		t.Fatalf("status after resume = %+v", s)
	}
}

func TestWakeFromSleepSendsWoLAndSwitchesToStream(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestPower(protocol.PowerSuspend, protocol.OverrideNone, "sleep", f.now); err != nil {
		t.Fatal(err)
	}
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseSuspending})
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeSleep})
	out, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "play", f.now)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Wake {
		t.Fatal("requesting STREAM from SLEEP must send a wake packet")
	}
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceWaking || s.DesiredMode != protocol.ModeStream || s.Phase != protocol.PhaseWolSent {
		t.Fatalf("status after wake request = %+v", s)
	}
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, Phase: protocol.PhaseUnloadingDesktop})
	f.checkin(streamReport(true, ""))
	if s := f.m.Status(f.now); s.Presence != protocol.PresenceStream || s.DesiredMode != protocol.ModeStream {
		t.Fatalf("status after stream = %+v", s)
	}
}

func TestSlaveFailureRollsBackToDesktop(t *testing.T) {
	f := newFixture(t)
	f.checkin(idleReport(1000))
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideNone, "play", f.now); err != nil {
		t.Fatal(err)
	}
	version := f.m.Status(f.now).StateVersion
	resp := f.checkin(protocol.SlaveReport{
		Mode:           protocol.ModeDesktop,
		AppliedVersion: version,
		Error:          "Wolf did not become ready",
	})
	if resp.DesiredMode != protocol.ModeDesktop {
		t.Fatalf("desired after failure = %s", resp.DesiredMode)
	}
	s := f.m.Status(f.now)
	if s.Presence != protocol.PresenceDesktopActive || s.DesiredMode != protocol.ModeDesktop || s.StateVersion != version+1 {
		t.Fatalf("status after failure = %+v", s)
	}
	if !strings.Contains(s.LastError, "Wolf") {
		t.Fatalf("last error = %q", s.LastError)
	}
	// A stale failure report from the previous version must not bump the version
	// or cancel a newly requested switch.
	if _, err := f.m.RequestMode(protocol.ModeStream, protocol.OverrideHard, "retry", f.now); err != nil {
		t.Fatal(err)
	}
	next := f.m.Status(f.now).StateVersion
	f.checkin(protocol.SlaveReport{Mode: protocol.ModeDesktop, AppliedVersion: version, Error: "Wolf did not become ready"})
	if s := f.m.Status(f.now); s.DesiredMode != protocol.ModeStream || s.StateVersion != next {
		t.Fatalf("stale error cancelled retry: %+v", s)
	}
}

func TestInvalidRequests(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(1))
	_, err := f.m.RequestMode(protocol.ModeSleep, protocol.OverrideNone, "", f.now)
	requireConflict(t, err, "invalid_request")
	_, err = f.m.RequestMode(protocol.ModeStream, protocol.Override("bogus"), "", f.now)
	requireConflict(t, err, "invalid_request")
	_, err = f.m.RequestPower("hibernate", protocol.OverrideNone, "", f.now)
	requireConflict(t, err, "invalid_request")
}

func TestTimelineRecordsTransitions(t *testing.T) {
	f := newFixture(t)
	f.checkin(activeReport(10))
	if _, err := f.m.RequestMode(protocol.ModeLLM, protocol.OverrideGrace, "ask", f.now); err != nil {
		t.Fatal(err)
	}
	entries := f.m.Timeline()
	if len(entries) < 3 {
		t.Fatalf("timeline too short: %+v", entries)
	}
	var sawCommand, sawGrace bool
	for i, e := range entries {
		if i > 0 && e.ID <= entries[i-1].ID {
			t.Fatalf("timeline IDs not increasing: %+v", entries)
		}
		if strings.Contains(e.Message, "Grace period started") {
			sawCommand = true
		}
		if e.Presence == protocol.PresenceGraceCountdown {
			sawGrace = true
		}
	}
	if !sawCommand || !sawGrace {
		t.Fatalf("timeline missing entries: %+v", entries)
	}
}
