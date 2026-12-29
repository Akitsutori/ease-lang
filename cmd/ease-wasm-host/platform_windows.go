//go:build windows

package main

import (
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
	procGetStdHandle       = kernel32.NewProc("GetStdHandle")
	procGetFileType        = kernel32.NewProc("GetFileType")
	procAttachConsole      = kernel32.NewProc("AttachConsole")
	procMessageBoxW        = user32.NewProc("MessageBoxW")
	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procShowWindow         = user32.NewProc("ShowWindow")
	procUpdateWindow       = user32.NewProc("UpdateWindow")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procPeekMessageW       = user32.NewProc("PeekMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procAdjustWindowRectEx = user32.NewProc("AdjustWindowRectEx")
	procGetDC              = user32.NewProc("GetDC")
	procReleaseDC          = user32.NewProc("ReleaseDC")
	procSetWindowTextW     = user32.NewProc("SetWindowTextW")
	procLoadCursorW        = user32.NewProc("LoadCursorW")
	procShowCursor         = user32.NewProc("ShowCursor")
	procSetCursor          = user32.NewProc("SetCursor")
	procClipCursor         = user32.NewProc("ClipCursor")
	procSetCursorPos       = user32.NewProc("SetCursorPos")
	procGetClientRect      = user32.NewProc("GetClientRect")
	procClientToScreen     = user32.NewProc("ClientToScreen")
	procBeginPaint         = user32.NewProc("BeginPaint")
	procEndPaint           = user32.NewProc("EndPaint")
	procStretchDIBits      = gdi32.NewProc("StretchDIBits")

	procWaveOutOpen            = winmm.NewProc("waveOutOpen")
	procWaveOutPrepareHeader   = winmm.NewProc("waveOutPrepareHeader")
	procWaveOutUnprepareHeader = winmm.NewProc("waveOutUnprepareHeader")
	procWaveOutWrite           = winmm.NewProc("waveOutWrite")
	procWaveOutReset           = winmm.NewProc("waveOutReset")
	procWaveOutClose           = winmm.NewProc("waveOutClose")
)

const (
	wmDestroy     = 0x0002
	wmSetFocus    = 0x0007
	wmPaint       = 0x000F
	wmClose       = 0x0010
	wmKillFocus   = 0x0008
	wmEraseBkgnd  = 0x0014
	wmSetCursor   = 0x0020
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmSysKeyDown  = 0x0104
	wmSysKeyUp    = 0x0105
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmMouseWheel  = 0x020A
	wmMouseHWheel = 0x020E

	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsVisible     = 0x10000000
	wsWindowStyle = wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsVisible

	cwUseDefault = ^uintptr(0x7fffffff) // int32(-0x80000000)
	swShow       = 5
	pmRemove     = 0x0001
	idcArrow     = 32512
	htClient     = 1
	csOwnDC      = 0x0020
	dibRGBColors = 0
	srcCopy      = 0x00CC0020

	stdOutputHandle     = ^uintptr(10) // STD_OUTPUT_HANDLE (-11)
	stdErrorHandle      = ^uintptr(11) // STD_ERROR_HANDLE (-12)
	attachParentProcess = ^uintptr(0)  // ATTACH_PARENT_PROCESS (-1)
	fileTypeUnknown     = 0
	mbOK                = 0x00000000
	mbIconError         = 0x00000010

	vkBack   = 0x08
	vkTab    = 0x09
	vkReturn = 0x0D
	vkEscape = 0x1B
	vkSpace  = 0x20
	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28

	waveMapper   = 0xFFFFFFFF
	waveFmtPCM   = 1
	whdrDone     = 0x00000001
	audioBufs    = 4
	audioFrames  = 1024 // ~23.2ms @ 44100Hz
	audioSamples = audioFrames * 2
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type rectWin struct {
	left, top, right, bottom int32
}

type pointWin struct {
	x, y int32
}

type msgWin struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      pointWin
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rectWin
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

type waveFormatEx struct {
	wFormatTag      uint16
	nChannels       uint16
	nSamplesPerSec  uint32
	nAvgBytesPerSec uint32
	nBlockAlign     uint16
	wBitsPerSample  uint16
	cbSize          uint16
}

type waveHdr struct {
	lpData          uintptr
	dwBufferLength  uint32
	dwBytesRecorded uint32
	dwUser          uintptr
	dwFlags         uint32
	dwLoops         uint32
	lpNext          uintptr
	reserved        uintptr
}

var (
	activeWinHostMu sync.Mutex
	activeWinHost   *windowsPlatformHost
	winClassOnce    sync.Once
	winClassAtom    uintptr
	winClassErr     error
)

func hasValidStdHandle(stdHandle uintptr) bool {
	h, _, _ := procGetStdHandle.Call(stdHandle)
	if h == 0 || h == uintptr(syscall.InvalidHandle) {
		return false
	}
	ft, _, _ := procGetFileType.Call(h)
	return ft != fileTypeUnknown
}

func initPlatformConsole() bool {
	hasStdout := hasValidStdHandle(stdOutputHandle)
	hasStderr := hasValidStdHandle(stdErrorHandle)
	if !hasStdout || !hasStderr {
		attached, _, _ := procAttachConsole.Call(attachParentProcess)
		if attached != 0 {
			if conOut, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
				if !hasStdout {
					os.Stdout = conOut
				}
				if !hasStderr {
					os.Stderr = conOut
					hasStderr = true
				}
			}
		}
	}
	return hasStderr
}

func showPlatformErrorDialog(title, msg string) {
	_, _, _ = procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr(msg))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		mbOK|mbIconError,
	)
}

