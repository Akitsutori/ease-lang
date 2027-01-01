//go:build linux

package desktop

import "github.com/ebitengine/purego"

// glCall invokes an OpenGL function pointer on Linux via purego.SyscallN.
// Shared OpenGL 3.3 Core rendering code calls glCall instead of platform-specific syscall packages.
func glCall(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, args...)
	return r
}
