//go:build linux

package main

import (
	"encoding/binary"
	"testing"
	"time"
)

func encodeEvent(typ, code uint16, value int32) []byte {
	b := make([]byte, 24)
	binary.LittleEndian.PutUint64(b[0:8], 100)
	binary.LittleEndian.PutUint64(b[8:16], 200)
	binary.LittleEndian.PutUint16(b[16:18], typ)
	binary.LittleEndian.PutUint16(b[18:20], code)
	binary.LittleEndian.PutUint32(b[20:24], uint32(value))
	return b
}

func TestParseInputEvent(t *testing.T) {
	ev := parseInputEvent(encodeEvent(evKey, 30, 1))
	if ev.Sec != 100 || ev.Usec != 200 || ev.Type != evKey || ev.Code != 30 || ev.Value != 1 {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestQualifies(t *testing.T) {
	cases := []struct {
		name string
		ev   inputEvent
		jit  int32
		want bool
	}{
		{"key press", inputEvent{Type: evKey, Code: 30, Value: 1}, 1, true},
		{"key repeat", inputEvent{Type: evKey, Code: 30, Value: 2}, 1, true},
		{"key release", inputEvent{Type: evKey, Code: 30, Value: 0}, 1, false},
		{"mouse +1px jitter", inputEvent{Type: evRel, Code: relX, Value: 1}, 1, false},
		{"mouse -1px jitter", inputEvent{Type: evRel, Code: relY, Value: -1}, 1, false},
		{"mouse 2px", inputEvent{Type: evRel, Code: relX, Value: 2}, 1, true},
		{"wheel notch", inputEvent{Type: evRel, Code: 8, Value: 1}, 1, true},
		{"abs zero", inputEvent{Type: evAbs, Code: 0, Value: 0}, 1, false},
		{"abs movement", inputEvent{Type: evAbs, Code: 0, Value: 120}, 1, true},
		{"syn ignored", inputEvent{Type: evSyn, Code: 0, Value: 0}, 1, false},
		{"jitter threshold zero", inputEvent{Type: evRel, Code: relX, Value: 1}, 0, true},
	}
	for _, tc := range cases {
		if got := qualifies(tc.ev, tc.jit); got != tc.want {
			t.Errorf("%s: qualifies = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestMonitorAgeAndActivity(t *testing.T) {
	m := NewInputMonitor("/nonexistent", 1, nil, nil)
	start := time.Now()
	if m.Age(start) > time.Second {
		t.Fatalf("unexpected initial age %s", m.Age(start))
	}
	if m.Activity() != 0 {
		t.Fatalf("activity = %d", m.Activity())
	}
	m.markActivity(start)
	if m.Activity() != 1 {
		t.Fatalf("activity = %d", m.Activity())
	}
	if age := m.Age(start.Add(2 * time.Second)); age < 2*time.Second-10*time.Millisecond || age > 2*time.Second+10*time.Millisecond {
		t.Fatalf("age = %s", age)
	}
}

func TestEscapeHoldTracking(t *testing.T) {
	m := NewInputMonitor("/nonexistent", 1, []uint16{1, 0x13a}, nil)
	start := time.Unix(100, 0)
	press := inputEvent{Type: evKey, Code: 1, Value: 1}
	repeat := inputEvent{Type: evKey, Code: 1, Value: 2}
	release := inputEvent{Type: evKey, Code: 1, Value: 0}

	m.trackKey("event1", press, start)
	if got := m.EscapeHeld(start.Add(2 * time.Second)); got != 2*time.Second {
		t.Fatalf("held = %s, want 2s", got)
	}
	// Key repeat must not restart the hold timer.
	m.trackKey("event1", repeat, start.Add(1500*time.Millisecond))
	if got := m.EscapeHeld(start.Add(3 * time.Second)); got != 3*time.Second {
		t.Fatalf("held after repeat = %s, want 3s", got)
	}
	// A second device holding the same key is independent.
	m.trackKey("event2", inputEvent{Type: evKey, Code: 0x13a, Value: 1}, start.Add(time.Second))
	if got := m.EscapeHeld(start.Add(2 * time.Second)); got != 2*time.Second {
		t.Fatalf("held with second device = %s, want 2s", got)
	}
	// Untracked keys are ignored.
	m.trackKey("event1", inputEvent{Type: evKey, Code: 30, Value: 1}, start)
	// Releasing one device leaves the other held.
	m.trackKey("event1", release, start.Add(2*time.Second))
	if got := m.EscapeHeld(start.Add(3 * time.Second)); got != 2*time.Second {
		t.Fatalf("held after first release = %s, want 2s", got)
	}
	m.ResetKeys()
	if got := m.EscapeHeld(start.Add(3 * time.Second)); got != 0 {
		t.Fatalf("held after reset = %s, want 0", got)
	}
	// Disappearing devices release their keys.
	m.trackKey("event1", press, start)
	m.releaseDevice("event1")
	if got := m.EscapeHeld(start.Add(3 * time.Second)); got != 0 {
		t.Fatalf("held after device release = %s, want 0", got)
	}
}