func newNativePlatformHost() platformHost {
	return &windowsPlatformHost{
		heldKeys: make(map[string]struct{}),
	}
}

type windowsPlatformHost struct {
	hwnd           uintptr
	gl             *glRenderer
	canvas         *Canvas
	targetFps      float64
	opened         bool
	osLocked       bool
	cursorLocked   bool
	cursorCaptured bool
	cursorHidden   bool

	evMu       sync.Mutex
	events     []screenEvent
	heldKeys   map[string]struct{}
	heldOrder  []string
	lastMouseX float64
	lastMouseY float64
	mouseDown  bool

	audioMu     sync.Mutex
	hWaveOut    uintptr
	audioFailed bool
	audioWrites uint64
	audioStop   chan struct{}
	audioDone   chan struct{}
}

func mapWinKey(vk uintptr) string {
	switch vk {
	case vkLeft:
		return "left"
	case vkRight:
		return "right"
	case vkUp:
		return "up"
	case vkDown:
		return "down"
	case vkSpace:
		return "space"
	case vkEscape:
		return "escape"
	case vkReturn:
		return "enter"
	case vkTab:
		return "tab"
	case vkBack:
		return "backspace"
	}
	if vk >= 'A' && vk <= 'Z' {
		return string(rune('a' + (vk - 'A')))
	}
	if vk >= '0' && vk <= '9' {
		return string(rune('0' + (vk - '0')))
	}
	return ""
}

func (h *windowsPlatformHost) pushEvent(ev screenEvent) {
	h.evMu.Lock()
	h.events = append(h.events, ev)
	h.evMu.Unlock()
}

func (h *windowsPlatformHost) addHeldKey(k string) {
	if k == "" {
		return
	}
	h.evMu.Lock()
	if _, exists := h.heldKeys[k]; !exists {
		h.heldKeys[k] = struct{}{}
		h.heldOrder = append(h.heldOrder, k)
	}
	h.evMu.Unlock()
}

func (h *windowsPlatformHost) removeHeldKey(k string) {
	if k == "" {
		return
	}
	h.evMu.Lock()
	if _, exists := h.heldKeys[k]; exists {
		delete(h.heldKeys, k)
		for i, item := range h.heldOrder {
			if item == k {
				h.heldOrder = append(h.heldOrder[:i], h.heldOrder[i+1:]...)
				break
			}
		}
	}
	h.evMu.Unlock()
}

func (h *windowsPlatformHost) clearHeldKeys() {
	h.evMu.Lock()
	clear(h.heldKeys)
	h.heldOrder = h.heldOrder[:0]
	h.evMu.Unlock()
}

func winWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) (ret uintptr) {
	defer func() {
		if recover() != nil {
			ret = 0
		}
	}()
	activeWinHostMu.Lock()
	h := activeWinHost
	activeWinHostMu.Unlock()
	if h == nil || (h.hwnd != 0 && h.hwnd != hwnd) {
		ret, _, _ = procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	}

	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 && h.canvas != nil && h.gl == nil {
			h.blitToDC(hdc, h.canvas)
		}
		_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmClose:
		h.pushEvent(screenEvent{kind: 1})
		return 0
	case wmDestroy:
		h.releaseCursorLock()
		h.opened = false
		return 0
	case wmSetFocus:
		if h.cursorLocked {
			h.acquireCursorLock()
		}
		return 0
	case wmKillFocus:
		h.releaseCursorLock()
		h.clearHeldKeys()
		h.evMu.Lock()
		h.mouseDown = false
		h.evMu.Unlock()
		return 0
	case wmSetCursor:
		if h.cursorLocked && h.cursorCaptured && (lParam&0xffff) == htClient {
			_, _, _ = procSetCursor.Call(0)
			return 1
		}
		ret, _, _ = procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	case wmKeyDown, wmSysKeyDown:
		if mapped := mapWinKey(wParam); mapped != "" {
			h.addHeldKey(mapped)
			if (lParam & (1 << 30)) == 0 {
				h.pushEvent(screenEvent{kind: 2, key: mapped})
			}
		}
		return 0
	case wmKeyUp, wmSysKeyUp:
		if mapped := mapWinKey(wParam); mapped != "" {
			h.removeHeldKey(mapped)
		}
		return 0
	case wmLButtonDown:
		if h.cursorLocked {
			if !h.cursorCaptured {
				h.acquireCursorLock()
			}
			h.evMu.Lock()
			h.mouseDown = true
			h.events = append(h.events, screenEvent{kind: 3, x: h.lastMouseX, y: h.lastMouseY})
			h.evMu.Unlock()
			return 0
		}
		x := float64(int16(lParam & 0xffff))
		y := float64(int16((lParam >> 16) & 0xffff))
		h.evMu.Lock()
		h.lastMouseX = x
		h.lastMouseY = y
		h.mouseDown = true
		h.events = append(h.events, screenEvent{kind: 3, x: x, y: y})
		h.evMu.Unlock()
		return 0
	case wmLButtonUp:
		if h.cursorLocked {
			h.evMu.Lock()
			h.mouseDown = false
			h.evMu.Unlock()
			return 0
		}
		x := float64(int16(lParam & 0xffff))
		y := float64(int16((lParam >> 16) & 0xffff))
		h.evMu.Lock()
		h.lastMouseX = x
		h.lastMouseY = y
		h.mouseDown = false
		h.evMu.Unlock()
		return 0
	case wmMouseMove:
		ix := int32(int16(lParam & 0xffff))
		iy := int32(int16((lParam >> 16) & 0xffff))
		if h.cursorLocked && h.cursorCaptured {
			if cx, cy, screenX, screenY, _, ok := clientCenter(hwnd); ok {
				dx, dy, moved := lockedMouseDelta(ix, iy, cx, cy)
				if !moved {
					return 0
				}
				h.evMu.Lock()
				h.lastMouseX += dx
				h.lastMouseY += dy
				h.appendMoveEventLocked(h.lastMouseX, h.lastMouseY)
				h.evMu.Unlock()
				_, _, _ = procSetCursorPos.Call(uintptr(screenX), uintptr(screenY))
				return 0
			}
		}
		x := float64(ix)
		y := float64(iy)
		h.evMu.Lock()
		h.lastMouseX = x
		h.lastMouseY = y
		h.appendMoveEventLocked(x, y)
		h.evMu.Unlock()
		return 0
	case wmMouseWheel:
		delta := float64(int16((wParam>>16)&0xffff)) / 120.0
		h.evMu.Lock()
		h.events = append(h.events, screenEvent{kind: 5, x: 0, y: delta})
		h.evMu.Unlock()
		return 0
	case wmMouseHWheel:
		delta := float64(int16((wParam>>16)&0xffff)) / 120.0
		h.evMu.Lock()
		h.events = append(h.events, screenEvent{kind: 5, x: delta, y: 0})
		h.evMu.Unlock()
		return 0
	}

	ret, _, _ = procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func utf16Ptr(s string) *uint16 {
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	return &u[0]
}

func ensureWinClass() error {
	winClassOnce.Do(func() {
		hInst, _, _ := procGetModuleHandleW.Call(0)
		cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
		className := utf16Ptr("EaseWasmHostWindow")
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			style:         csOwnDC,
			lpfnWndProc:   syscall.NewCallback(winWndProc),
			hInstance:     hInst,
			hCursor:       cursor,
			lpszClassName: className,
		}
		atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			winClassErr = err
			return
		}
		winClassAtom = atom
	})
	return winClassErr
}

