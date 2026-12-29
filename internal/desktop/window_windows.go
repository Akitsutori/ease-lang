//go:build windows

package desktop

import (
	"errors"
	"image"
	"image/color"
	"math"
	"runtime"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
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
	procLoadCursorW        = user32.NewProc("LoadCursorW")
	procShowCursor         = user32.NewProc("ShowCursor")
	procSetCursor          = user32.NewProc("SetCursor")
	procClipCursor         = user32.NewProc("ClipCursor")
	procSetCursorPos       = user32.NewProc("SetCursorPos")
	procGetClientRect      = user32.NewProc("GetClientRect")
	procClientToScreen     = user32.NewProc("ClientToScreen")
	procSendMessageW       = user32.NewProc("SendMessageW")
	procCreateIconIndirect = user32.NewProc("CreateIconIndirect")
	procDestroyIcon        = user32.NewProc("DestroyIcon")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procCreateBitmap       = gdi32.NewProc("CreateBitmap")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
)

const (
	wmDestroy     = 0x0002
	wmSize        = 0x0005
	wmSetFocus    = 0x0007
	wmKillFocus   = 0x0008
	wmClose       = 0x0010
	wmEraseBkgnd  = 0x0014
	wmSetCursor   = 0x0020
	wmSetIcon     = 0x0080
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmSysKeyDown  = 0x0104
	wmSysKeyUp    = 0x0105
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmRButtonUp   = 0x0205
	wmMButtonDown = 0x0207
	wmMButtonUp   = 0x0208
	wmMouseWheel  = 0x020A
	wmMouseHWheel = 0x020E

	iconSmall = 0
	iconBig   = 1

	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsVisible     = 0x10000000
	wsWindowStyle = wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsVisible

	cwUseDefault = ^uintptr(0x7fffffff)
	swShow       = 5
	pmRemove     = 0x0001
	idcArrow     = 32512
	htClient     = 1
	csOwnDC      = 0x0020
	dibRGBColors = 0

	vkBack   = 0x08
	vkTab    = 0x09
	vkReturn = 0x0D
	vkEscape = 0x1B
	vkSpace  = 0x20
	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28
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

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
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

var (
	activeWinMu  sync.Mutex
	activeWinMap = map[uintptr]*Window{}
	winClassOnce sync.Once
	winClassAtom uintptr
	winClassErr  error
)

func utf16Ptr(s string) *uint16 {
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	return &u[0]
}

func ensureWinClass() error {
	winClassOnce.Do(func() {
		hInst, _, _ := procGetModuleHandleW.Call(0)
		cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
		className := utf16Ptr("EaseDesktopGLWindow")
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			style:         csOwnDC,
			lpfnWndProc:   syscall.NewCallback(desktopWndProc),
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

// CreateHICONFromImage creates a Win32 HICON from an RGBA image.
func CreateHICONFromImage(img image.Image) (uintptr, error) {
	if img == nil {
		return 0, errors.New("nil icon image")
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0, errors.New("empty icon image")
	}
	var bmi bitmapInfo
	bmi.bmiHeader = bitmapInfoHeader{
		biSize:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:    int32(w),
		biHeight:   -int32(h),
		biPlanes:   1,
		biBitCount: 32,
	}
	var bits unsafe.Pointer
	hbmColor, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bmi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmColor == 0 || bits == nil {
		return 0, errors.New("CreateDIBSection failed")
	}
	defer func() { _, _, _ = procDeleteObject.Call(hbmColor) }()

	dst := unsafe.Slice((*byte)(bits), w*h*4)
	for y := range h {
		for x := range w {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			idx := (y*w + x) * 4
			dst[idx] = c.B
			dst[idx+1] = c.G
			dst[idx+2] = c.R
			dst[idx+3] = c.A
		}
	}

	hbmMask, _, _ := procCreateBitmap.Call(uintptr(w), uintptr(h), 1, 1, 0)
	if hbmMask == 0 {
		return 0, errors.New("CreateBitmap mask failed")
	}
	defer func() { _, _, _ = procDeleteObject.Call(hbmMask) }()

	ii := iconInfo{fIcon: 1, hbmMask: hbmMask, hbmColor: hbmColor}
	hicon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	if hicon == 0 {
		return 0, errors.New("CreateIconIndirect failed")
	}
	return hicon, nil
}

// DestroyHICON frees a Win32 HICON handle.
func DestroyHICON(hicon uintptr) {
	if hicon != 0 {
		_, _, _ = procDestroyIcon.Call(hicon)
	}
}

// Window represents a native Win32 OpenGL 3.3 window with full input tracking.
type Window struct {
	hwnd           uintptr
	gl             *GLRenderer
	osLocked       bool
	cursorLocked   bool
	cursorCaptured bool
	cursorHidden   bool
	icons          []uintptr

	mu         sync.Mutex
	closed     bool
	events     []InputEvent
	heldKeys   map[string]struct{}
	heldOrder  []string
	lastMouseX float64
	lastMouseY float64
	mouseDown  bool
	wheelX     float64
	wheelY     float64
}

// OpenWindow creates and displays a Win32 window with an OpenGL 3.3 Core context.
func OpenWindow(cfg WindowConfig) *Window {
	win, _ := OpenWindowErr(cfg)
	return win
}

// OpenWindowErr creates and displays a Win32 window with an OpenGL 3.3 Core context.
func OpenWindowErr(cfg WindowConfig) (*Window, error) {
	w := max(1, cfg.Width)
	h := max(1, cfg.Height)
	title := cfg.Title
	if title == "" {
		title = "Ease Window"
	}

	runtime.LockOSThread()
	if err := ensureWinClass(); err != nil {
		runtime.UnlockOSThread()
		return nil, err
	}

	rc := rectWin{left: 0, top: 0, right: int32(w), bottom: int32(h)}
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
		runtime.UnlockOSThread()
		return nil, errors.New("CreateWindowExW failed")
	}

	win := &Window{
		hwnd:         hwnd,
		osLocked:     true,
		cursorLocked: cfg.CursorLocked,
		heldKeys:     make(map[string]struct{}),
	}
	if cfg.CursorLocked {
		win.lastMouseX = 1_000_000
		win.lastMouseY = 1_000_000
	}

	activeWinMu.Lock()
	activeWinMap[hwnd] = win
	activeWinMu.Unlock()

	win.gl = NewGLRenderer(hwnd, w, h)
	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procUpdateWindow.Call(hwnd)
	if win.cursorLocked {
		win.acquireCursorLock()
	}
	return win, nil
}

// SetIcons attaches Win32 small/big window icons from decoded images.
func (w *Window) SetIcons(imgs []image.Image) {
	if w == nil || w.hwnd == 0 || len(imgs) == 0 {
		return
	}
	for _, img := range imgs {
		b := img.Bounds()
		hicon, err := CreateHICONFromImage(img)
		if err != nil {
			continue
		}
		w.icons = append(w.icons, hicon)
		if b.Dx() <= 32 {
			_, _, _ = procSendMessageW.Call(w.hwnd, wmSetIcon, iconSmall, hicon)
		} else {
			_, _, _ = procSendMessageW.Call(w.hwnd, wmSetIcon, iconBig, hicon)
		}
	}
}

// GL returns the OpenGL 3.3 Core renderer for this window.
func (w *Window) GL() *GLRenderer {
	if w == nil {
		return nil
	}
	return w.gl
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

func (w *Window) acquireCursorLock() {
	if !w.cursorLocked || w.hwnd == 0 {
		return
	}
	_, _, screenX, screenY, screenRect, ok := clientCenter(w.hwnd)
	if !ok {
		return
	}
	_, _, _ = procClipCursor.Call(uintptr(unsafe.Pointer(&screenRect)))
	if !w.cursorHidden {
		_, _, _ = procShowCursor.Call(0)
		w.cursorHidden = true
	}
	_, _, _ = procSetCursor.Call(0)
	w.cursorCaptured = true
	_, _, _ = procSetCursorPos.Call(uintptr(screenX), uintptr(screenY))
}

func (w *Window) releaseCursorLock() {
	if w.cursorCaptured {
		w.cursorCaptured = false
		_, _, _ = procClipCursor.Call(0)
	}
	if w.cursorHidden {
		_, _, _ = procShowCursor.Call(1)
		w.cursorHidden = false
	}
}

func (w *Window) pushEvent(ev InputEvent) {
	w.mu.Lock()
	w.events = append(w.events, ev)
	w.mu.Unlock()
}

func (w *Window) addHeldKey(k string) {
	w.mu.Lock()
	if _, exists := w.heldKeys[k]; !exists {
		w.heldKeys[k] = struct{}{}
		w.heldOrder = append(w.heldOrder, k)
	}
	w.mu.Unlock()
}

func (w *Window) removeHeldKey(k string) {
	w.mu.Lock()
	if _, exists := w.heldKeys[k]; exists {
		delete(w.heldKeys, k)
		for i, item := range w.heldOrder {
			if item == k {
				w.heldOrder = append(w.heldOrder[:i], w.heldOrder[i+1:]...)
				break
			}
		}
	}
	w.mu.Unlock()
}

func (w *Window) clearHeldKeys() {
	w.mu.Lock()
	clear(w.heldKeys)
	w.heldOrder = w.heldOrder[:0]
	w.mouseDown = false
	w.mu.Unlock()
}

func (w *Window) handleMouseButton(msg uint32, lParam uintptr) uintptr {
	x := int(int16(lParam & 0xffff))
	y := int(int16((lParam >> 16) & 0xffff))
	switch msg {
	case wmLButtonDown:
		if w.cursorLocked && !w.cursorCaptured {
			w.acquireCursorLock()
		}
		w.mu.Lock()
		w.mouseDown = true
		if !w.cursorLocked {
			w.lastMouseX, w.lastMouseY = float64(x), float64(y)
		}
		mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
		w.events = append(w.events, InputEvent{Kind: "click", Key: "left", X: mx, Y: my}, InputEvent{Kind: "mouse_down", Key: "left", X: mx, Y: my})
		w.mu.Unlock()
	case wmLButtonUp:
		w.mu.Lock()
		w.mouseDown = false
		if !w.cursorLocked {
			w.lastMouseX, w.lastMouseY = float64(x), float64(y)
		}
		mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
		w.events = append(w.events, InputEvent{Kind: "mouse_up", Key: "left", X: mx, Y: my})
		w.mu.Unlock()
	case wmRButtonDown:
		w.pushEvent(InputEvent{Kind: "mouse_down", Key: "right", X: x, Y: y})
	case wmRButtonUp:
		w.pushEvent(InputEvent{Kind: "mouse_up", Key: "right", X: x, Y: y})
	case wmMButtonDown:
		w.pushEvent(InputEvent{Kind: "mouse_down", Key: "middle", X: x, Y: y})
	case wmMButtonUp:
		w.pushEvent(InputEvent{Kind: "mouse_up", Key: "middle", X: x, Y: y})
	}
	return 0
}

func (w *Window) appendMoveEventLocked(mx, my int) {
	if n := len(w.events); n > 0 && w.events[n-1].Kind == "move" {
		w.events[n-1].X = mx
		w.events[n-1].Y = my
		return
	}
	w.events = append(w.events, InputEvent{Kind: "move", X: mx, Y: my})
}

func (w *Window) handleMouseMove(hwnd, lParam uintptr) uintptr {
	ix := int32(int16(lParam & 0xffff))
	iy := int32(int16((lParam >> 16) & 0xffff))
	if w.cursorLocked && w.cursorCaptured {
		if cx, cy, screenX, screenY, _, ok := clientCenter(hwnd); ok {
			dx, dy, moved := LockedMouseDelta(ix, iy, cx, cy)
			if !moved {
				return 0
			}
			w.mu.Lock()
			w.lastMouseX += dx
			w.lastMouseY += dy
			mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
			w.appendMoveEventLocked(mx, my)
			w.mu.Unlock()
			_, _, _ = procSetCursorPos.Call(uintptr(screenX), uintptr(screenY))
			return 0
		}
	}
	w.mu.Lock()
	w.lastMouseX, w.lastMouseY = float64(ix), float64(iy)
	w.appendMoveEventLocked(int(ix), int(iy))
	w.mu.Unlock()
	return 0
}

func desktopWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) (ret uintptr) {
	defer func() {
		if recover() != nil {
			ret = 0
		}
	}()
	activeWinMu.Lock()
	w := activeWinMap[hwnd]
	activeWinMu.Unlock()
	if w == nil {
		ret, _, _ = procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	}

	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmSize:
		if w.gl != nil {
			w.gl.Resize(int(lParam&0xffff), int((lParam>>16)&0xffff))
		}
		return 0
	case wmClose:
		w.mu.Lock()
		w.closed = true
		mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
		w.events = append(w.events, InputEvent{Kind: "close", X: mx, Y: my})
		w.mu.Unlock()
		return 0
	case wmDestroy:
		w.releaseCursorLock()
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
		return 0
	case wmSetFocus:
		if w.cursorLocked {
			w.acquireCursorLock()
		}
		return 0
	case wmKillFocus:
		w.releaseCursorLock()
		w.clearHeldKeys()
		return 0
	case wmSetCursor:
		if w.cursorLocked && w.cursorCaptured && (lParam&0xffff) == htClient {
			_, _, _ = procSetCursor.Call(0)
			return 1
		}
	case wmKeyDown, wmSysKeyDown:
		if mapped := mapWinKey(wParam); mapped != "" {
			w.addHeldKey(mapped)
			if (lParam & (1 << 30)) == 0 {
				w.mu.Lock()
				mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
				w.events = append(w.events, InputEvent{Kind: "key", Key: mapped, X: mx, Y: my}, InputEvent{Kind: "key_down", Key: mapped, X: mx, Y: my})
				w.mu.Unlock()
			}
		}
		return 0
	case wmKeyUp, wmSysKeyUp:
		if mapped := mapWinKey(wParam); mapped != "" {
			w.removeHeldKey(mapped)
			w.mu.Lock()
			mx, my := int(math.Round(w.lastMouseX)), int(math.Round(w.lastMouseY))
			w.events = append(w.events, InputEvent{Kind: "key_up", Key: mapped, X: mx, Y: my})
			w.mu.Unlock()
		}
		return 0
	case wmLButtonDown, wmLButtonUp, wmRButtonDown, wmRButtonUp, wmMButtonDown, wmMButtonUp:
		return w.handleMouseButton(msg, lParam)
	case wmMouseMove:
		return w.handleMouseMove(hwnd, lParam)
	case wmMouseWheel:
		delta := float64(int16((wParam>>16)&0xffff)) / 120.0
		w.mu.Lock()
		w.wheelY += delta
		w.events = append(w.events, InputEvent{Kind: "wheel", Y: int(math.Round(delta))})
		w.mu.Unlock()
		return 0
	case wmMouseHWheel:
		delta := float64(int16((wParam>>16)&0xffff)) / 120.0
		w.mu.Lock()
		w.wheelX += delta
		w.events = append(w.events, InputEvent{Kind: "wheel", X: int(math.Round(delta))})
		w.mu.Unlock()
		return 0
	}

	ret, _, _ = procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// PumpEvents drains pending Win32 messages for the window.
func (w *Window) PumpEvents() {
	if w == nil || w.hwnd == 0 {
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

// DrainEvents returns and clears all queued input events.
func (w *Window) DrainEvents() []InputEvent {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.events) == 0 {
		return nil
	}
	out := make([]InputEvent, len(w.events))
	copy(out, w.events)
	w.events = w.events[:0]
	return out
}

// Snapshot returns the current input state and clears accumulated wheel deltas.
func (w *Window) Snapshot() FrameSnapshot {
	if w == nil {
		return FrameSnapshot{Status: "closed", Keys: []string{}}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	status := "open"
	if w.closed {
		status = "closed"
	}
	keys := make([]string, len(w.heldOrder))
	copy(keys, w.heldOrder)
	key := ""
	if len(keys) > 0 {
		key = keys[0]
	}
	md := 0
	if w.mouseDown {
		md = 1
	}
	snap := FrameSnapshot{
		Status:    status,
		Key:       key,
		Keys:      keys,
		MouseX:    int(math.Round(w.lastMouseX)),
		MouseY:    int(math.Round(w.lastMouseY)),
		WheelX:    w.wheelX,
		WheelY:    w.wheelY,
		MouseDown: md,
	}
	w.wheelX = 0
	w.wheelY = 0
	return snap
}

// Close releases OpenGL, cursor lock, Win32 icons, and destroys the window.
func (w *Window) Close() {
	if w == nil {
		return
	}
	w.releaseCursorLock()
	if w.gl != nil {
		w.gl.Close()
		w.gl = nil
	}
	for _, ic := range w.icons {
		DestroyHICON(ic)
	}
	w.icons = nil
	if w.hwnd != 0 {
		activeWinMu.Lock()
		delete(activeWinMap, w.hwnd)
		activeWinMu.Unlock()
		_, _, _ = procDestroyWindow.Call(w.hwnd)
		w.hwnd = 0
	}
	if w.osLocked {
		runtime.UnlockOSThread()
		w.osLocked = false
	}
}
