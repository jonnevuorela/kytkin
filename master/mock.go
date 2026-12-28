package main

import (
	"context"
	"time"

	"wolf-control/protocol"
)

type mockStep struct {
	phase protocol.Phase
	dur   time.Duration
}

// mockSlave simulates the gaming machine inside the master so the whole
// control flow can be exercised without hardware (master --mock).
type mockSlave struct {
	idleTimeout time.Duration
	mode        protocol.Mode
	target      protocol.Mode
	phase       protocol.Phase
	steps       []mockStep
	stepIdx     int
	stepUntil   time.Time
	power       protocol.PowerAction
	appliedVer  uint64
	lastInput   time.Time
	lastResp    protocol.CheckinResponse
}

func newMockSlave(idleTimeout time.Duration) *mockSlave {
	return &mockSlave{
		idleTimeout: idleTimeout,
		mode:        protocol.ModeDesktop,
		lastInput:   time.Now(),
	}
}

func (m *mockSlave) run(ctx context.Context, s *Server) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m.step(now, s)
		}
	}
}

func (m *mockSlave) step(now time.Time, s *Server) {
	m.advance(now)

	age := now.Sub(m.lastInput).Seconds()
	if age < 0 {
		age = 0
	}
	inhibitors := []protocol.Inhibitor{}
	desktopIdle := false
	if m.mode == protocol.ModeDesktop && m.target == "" {
		if m.lastResp.InFlightLLM > 0 {
			inhibitors = append(inhibitors, protocol.Inhibitor{Kind: "llm", Detail: "LLM request in flight"})
		}
		desktopIdle = len(inhibitors) == 0 && age >= m.idleTimeout.Seconds()
	}
	rep := protocol.SlaveReport{
		Mode:           m.mode,
		AppliedVersion: m.appliedVer,
		LastInputAgeS:  age,
		DesktopIdle:    desktopIdle,
		Inhibitors:     inhibitors,
		WolfReady:      m.mode == protocol.ModeStream && m.target == "",
		StrataReady:    m.mode == protocol.ModeLLM && m.target == "",
		Phase:          m.phase,
	}
	resp := s.mockCheckin(rep)
	m.lastResp = resp
	if resp.StateVersion < m.appliedVer {
		return
	}
	m.appliedVer = resp.StateVersion
	if resp.Deadline != nil && resp.Deadline.After(now) {
		return // grace countdown: keep the current mode
	}

	switch resp.DesiredMode {
	case protocol.ModeSleep:
		if m.mode == protocol.ModeSleep || m.target == protocol.ModeSleep {
			return
		}
		m.resetTransition()
		phase := protocol.PhaseSuspending
		if resp.PowerAction == protocol.PowerPoweroff {
			phase = protocol.PhasePoweroff
		}
		m.power = resp.PowerAction
		m.begin(protocol.ModeSleep, []mockStep{{phase: phase, dur: time.Second}}, now)
	case protocol.ModeDesktop:
		if m.mode == protocol.ModeDesktop && m.target == "" {
			return
		}
		if m.target == protocol.ModeDesktop {
			return
		}
		m.resetTransition()
		var steps []mockStep
		switch m.mode {
		case protocol.ModeStream:
			steps = []mockStep{{protocol.PhaseStoppingStream, 900 * time.Millisecond}}
		case protocol.ModeLLM:
			steps = []mockStep{{protocol.PhaseStoppingStrata, 900 * time.Millisecond}}
		case protocol.ModeSleep:
			steps = []mockStep{{protocol.PhaseHostBooting, 1200 * time.Millisecond}}
		}
		m.begin(protocol.ModeDesktop, steps, now)
	case protocol.ModeStream, protocol.ModeLLM:
		if m.mode == resp.DesiredMode && m.target == "" {
			return
		}
		if m.target == resp.DesiredMode {
			return
		}
		m.resetTransition()
		var steps []mockStep
		switch resp.DesiredMode {
		case protocol.ModeStream:
			switch m.mode {
			case protocol.ModeSleep:
				steps = []mockStep{{protocol.PhaseHostBooting, 1200 * time.Millisecond}, {protocol.PhaseStartingWolf, 1200 * time.Millisecond}}
			case protocol.ModeDesktop:
				steps = []mockStep{{protocol.PhaseUnloadingDesktop, 1000 * time.Millisecond}, {protocol.PhaseStartingWolf, 1200 * time.Millisecond}}
			case protocol.ModeLLM:
				steps = []mockStep{{protocol.PhaseStoppingStrata, 800 * time.Millisecond}, {protocol.PhaseStartingWolf, 1000 * time.Millisecond}}
			}
		case protocol.ModeLLM:
			switch m.mode {
			case protocol.ModeSleep:
				steps = []mockStep{{protocol.PhaseHostBooting, 1200 * time.Millisecond}, {protocol.PhaseStartingStrata, 1200 * time.Millisecond}}
			case protocol.ModeDesktop:
				steps = []mockStep{{protocol.PhaseUnloadingDesktop, 1000 * time.Millisecond}, {protocol.PhaseStartingStrata, 1200 * time.Millisecond}}
			case protocol.ModeStream:
				steps = []mockStep{{protocol.PhaseStoppingStream, 800 * time.Millisecond}, {protocol.PhaseStartingStrata, 1000 * time.Millisecond}}
			}
		}
		m.begin(resp.DesiredMode, steps, now)
	}
}

func (m *mockSlave) begin(target protocol.Mode, steps []mockStep, now time.Time) {
	m.target = target
	m.steps = steps
	m.stepIdx = 0
	if len(steps) == 0 {
		m.mode = target
		m.target = ""
		m.phase = ""
		m.finish(now)
		return
	}
	m.phase = steps[0].phase
	m.stepUntil = now.Add(steps[0].dur)
}

func (m *mockSlave) advance(now time.Time) {
	if m.target == "" || m.stepIdx >= len(m.steps) || now.Before(m.stepUntil) {
		return
	}
	m.stepIdx++
	if m.stepIdx >= len(m.steps) {
		prev := m.mode
		m.mode = m.target
		m.target = ""
		m.phase = ""
		m.steps = nil
		m.stepIdx = 0
		m.finish(now)
		if m.mode == protocol.ModeDesktop && prev != protocol.ModeDesktop {
			m.lastInput = now
		}
		if m.mode == protocol.ModeSleep {
			m.power = protocol.PowerNone
		}
		return
	}
	m.phase = m.steps[m.stepIdx].phase
	m.stepUntil = now.Add(m.steps[m.stepIdx].dur)
}

func (m *mockSlave) finish(time.Time) {}

func (m *mockSlave) resetTransition() {
	m.target = ""
	m.steps = nil
	m.stepIdx = 0
	m.phase = ""
}