func clientCenter(hwnd uintptr) (cx, cy, screenX, screenY int32, screenRect rectWin, ok bool) {
	var rc rectWin
	r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	if r == 0 || rc.right <= rc.left || rc.bottom <= rc.top {
		return 0, 0, 0, 0, rectWin{}, false
	}
	cx = (rc.right - rc.left) / 2
	cy = (rc.bottom - rc.top) / 2
	tl := pointWin{x: rc.left, y: rc.top}
	br := pointWin{x: rc.right, y: rc.bottom}
	c := pointWin{x: cx, y: cy}
	_, _, _ = procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&tl)))
	_, _, _ = procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&br)))
	_, _, _ = procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&c)))
	return cx, cy, c.x, c.y, rectWin{left: tl.x, top: tl.y, right: br.x, bottom: br.y}, true
}

func lockedMouseDelta(ix, iy, cx, cy int32) (dx, dy float64, moved bool) {
	if ix == cx && iy == cy {
		return 0, 0, false
	}
	return float64(ix - cx), float64(iy - cy), true
}

func (h *windowsPlatformHost) acquireCursorLock() {
	if !h.cursorLocked || h.hwnd == 0 {
		return
	}
	_, _, screenX, screenY, screenRect, ok := clientCenter(h.hwnd)
	if !ok {
		return
	}
	_, _, _ = procClipCursor.Call(uintptr(unsafe.Pointer(&screenRect)))
	if !h.cursorHidden {
		_, _, _ = procShowCursor.Call(0)
		h.cursorHidden = true
	}
	_, _, _ = procSetCursor.Call(0)
	h.cursorCaptured = true
	_, _, _ = procSetCursorPos.Call(uintptr(screenX), uintptr(screenY))
}

func (h *windowsPlatformHost) releaseCursorLock() {
	if h.cursorCaptured {
		h.cursorCaptured = false
		_, _, _ = procClipCursor.Call(0)
	}
	if h.cursorHidden {
		_, _, _ = procShowCursor.Call(1)
		h.cursorHidden = false
	}
}

func (h *windowsPlatformHost) OpenScreen(width, height int, title string, targetFps float64, cursorLocked bool, canvas *Canvas) {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	if title == "" {
		title = "Ease App"
	}
	h.canvas = canvas
	if h.canvas != nil {
		h.canvas.Resize(width, height)
	}
	h.targetFps = targetFps
	h.cursorLocked = cursorLocked
	if cursorLocked {
		h.evMu.Lock()
		h.lastMouseX = 1_000_000
		h.lastMouseY = 1_000_000
		h.evMu.Unlock()
	}

	if h.hwnd != 0 {
		_, _, _ = procSetWindowTextW.Call(h.hwnd, uintptr(unsafe.Pointer(utf16Ptr(title))))
		return
	}

	if !h.osLocked {
		runtime.LockOSThread()
		h.osLocked = true
	}

	if err := ensureWinClass(); err != nil {
		return
	}

	activeWinHostMu.Lock()
	activeWinHost = h
	activeWinHostMu.Unlock()

	rc := rectWin{left: 0, top: 0, right: int32(width), bottom: int32(height)}
	_, _, _ = procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), wsWindowStyle, 0, 0)
	winW := uintptr(rc.right - rc.left)
	winH := uintptr(rc.bottom - rc.top)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		winClassAtom,
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		wsWindowStyle,
		cwUseDefault, cwUseDefault,
		winW, winH,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	h.hwnd = hwnd
	h.opened = true
	// Try hardware-accelerated OpenGL 3.3 Core; falls back seamlessly to CPU GDI if unavailable.
	h.gl = newGLRenderer(hwnd, width, height)
	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procUpdateWindow.Call(hwnd)
	if h.cursorLocked {
		h.acquireCursorLock()
	}
}

