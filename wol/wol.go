// Package wol builds and sends Wake-on-LAN magic packets.
package wol

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"
)

// DefaultTarget is the conventional WoL UDP endpoint.
const DefaultTarget = "255.255.255.255:9"

// ParseMAC accepts the usual colon, dash and dot separated forms.
func ParseMAC(s string) (net.HardwareAddr, error) {
	hw, err := net.ParseMAC(s)
	if err != nil {
		return nil, fmt.Errorf("parse mac: %w", err)
	}
	if len(hw) != 6 {
		return nil, fmt.Errorf("parse mac: expected 6 bytes, got %d", len(hw))
	}
	return hw, nil
}

// Packet returns the 102-byte magic packet for hw.
func Packet(hw net.HardwareAddr) ([]byte, error) {
	if len(hw) != 6 {
		return nil, errors.New("wol: hardware address must be 6 bytes")
	}
	pkt := make([]byte, 102)
	for i := 0; i < 6; i++ {
		pkt[i] = 0xff
	}
	for i := 1; i < 17; i++ {
		copy(pkt[i*6:], hw)
	}
	return pkt, nil
}

// Send broadcasts a magic packet for the given MAC to target (host:port).
// An empty target uses DefaultTarget.
func Send(ctx context.Context, mac, target string) error {
	hw, err := ParseMAC(mac)
	if err != nil {
		return err
	}
	pkt, err := Packet(hw)
	if err != nil {
		return err
	}
	if target == "" {
		target = DefaultTarget
	}
	dialer := net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			var sockErr error
			if err := c.Control(func(fd uintptr) {
				sockErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1)
			}); err != nil {
				return err
			}
			return sockErr
		},
	}
	conn, err := dialer.DialContext(ctx, "udp4", target)
	if err != nil {
		return fmt.Errorf("wol dial %s: %w", target, err)
	}
	defer conn.Close()
	if _, err := conn.Write(pkt); err != nil {
		return fmt.Errorf("wol send: %w", err)
	}
	return nil
}
