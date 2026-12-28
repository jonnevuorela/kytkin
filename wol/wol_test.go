package wol

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestParseMAC(t *testing.T) {
	for _, s := range []string{"aa:bb:cc:dd:ee:ff", "AA-BB-CC-DD-EE-FF", "aabb.ccdd.eeff"} {
		hw, err := ParseMAC(s)
		if err != nil {
			t.Fatalf("ParseMAC(%q): %v", s, err)
		}
		if hw.String() != "aa:bb:cc:dd:ee:ff" {
			t.Fatalf("ParseMAC(%q) = %s", s, hw)
		}
	}
	for _, s := range []string{"", "aa:bb:cc", "zz:bb:cc:dd:ee:ff", "aa:bb:cc:dd:ee:ff:00"} {
		if _, err := ParseMAC(s); err == nil {
			t.Fatalf("ParseMAC(%q) succeeded", s)
		}
	}
}

func TestPacket(t *testing.T) {
	hw, _ := ParseMAC("01:02:03:04:05:06")
	pkt, err := Packet(hw)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkt) != 102 {
		t.Fatalf("len = %d", len(pkt))
	}
	if !bytes.Equal(pkt[:6], bytes.Repeat([]byte{0xff}, 6)) {
		t.Fatalf("sync header = %x", pkt[:6])
	}
	for i := 0; i < 16; i++ {
		if !bytes.Equal(pkt[6+i*6:6+(i+1)*6], hw) {
			t.Fatalf("mac block %d = %x", i, pkt[6+i*6:6+(i+1)*6])
		}
	}
	if _, err := Packet([]byte{1, 2, 3}); err == nil {
		t.Fatal("Packet accepted short address")
	}
}

func TestSendUnicast(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Send(ctx, "01:02:03:04:05:06", pc.LocalAddr().String()); err != nil {
		t.Fatalf("Send: %v", err)
	}
	buf := make([]byte, 128)
	_ = pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 102 {
		t.Fatalf("received %d bytes", n)
	}
	hw, _ := ParseMAC("01:02:03:04:05:06")
	want, _ := Packet(hw)
	if !bytes.Equal(buf[:n], want) {
		t.Fatal("packet payload mismatch")
	}
}

func TestSendErrors(t *testing.T) {
	ctx := context.Background()
	if err := Send(ctx, "not-a-mac", ""); err == nil || !strings.Contains(err.Error(), "parse mac") {
		t.Fatalf("err = %v", err)
	}
	if err := Send(ctx, "01:02:03:04:05:06", "256.256.256.256:9"); err == nil {
		t.Fatal("invalid target accepted")
	}
}