func (h *windowsPlatformHost) blitToDC(hdc uintptr, canvas *Canvas) {
	if canvas == nil || len(canvas.Pixels) == 0 || canvas.Width <= 0 || canvas.Height <= 0 {
		return
	}
	var bmi bitmapInfo
	bmi.bmiHeader = bitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:       int32(canvas.Width),
		biHeight:      -int32(canvas.Height), // top-down
		biPlanes:      1,
		biBitCount:    32,
		biCompression: 0, // BI_RGB
	}
	_, _, _ = procStretchDIBits.Call(
		hdc,
		0, 0, uintptr(canvas.Width), uintptr(canvas.Height),
		0, 0, uintptr(canvas.Width), uintptr(canvas.Height),
		uintptr(unsafe.Pointer(&canvas.Pixels[0])),
		uintptr(unsafe.Pointer(&bmi)),
		dibRGBColors,
		srcCopy,
	)
}

func (h *windowsPlatformHost) PresentIfDirty(canvas *Canvas) {
	if h.gl != nil {
		if canvas != nil && canvas.Dirty() {
			h.gl.FlushAndSwap()
			canvas.ClearDirty()
		}
		return
	}
	if canvas == nil || !canvas.Dirty() || h.hwnd == 0 {
		return
	}
	hdc, _, _ := procGetDC.Call(h.hwnd)
	if hdc != 0 {
		h.blitToDC(hdc, canvas)
		_, _, _ = procReleaseDC.Call(h.hwnd, hdc)
	}
	canvas.ClearDirty()
}

func (h *windowsPlatformHost) GPUClear(col rgba) bool {
	if h.gl == nil {
		return false
	}
	h.gl.Clear(col)
	if h.canvas != nil {
		h.canvas.dirty = true
	}
	return true
}

func (h *windowsPlatformHost) GPUBlitGrid(raw []byte, w, ht int) bool {
	if h.gl == nil {
		return false
	}
	h.gl.BlitGrid(raw, w, ht)
	if h.canvas != nil {
		h.canvas.dirty = true
	}
	return true
}

func (h *windowsPlatformHost) GPUUploadTexture(raw []byte, w, ht int) uint32 {
	if h.gl == nil {
		return 0
	}
	return h.gl.UploadTexture(raw, w, ht)
}

func (h *windowsPlatformHost) GPUUploadTextureRGBA(rgbaBytes []byte, w, ht int) uint32 {
	if h.gl == nil {
		return 0
	}
	return h.gl.UploadTextureRGBA(rgbaBytes, w, ht)
}

func (h *windowsPlatformHost) GPURenderWorld(buf []byte, readStr func(ptr, length uint32) string) bool {
	if h.gl == nil {
		return false
	}
	h.gl.RenderWorld(buf, readStr)
	if h.canvas != nil {
		h.canvas.dirty = true
	}
	return true
}

func (h *windowsPlatformHost) GPUDrawShape(buf []byte, readStr func(ptr, length uint32) string) bool {
	if h.gl == nil {
		return false
	}
	h.gl.DrawShape(buf, readStr)
	if h.canvas != nil {
		h.canvas.dirty = true
	}
	return true
}

