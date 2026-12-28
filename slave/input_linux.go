//go:build linux

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	evSyn = 0x00
	evKey = 0x01
	evRel = 0x02
	evAbs = 0x03

	relX = 0x00
	relY = 0x01
)

type keyID struct {
	dev  string
	code uint16
}

// inputEvent is the 64-bit Linux struct input_event (24 bytes).
type inputEvent struct {
	Sec   int64
	Usec  int64
	Type  uint16
	Code  uint16
	Value int32
}

func parseInputEvent(b []byte) inputEvent {
	return inputEvent{
		Sec:   int64(binary.LittleEndian.Uint64(b[0:8])),
		Usec:  int64(binary.LittleEndian.Uint64(b[8:16])),
		Type:  binary.LittleEndian.Uint16(b[16:18]),
		Code:  binary.LittleEndian.Uint16(b[18:20]),
		Value: int32(binary.LittleEndian.Uint32(b[20:24])),
	}
}

// qualifies reports whether an event counts as real user activity.
// Single-pixel relative jitter from a mouse sensor is ignored.
func qualifies(ev inputEvent, jitter int32) bool {
	switch ev.Type {
	case evKey:
		return ev.Value == 1 || ev.Value == 2
	case evRel:
		if ev.Code == relX || ev.Code == relY {
			v := ev.Value
			if v < 0 {
				v = -v
			}
			return v > jitter
		}
		return ev.Value != 0
	case evAbs:
		return ev.Value != 0
	default:
		return false
	}
}

// InputMonitor watches /dev/input/event* without grabbing devices.
type InputMonitor struct {
	dir     string
	jitter  int32
	log     *slog.Logger
	tracked map[uint16]struct{}

	mu           sync.Mutex
	lastActivity time.Time
	activity     uint64
	opened       map[string]bool
	warned       map[string]bool
	down         map[keyID]time.Time
}

func NewInputMonitor(dir string, jitter int32, keys []uint16, logger *slog.Logger) *InputMonitor {
	if logger == nil {
		logger = slog.Default()
	}
	m := &InputMonitor{
		dir:          dir,
		jitter:       jitter,
		log:          logger,
		tracked:      make(map[uint16]struct{}),
		lastActivity: time.Now(),
		opened:       make(map[string]bool),
		warned:       make(map[string]bool),
		down:         make(map[keyID]time.Time),
	}
	for _, code := range keys {
		m.tracked[code] = struct{}{}
	}
	return m
}

func (m *InputMonitor) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			m.scan(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (m *InputMonitor) scan(ctx context.Context) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		m.warnOnce("dir", "cannot read input directory: "+err.Error())
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "event") {
			continue
		}
		m.mu.Lock()
		if m.opened[name] {
			m.mu.Unlock()
			continue
		}
		m.opened[name] = true
		m.mu.Unlock()
		go m.readLoop(ctx, filepath.Join(m.dir, name))
	}
}

func (m *InputMonitor) warnOnce(key, msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.warned[key] {
		return
	}
	m.warned[key] = true
	m.log.Warn(msg)
}

func (m *InputMonitor) readLoop(ctx context.Context, path string) {
	base := filepath.Base(path)
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		m.warnOnce("open:"+err.Error(), "cannot open input devices (run as root or grant read access): "+err.Error())
		m.releaseDevice(base)
		return
	}
	defer syscall.Close(fd)
	defer m.releaseDevice(base)

	buf := make([]byte, 24*64)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		n, err := syscall.Read(fd, buf)
		if n > 0 {
			now := time.Now()
			for off := 0; off+24 <= n; off += 24 {
				ev := parseInputEvent(buf[off : off+24])
				if qualifies(ev, m.jitter) {
					m.markActivity(now)
				}
				m.trackKey(base, ev, now)
			}
		}
		if err != nil && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			return
		}
		if n <= 0 {
			time.Sleep(100 * time.Millisecond)
		}
	}
}

func (m *InputMonitor) trackKey(dev string, ev inputEvent, now time.Time) {
	if ev.Type != evKey {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tracked[ev.Code]; !ok {
		return
	}
	id := keyID{dev: dev, code: ev.Code}
	switch ev.Value {
	case 1:
		if _, ok := m.down[id]; !ok {
			m.down[id] = now
		}
	case 0:
		delete(m.down, id)
	}
}

func (m *InputMonitor) releaseDevice(dev string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Allow the scanner to reopen the path if the device reappears with the
	// same event number (for example a Wolf uinput device after a restart).
	m.opened[dev] = false
	for id := range m.down {
		if id.dev == dev {
			delete(m.down, id)
		}
	}
}

// EscapeHeld returns how long any tracked key has been held continuously.
func (m *InputMonitor) EscapeHeld(now time.Time) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	var longest time.Duration
	for _, since := range m.down {
		if d := now.Sub(since); d > longest {
			longest = d
		}
	}
	return longest
}

// ResetKeys forgets currently held tracked keys. Key repeats do not restart
// the hold, so a fresh press is required after a reset.
func (m *InputMonitor) ResetKeys() {
	m.mu.Lock()
	for id := range m.down {
		delete(m.down, id)
	}
	m.mu.Unlock()
}

func (m *InputMonitor) markActivity(now time.Time) {
	m.mu.Lock()
	m.lastActivity = now
	m.activity++
	m.mu.Unlock()
}

func (m *InputMonitor) Age(now time.Time) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := now.Sub(m.lastActivity)
	if d < 0 {
		return 0
	}
	return d
}

func (m *InputMonitor) Activity() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activity
}
