//go:build !windows && !linux

package desktop

// glCall is a no-op stub on platforms without a native OpenGL 3.3 Core dispatch backend.
func glCall(_ uintptr, _ ...uintptr) uintptr { return 0 }
