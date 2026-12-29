package main

import (
	"testing"

	"kytkin/protocol"
)

func TestAddressKind(t *testing.T) {
	cases := []struct {
		name, primary, want string
	}{
		{"enp4s0", "enp4s0", "lan"},
		{"tailscale0", "enp4s0", "tailscale"},
		{"wg0", "enp4s0", "vpn"},
		{"docker0", "enp4s0", ""},
	}
	for _, tc := range cases {
		if got := addressKind(tc.name, tc.primary); got != tc.want {
			t.Errorf("addressKind(%q, %q) = %q, want %q", tc.name, tc.primary, got, tc.want)
		}
	}
}

func TestStreamAddressLabel(t *testing.T) {
	cases := []struct {
		kind string
		want string
	}{
		{"lan", "Stream address (LAN)"},
		{"tailscale", "Stream address (Tailscale)"},
		{"vpn", "Stream address (VPN)"},
	}
	for _, tc := range cases {
		if got := streamAddressLabel(protocol.NodeAddress{Kind: tc.kind}); got != tc.want {
			t.Errorf("streamAddressLabel(%q) = %q, want %q", tc.kind, got, tc.want)
		}
	}
}

func TestStreamPairURLRE(t *testing.T) {
	text := "pair at https://192.168.1.132:47989/pin/#AbC_123 for client"
	matches := streamPairURLRE.FindAllString(text, -1)
	if len(matches) != 1 || matches[0] != "https://192.168.1.132:47989/pin/#AbC_123" {
		t.Fatalf("unexpected matches: %#v", matches)
	}
}
