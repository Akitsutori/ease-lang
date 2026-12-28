package desktop

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

func x11Pad(n int) int {
	return (4 - (n % 4)) % 4
}

func parseDisplayAddr(display string) (network, address string, displayNum string, err error) {
	if display == "" {
		return "", "", "", errors.New("DISPLAY is not set")
	}
	if strings.HasPrefix(display, "/") {
		return "unix", display, "0", nil
	}
	host, rest, ok := strings.CutLast(display, ":")
	if !ok {
		return "", "", "", fmt.Errorf("invalid DISPLAY %q", display)
	}
	if dot := strings.IndexByte(rest, '.'); dot >= 0 {
		rest = rest[:dot]
	}
	num, err := strconv.Atoi(rest)
	if err != nil || num < 0 {
		return "", "", "", fmt.Errorf("invalid DISPLAY number in %q", display)
	}
	numStr := strconv.Itoa(num)
	if host == "" || host == "unix" {
		return "unix", "/tmp/.X11-unix/X" + numStr, numStr, nil
	}
	return "tcp", net.JoinHostPort(host, strconv.Itoa(6000+num)), numStr, nil
}

type x11HandshakeInfo struct {
	ridBase     uint32
	ridMask     uint32
	root        uint32
	rootVisual  uint32
	rootDepth   uint8
	maxReqBytes int
	minKeycode  uint8
	maxKeycode  uint8
}

func parseX11Handshake(hdr [8]byte, body []byte) (x11HandshakeInfo, error) {
	if hdr[0] != 1 {
		reasonLen := min(int(hdr[1]), len(body))
		return x11HandshakeInfo{}, fmt.Errorf("X11 connection refused: %s", string(body[:reasonLen]))
	}
	if len(body) < 32 {
		return x11HandshakeInfo{}, errors.New("X11 handshake response truncated")
	}
	ridBase := binary.LittleEndian.Uint32(body[4:8])
	ridMask := binary.LittleEndian.Uint32(body[8:12])
	maxReq := int(binary.LittleEndian.Uint16(body[18:20])) * 4
	if maxReq <= 0 {
		maxReq = 65536
	}
	vendorLen := int(binary.LittleEndian.Uint16(body[16:18]))
	numFormats := int(body[21])
	screenOff := 32 + vendorLen + x11Pad(vendorLen) + numFormats*8
	if len(body) < screenOff+40 {
		return x11HandshakeInfo{}, errors.New("X11 screen info truncated")
	}
	return x11HandshakeInfo{
		ridBase:     ridBase,
		ridMask:     ridMask,
		root:        binary.LittleEndian.Uint32(body[screenOff : screenOff+4]),
		rootVisual:  binary.LittleEndian.Uint32(body[screenOff+32 : screenOff+36]),
		rootDepth:   body[screenOff+38],
		maxReqBytes: maxReq,
		minKeycode:  body[26],
		maxKeycode:  body[27],
	}, nil
}

func mapX11Keysym(sym uintptr) string {
	switch sym {
	case 0xff51:
		return "left"
	case 0xff52:
		return "up"
	case 0xff53:
		return "right"
	case 0xff54:
		return "down"
	case 0x0020:
		return "space"
	case 0xff0d:
		return "enter"
	case 0xff1b:
		return "escape"
	case 0xff08:
		return "backspace"
	case 0xff09:
		return "tab"
	case 0xffe1, 0xffe2:
		return "shift"
	case 0xffe3, 0xffe4:
		return "ctrl"
	case 0xffe9, 0xffea:
		return "alt"
	}
	if sym >= 'a' && sym <= 'z' {
		return string(rune(sym))
	}
	if sym >= 'A' && sym <= 'Z' {
		return string(rune(sym - 'A' + 'a'))
	}
	if sym >= '0' && sym <= '9' {
		return string(rune(sym))
	}
	return ""
}
