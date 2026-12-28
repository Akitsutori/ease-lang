package desktop

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestX11Pad(t *testing.T) {
	cases := []struct{ in, want int }{
		{0, 0}, {1, 3}, {2, 2}, {3, 1}, {4, 0}, {5, 3},
	}
	for _, tc := range cases {
		if got := x11Pad(tc.in); got != tc.want {
			t.Errorf("x11Pad(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestParseDisplayAddr(t *testing.T) {
	cases := []struct {
		display string
		wantNet string
		wantAdr string
		wantNum string
		wantErr bool
	}{
		{"", "", "", "", true},
		{"bad", "", "", "", true},
		{":-1", "", "", "", true},
		{":0", "unix", "/tmp/.X11-unix/X0", "0", false},
		{":1.0", "unix", "/tmp/.X11-unix/X1", "1", false},
		{"unix:2", "unix", "/tmp/.X11-unix/X2", "2", false},
		{"/tmp/custom-x11", "unix", "/tmp/custom-x11", "0", false},
		{"localhost:0.0", "tcp", "localhost:6000", "0", false},
		{"192.168.1.5:3", "tcp", "192.168.1.5:6003", "3", false},
	}
	for _, tc := range cases {
		netw, addr, num, err := parseDisplayAddr(tc.display)
		if (err != nil) != tc.wantErr {
			t.Errorf("parseDisplayAddr(%q) err=%v wantErr=%v", tc.display, err, tc.wantErr)
			continue
		}
		if err == nil && (netw != tc.wantNet || addr != tc.wantAdr || num != tc.wantNum) {
			t.Errorf("parseDisplayAddr(%q) = (%q,%q,%q), want (%q,%q,%q)", tc.display, netw, addr, num, tc.wantNet, tc.wantAdr, tc.wantNum)
		}
	}
}

func TestParseX11Handshake(t *testing.T) {
	// Refusal.
	hdr := [8]byte{0, 6}
	if _, err := parseX11Handshake(hdr, []byte("denied")); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("expected refusal error containing 'denied', got %v", err)
	}
	// Truncated header body.
	if _, err := parseX11Handshake([8]byte{1}, make([]byte, 10)); err == nil {
		t.Fatal("expected truncation error for short body")
	}
	// Valid response.
	body := make([]byte, 32+4+8+40)
	binary.LittleEndian.PutUint32(body[4:8], 0x1000)
	binary.LittleEndian.PutUint32(body[8:12], 0x0fff)
	binary.LittleEndian.PutUint16(body[16:18], 4) // vendor len
	binary.LittleEndian.PutUint16(body[18:20], 0) // default maxReq=65536
	body[21] = 1                                  // 1 format
	body[26] = 8
	body[27] = 255
	screenOff := 32 + 4 + 8
	binary.LittleEndian.PutUint32(body[screenOff:screenOff+4], 0x42)
	binary.LittleEndian.PutUint32(body[screenOff+32:screenOff+36], 0x99)
	body[screenOff+38] = 24

	info, err := parseX11Handshake([8]byte{1}, body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info.ridBase != 0x1000 || info.root != 0x42 || info.rootVisual != 0x99 || info.rootDepth != 24 || info.maxReqBytes != 65536 {
		t.Fatalf("unexpected handshake info: %+v", info)
	}
}

func TestMapX11Keysym(t *testing.T) {
	cases := []struct {
		sym  uintptr
		want string
	}{
		{0xff51, "left"},
		{0xff52, "up"},
		{0xff53, "right"},
		{0xff54, "down"},
		{0x0020, "space"},
		{0xff0d, "enter"},
		{0xff1b, "escape"},
		{'a', "a"},
		{'Z', "z"},
		{'7', "7"},
		{0x1234, ""},
	}
	for _, tc := range cases {
		if got := mapX11Keysym(tc.sym); got != tc.want {
			t.Errorf("mapX11Keysym(%#x) = %q, want %q", tc.sym, got, tc.want)
		}
	}
}
