//go:build windows

package desktop

import "syscall"

// glCall invokes an OpenGL function pointer on Windows via syscall.SyscallN.
// Shared OpenGL 3.3 Core rendering code calls glCall instead of platform-specific syscall packages.
func glCall(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(fn, args...)
	return r
}