func (h *windowsPlatformHost) PumpEvents() {
	if h.hwnd == 0 {
		return
	}
	var msg msgWin
	for {
		ret, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmRemove)
		if ret == 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (h *windowsPlatformHost) appendMoveEventLocked(x, y float64) {
	if n := len(h.events); n > 0 && h.events[n-1].kind == 4 {
		h.events[n-1].x = x
		h.events[n-1].y = y
		return
	}
	h.events = append(h.events, screenEvent{kind: 4, x: x, y: y})
}

func (h *windowsPlatformHost) PollEvent() (screenEvent, bool) {
	h.evMu.Lock()
	defer h.evMu.Unlock()
	if len(h.events) == 0 {
		return screenEvent{}, false
	}
	ev := h.events[0]
	h.events = h.events[1:]
	return ev, true
}

func (h *windowsPlatformHost) MouseState() (float64, float64, bool) {
	h.evMu.Lock()
	defer h.evMu.Unlock()
	return h.lastMouseX, h.lastMouseY, h.mouseDown
}

func (h *windowsPlatformHost) PollKeys(maxKeys int) []string {
	h.evMu.Lock()
	defer h.evMu.Unlock()
	n := len(h.heldOrder)
	if maxKeys > 0 && n > maxKeys {
		n = maxKeys
	}
	out := make([]string, n)
	copy(out, h.heldOrder[:n])
	return out
}

func (h *windowsPlatformHost) TargetFps() float64 {
	return h.targetFps
}

func (h *windowsPlatformHost) IsOpen() bool {
	return h.opened
}

func (h *windowsPlatformHost) PlayAudio(mixer *Mixer) {
	if mixer == nil {
		return
	}
	h.audioMu.Lock()
	defer h.audioMu.Unlock()
	if h.hWaveOut != 0 || h.audioFailed {
		return
	}

	wfx := waveFormatEx{
		wFormatTag:      waveFmtPCM,
		nChannels:       2,
		nSamplesPerSec:  SynthSampleRate,
		wBitsPerSample:  16,
		nBlockAlign:     4,
		nAvgBytesPerSec: SynthSampleRate * 4,
	}
	var hwo uintptr
	r, _, _ := procWaveOutOpen.Call(
		uintptr(unsafe.Pointer(&hwo)),
		waveMapper,
		uintptr(unsafe.Pointer(&wfx)),
		0, 0, 0,
	)
	if r != 0 || hwo == 0 {
		h.audioFailed = true
		return
	}

	h.hWaveOut = hwo
	h.audioStop = make(chan struct{})
	h.audioDone = make(chan struct{})

	go h.streamAudioLoop(hwo, mixer, h.audioStop, h.audioDone)
}

func (h *windowsPlatformHost) streamAudioLoop(hwo uintptr, mixer *Mixer, stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)

	var pinner runtime.Pinner
	defer pinner.Unpin()

	pcmBufs := make([][]int16, audioBufs)
	hdrs := make([]waveHdr, audioBufs)
	pinner.Pin(&hdrs[0])
	byteLen := uint32(audioSamples * 2)

	for i := range audioBufs {
		pcmBufs[i] = make([]int16, audioSamples)
		pinner.Pin(&pcmBufs[i][0])
		hdrs[i] = waveHdr{
			lpData:         uintptr(unsafe.Pointer(&pcmBufs[i][0])),
			dwBufferLength: byteLen,
		}
		rPrep, _, _ := procWaveOutPrepareHeader.Call(hwo, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		if rPrep != 0 {
			if i > 0 {
				_, _, _ = procWaveOutReset.Call(hwo)
				for j := range i {
					_, _, _ = procWaveOutUnprepareHeader.Call(hwo, uintptr(unsafe.Pointer(&hdrs[j])), unsafe.Sizeof(hdrs[j]))
				}
			}
			_, _, _ = procWaveOutClose.Call(hwo)
			h.audioMu.Lock()
			h.audioFailed = true
			h.audioMu.Unlock()
			return
		}
		mixer.RenderBlock(pcmBufs[i])
		if r, _, _ := procWaveOutWrite.Call(hwo, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); r == 0 {
			h.audioMu.Lock()
			h.audioWrites++
			h.audioMu.Unlock()
		}
	}

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			_, _, _ = procWaveOutReset.Call(hwo)
			for i := range audioBufs {
				_, _, _ = procWaveOutUnprepareHeader.Call(hwo, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
			}
			_, _, _ = procWaveOutClose.Call(hwo)
			return
		case <-ticker.C:
			for i := range audioBufs {
				if (hdrs[i].dwFlags & whdrDone) != 0 {
					mixer.RenderBlock(pcmBufs[i])
					hdrs[i].dwFlags &^= whdrDone
					if r, _, _ := procWaveOutWrite.Call(hwo, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); r == 0 {
						h.audioMu.Lock()
						h.audioWrites++
						h.audioMu.Unlock()
					}
				}
			}
		}
	}
}

func (h *windowsPlatformHost) StopAudio() {
	h.audioMu.Lock()
	hwo := h.hWaveOut
	stopCh := h.audioStop
	doneCh := h.audioDone
	h.hWaveOut = 0
	h.audioStop = nil
	h.audioDone = nil
	h.audioMu.Unlock()

	if hwo != 0 && stopCh != nil {
		close(stopCh)
		<-doneCh
	}
}

func (h *windowsPlatformHost) Close() {
	h.releaseCursorLock()
	h.StopAudio()
	if h.gl != nil {
		h.gl.Close()
		h.gl = nil
	}
	if h.hwnd != 0 {
		_, _, _ = procDestroyWindow.Call(h.hwnd)
		h.hwnd = 0
	}
	h.opened = false
	activeWinHostMu.Lock()
	if activeWinHost == h {
		activeWinHost = nil
	}
	activeWinHostMu.Unlock()
	if h.osLocked {
		runtime.UnlockOSThread()
		h.osLocked = false
	}
}
