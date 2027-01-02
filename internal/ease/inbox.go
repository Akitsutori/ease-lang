package ease

import (
	"bufio"
	"context"
	"ease-lang/internal/desktop"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	defaultInboxCapacity  = 64
	maxActiveSpawnWorkers = 256
)

// InboxValue is a typed, concurrent FIFO message channel created by `inbox as <type>`.
type InboxValue struct {
	Name     string
	ElemType string
	ch       chan Value
	done     chan struct{}
	mu       sync.Mutex
	closed   bool
	onClose  []func()
}

// SetNameIfEmpty records the first variable name this inbox is bound to.
func (ib *InboxValue) SetNameIfEmpty(name string) {
	if ib == nil || name == "" {
		return
	}
	ib.mu.Lock()
	if ib.Name == "" {
		ib.Name = name
	}
	ib.mu.Unlock()
}

// GetName returns the recorded variable name for this inbox.
func (ib *InboxValue) GetName() string {
	if ib == nil {
		return ""
	}
	ib.mu.Lock()
	n := ib.Name
	ib.mu.Unlock()
	return n
}

func newInboxValue(elemType string) *InboxValue {
	return &InboxValue{
		ElemType: elemType,
		ch:       make(chan Value, defaultInboxCapacity),
		done:     make(chan struct{}),
	}
}

// AddOnClose registers a callback invoked once when the inbox is closed (or immediately if already closed).
func (ib *InboxValue) AddOnClose(fn func()) {
	if ib == nil || fn == nil {
		return
	}
	ib.mu.Lock()
	if ib.closed {
		ib.mu.Unlock()
		fn()
		return
	}
	ib.onClose = append(ib.onClose, fn)
	ib.mu.Unlock()
}

// IsClosed reports whether the inbox has been closed.
func (ib *InboxValue) IsClosed() bool {
	if ib == nil {
		return true
	}
	ib.mu.Lock()
	c := ib.closed
	ib.mu.Unlock()
	return c
}

// Len returns the current number of buffered messages queued in the inbox.
func (ib *InboxValue) Len() int {
	if ib == nil {
		return 0
	}
	return len(ib.ch)
}

// Close closes the inbox idempotently so pending readers drain buffered messages and exit cleanly.
func (ib *InboxValue) Close() {
	if ib == nil {
		return
	}
	ib.mu.Lock()
	var callbacks []func()
	if !ib.closed {
		ib.closed = true
		close(ib.done)
		callbacks = ib.onClose
		ib.onClose = nil
	}
	ib.mu.Unlock()
	for _, fn := range callbacks {
		if fn != nil {
			fn()
		}
	}
}

// TryPut freezes and enqueues `val` without blocking. Returns false if the inbox is closed or full.
func (ib *InboxValue) TryPut(val Value) bool {
	if ib == nil {
		return false
	}
	ib.mu.Lock()
	closed := ib.closed
	ib.mu.Unlock()
	if closed {
		return false
	}
	freezeValueForParallel(val, map[any]bool{})
	select {
	case <-ib.done:
		return false
	case ib.ch <- val:
		return true
	default:
		return false
	}
}

// Put sends `val` into the inbox, returning a RuntimeError if the inbox is already closed.
func (ib *InboxValue) Put(ctx context.Context, val Value, line, col int, source string) error {
	ib.mu.Lock()
	if ib.closed {
		ib.mu.Unlock()
		return newError(
			"RuntimeError",
			line,
			col,
			source,
			"Cannot 'put' into a closed inbox",
			"Ensure 'close' is only called after all producers finish sending.",
		)
	}
	ib.mu.Unlock()

	select {
	case <-ib.done:
		return newError(
			"RuntimeError",
			line,
			col,
			source,
			"Cannot 'put' into a closed inbox",
			"Ensure 'close' is only called after all producers finish sending.",
		)
	default:
	}

	select {
	case ib.ch <- val:
		return nil
	case <-ib.done:
		return newError(
			"RuntimeError",
			line,
			col,
			source,
			"Cannot 'put' into a closed inbox",
			"Ensure 'close' is only called after all producers finish sending.",
		)
	case <-ctx.Done():
		return newError(
			"RuntimeError",
			line,
			col,
			source,
			"Inbox 'put' cancelled during shutdown",
			"",
		)
	}
}

// TryRecv reads the next message from the inbox without blocking.
func (ib *InboxValue) TryRecv() (Value, bool) {
	select {
	case v := <-ib.ch:
		return v, true
	default:
		return nil, false
	}
}

// Recv reads the next message from the inbox, draining buffered messages after close before returning ok=false.
func (ib *InboxValue) Recv(ctx context.Context) (Value, bool, error) {
	select {
	case v := <-ib.ch:
		return v, true, nil
	default:
	}

	select {
	case v := <-ib.ch:
		return v, true, nil
	case <-ib.done:
		select {
		case v := <-ib.ch:
			return v, true, nil
		default:
			return nil, false, nil
		}
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
}

// ListenerInfo describes an active network listener registered in the runtime lifecycle.
type ListenerInfo struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Addr string `json:"addr"`
}

type netListenerHandle struct {
	id     string
	kind   string
	addr   string
	ln     net.Listener
	mu     sync.Mutex
	closed bool
}

func (h *netListenerHandle) isClosed() bool {
	if h == nil {
		return true
	}
	h.mu.Lock()
	c := h.closed
	h.mu.Unlock()
	return c
}

func (h *netListenerHandle) close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	already := h.closed
	h.closed = true
	ln := h.ln
	h.mu.Unlock()
	if !already && ln != nil {
		_ = ln.Close()
	}
}

type netConnHandle struct {
	id      string
	conn    net.Conn
	reader  *bufio.Reader
	readMu  sync.Mutex
	writeMu sync.Mutex
	mu      sync.Mutex
	closed  bool
}

func (h *netConnHandle) isClosed() bool {
	if h == nil {
		return true
	}
	h.mu.Lock()
	c := h.closed
	h.mu.Unlock()
	return c
}

func (h *netConnHandle) close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	already := h.closed
	h.closed = true
	c := h.conn
	h.mu.Unlock()
	if !already && c != nil {
		_ = c.Close()
	}
}

type runtimeLifecycle struct {
	ctx              context.Context
	cancel           context.CancelFunc
	wg               sync.WaitGroup
	mu               sync.Mutex
	inboxes          []*InboxValue
	listeners        map[string]*netListenerHandle
	conns            map[string]*netConnHandle
	netSeq           uint64
	firstErr         error
	closed           bool
	serviceMode      bool
	onWorkerError    func(error)
	activeWorkers    atomic.Int64
	portOverride     int
	portOverrideUsed bool
	screenMu         sync.Mutex
	activeScreen     *screenSession
	screenEvents     *InboxValue
	screenFrameCount int
	pendingScene     screenScene
	hasPendingScene  bool
	nextTexHandle    uint32
	pendingTextures  []screenTextureUpload
	texPixels        map[uint32]glbTexture
	captureWorld3D   func(world *desktop.World3D, textures map[uint32]desktop.PreviewTexture)
	glbMaxError      float64
	glbMaxRelError   float64
	glbThinRadius    float64
	glbPathSuffix    string
	runDebug         *RunDebugServer
	bgmMu            sync.Mutex
	bgmCancel        context.CancelFunc
}

func newRuntimeLifecycle() *runtimeLifecycle {
	ctx, cancel := context.WithCancel(context.Background())
	return &runtimeLifecycle{
		ctx:       ctx,
		cancel:    cancel,
		listeners: make(map[string]*netListenerHandle),
		conns:     make(map[string]*netConnHandle),
	}
}

func (rt *runtimeLifecycle) registerInbox(ib *InboxValue) {
	if rt == nil || ib == nil {
		return
	}
	rt.mu.Lock()
	closed := rt.closed
	if !closed {
		rt.inboxes = append(rt.inboxes, ib)
	}
	rt.mu.Unlock()
	if closed {
		ib.Close()
	}
}

func (rt *runtimeLifecycle) unregisterInbox(ib *InboxValue) {
	if rt == nil || ib == nil {
		return
	}
	rt.mu.Lock()
	for i, cur := range rt.inboxes {
		if cur == ib {
			rt.inboxes = append(rt.inboxes[:i], rt.inboxes[i+1:]...)
			break
		}
	}
	rt.mu.Unlock()
}

// SnapshotInboxes returns status snapshots for all registered named InboxValues in sorted name order.
func (rt *runtimeLifecycle) SnapshotInboxes() []InboxStatus {
	if rt == nil {
		return nil
	}
	rt.mu.Lock()
	inboxes := make([]*InboxValue, len(rt.inboxes))
	copy(inboxes, rt.inboxes)
	rt.mu.Unlock()

	var out []InboxStatus
	for _, ib := range inboxes {
		if ib == nil {
			continue
		}
		name := ib.GetName()
		if name == "" {
			continue
		}
		out = append(out, InboxStatus{
			Name:     name,
			ElemType: ib.ElemType,
			Buffered: ib.Len(),
			Closed:   ib.IsClosed(),
		})
	}
	slices.SortFunc(out, func(a, b InboxStatus) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

func (rt *runtimeLifecycle) getErr() error {
	if rt == nil {
		return nil
	}
	rt.mu.Lock()
	err := rt.firstErr
	rt.mu.Unlock()
	return err
}

func (rt *runtimeLifecycle) recordError(err error) {
	if rt == nil || err == nil {
		return
	}
	rt.mu.Lock()
	serviceMode := rt.serviceMode
	onErr := rt.onWorkerError
	if !serviceMode && rt.firstErr == nil {
		rt.firstErr = err
	}
	rt.mu.Unlock()
	if serviceMode {
		if onErr != nil {
			onErr(err)
		}
		return
	}
	rt.abort()
}

func (rt *runtimeLifecycle) applyPortOverride(port int) int {
	if rt == nil || port <= 0 {
		return port
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.portOverride > 0 && !rt.portOverrideUsed {
		rt.portOverrideUsed = true
		return rt.portOverride
	}
	return port
}

func (rt *runtimeLifecycle) isAborted() bool {
	if rt == nil {
		return false
	}
	rt.mu.Lock()
	c := rt.closed
	rt.mu.Unlock()
	return c
}

func (rt *runtimeLifecycle) registerListener(ln net.Listener, kind string) *netListenerHandle {
	if rt == nil || ln == nil {
		return nil
	}
	addr := ""
	if ln.Addr() != nil {
		addr = ln.Addr().String()
	}
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		_ = ln.Close()
		return nil
	}
	rt.netSeq++
	id := fmt.Sprintf("listener-%d", rt.netSeq)
	h := &netListenerHandle{id: id, kind: kind, addr: addr, ln: ln}
	if rt.listeners == nil {
		rt.listeners = make(map[string]*netListenerHandle)
	}
	rt.listeners[id] = h
	rt.mu.Unlock()
	return h
}

func (rt *runtimeLifecycle) ListListeners() []ListenerInfo {
	if rt == nil {
		return nil
	}
	rt.mu.Lock()
	out := make([]ListenerInfo, 0, len(rt.listeners))
	for _, h := range rt.listeners {
		if !h.isClosed() {
			out = append(out, ListenerInfo{ID: h.id, Kind: h.kind, Addr: h.addr})
		}
	}
	rt.mu.Unlock()
	slices.SortFunc(out, func(a, b ListenerInfo) int {
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func (rt *runtimeLifecycle) ActiveListenerCount() int {
	return len(rt.ListListeners())
}

func (rt *runtimeLifecycle) ActiveWorkerCount() int64 {
	if rt == nil {
		return 0
	}
	return rt.activeWorkers.Load()
}

func (rt *runtimeLifecycle) closeListener(id string) {
	if rt == nil || id == "" {
		return
	}
	rt.mu.Lock()
	h, ok := rt.listeners[id]
	if ok {
		delete(rt.listeners, id)
	}
	rt.mu.Unlock()
	if ok {
		h.close()
	}
}

func (rt *runtimeLifecycle) registerConn(conn net.Conn) *netConnHandle {
	if rt == nil || conn == nil {
		return nil
	}
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		_ = conn.Close()
		return nil
	}
	rt.netSeq++
	id := fmt.Sprintf("conn-%d", rt.netSeq)
	h := &netConnHandle{
		id:     id,
		conn:   conn,
		reader: bufio.NewReader(conn),
	}
	if rt.conns == nil {
		rt.conns = make(map[string]*netConnHandle)
	}
	rt.conns[id] = h
	rt.mu.Unlock()
	return h
}

func (rt *runtimeLifecycle) getConn(id string) (*netConnHandle, bool) {
	if rt == nil || id == "" {
		return nil, false
	}
	rt.mu.Lock()
	h, ok := rt.conns[id]
	rt.mu.Unlock()
	return h, ok
}

func (rt *runtimeLifecycle) closeConn(id string) {
	if rt == nil || id == "" {
		return
	}
	rt.mu.Lock()
	h, ok := rt.conns[id]
	if ok {
		delete(rt.conns, id)
	}
	rt.mu.Unlock()
	if ok {
		h.close()
	}
}

func (rt *runtimeLifecycle) setBGMCancel(cancel context.CancelFunc) {
	if rt == nil {
		if cancel != nil {
			cancel()
		}
		return
	}
	rt.bgmMu.Lock()
	old := rt.bgmCancel
	rt.bgmCancel = cancel
	rt.bgmMu.Unlock()
	if old != nil {
		old()
	}
}

func (rt *runtimeLifecycle) stopBGM() {
	if rt == nil {
		return
	}
	rt.bgmMu.Lock()
	old := rt.bgmCancel
	rt.bgmCancel = nil
	rt.bgmMu.Unlock()
	if old != nil {
		old()
	}
}

func (rt *runtimeLifecycle) abort() {
	if rt == nil {
		return
	}
	rt.stopBGM()
	rt.mu.Lock()
	rt.closed = true
	inboxes := make([]*InboxValue, len(rt.inboxes))
	copy(inboxes, rt.inboxes)
	listeners := make([]*netListenerHandle, 0, len(rt.listeners))
	for _, h := range rt.listeners {
		listeners = append(listeners, h)
	}
	rt.listeners = make(map[string]*netListenerHandle)
	conns := make([]*netConnHandle, 0, len(rt.conns))
	for _, h := range rt.conns {
		conns = append(conns, h)
	}
	rt.conns = make(map[string]*netConnHandle)
	rt.mu.Unlock()

	rt.cancel()
	for _, ib := range inboxes {
		ib.Close()
	}
	for _, h := range listeners {
		h.close()
	}
	for _, h := range conns {
		h.close()
	}

	rt.screenMu.Lock()
	sess := rt.activeScreen
	rt.activeScreen = nil
	rt.screenMu.Unlock()
	if sess != nil {
		sess.close()
	}
}

func (rt *runtimeLifecycle) waitWorkers() error {
	if rt == nil {
		return nil
	}
	rt.wg.Wait()
	return rt.getErr()
}

func (ev *Evaluator) ctx() context.Context {
	if ev != nil && ev.rt != nil && ev.rt.ctx != nil {
		return ev.rt.ctx
	}
	return context.Background()
}

// WaitWorkers blocks until all spawned background workers complete, returning the first worker error if any.
func (ev *Evaluator) WaitWorkers() error {
	if ev == nil || ev.rt == nil {
		return nil
	}
	return ev.rt.waitWorkers()
}

func (ev *Evaluator) evalInboxExpr(e *InboxExpr) (*InboxValue, error) {
	if e.ElemType == "csv" || e.ElemType == "bytes" {
		return nil, newError(
			"TypeError",
			e.TypeLine,
			e.TypeCol,
			ev.source,
			fmt.Sprintf("Type %q cannot be used with 'inbox of'", e.ElemType),
			"Use 'text', 'number', a 'def' record, or a union type.",
		)
	}
	if e.ElemType != "number" && e.ElemType != "text" {
		protoVal, ok := lookupTypeInEnv(ev.global, e.ElemType)
		if !ok {
			return nil, newError(
				"TypeError",
				e.TypeLine,
				e.TypeCol,
				ev.source,
				fmt.Sprintf("Unknown type %q in 'inbox of %s'", e.ElemType, e.ElemType),
				"Use 'text', 'number', a defined 'def' record, or a union type.",
			)
		}
		_, isRec := protoVal.(*RecordValue)
		_, isUnion := protoVal.(*UnionValue)
		if !isRec && !isUnion {
			return nil, newError(
				"TypeError",
				e.TypeLine,
				e.TypeCol,
				ev.source,
				fmt.Sprintf("%q is not a 'def' record or union type", e.ElemType),
				"Use 'text', 'number', a defined 'def' record, or a union type.",
			)
		}
	}
	ib := newInboxValue(e.ElemType)
	if ev.rt != nil {
		ev.rt.registerInbox(ib)
	}
	return ib, nil
}

func clearSwarmWorkerFlag(ev *Evaluator) {
	if ev == nil {
		return
	}
	ev.inSwarmWorker = false
	for _, modEv := range ev.modules {
		clearSwarmWorkerFlag(modEv)
	}
}

func (ev *Evaluator) execSpawnStmt(s *SpawnStmt, env *Env) (Value, *reportSignal, error) {
	if ev.inSwarmWorker {
		return nil, nil, newError(
			"RuntimeError",
			s.Line,
			s.Col,
			ev.source,
			"'spawn' cannot be used inside 'swarm over'; 'swarm over' already runs iterations in parallel",
			"Move 'spawn' outside 'swarm over' or use top-level inbox pipelines.",
		)
	}
	args := make([]Value, len(s.Call.Args))
	seen := make(map[any]bool)
	for i, a := range s.Call.Args {
		v, err := ev.EvalExpr(a, env)
		if err != nil {
			return nil, nil, err
		}
		if err := ev.checkNotConditionValue(v, s.Line, s.Col); err != nil {
			return nil, nil, err
		}
		freezeValueForParallel(v, seen)
		args[i] = v
	}
	freezeEnvForParallel(env, seen)

	worker := ev.forkWorker(ev.out)
	clearSwarmWorkerFlag(worker)

	target := worker
	if s.Call.Module != "" {
		modEv, ok := worker.modules[s.Call.Module]
		if !ok {
			return nil, nil, newError("RuntimeError", s.Line, s.Col, ev.source, fmt.Sprintf("Unknown module %q", s.Call.Module), "")
		}
		target = modEv
	}

	if ev.rt == nil {
		ev.rt = newRuntimeLifecycle()
	}
	for {
		cur := ev.rt.activeWorkers.Load()
		if cur >= maxActiveSpawnWorkers {
			return nil, nil, newError(
				"RuntimeError",
				s.Line,
				s.Col,
				ev.source,
				fmt.Sprintf("Too many concurrent 'spawn' workers (limit %d)", maxActiveSpawnWorkers),
				"Use a bounded worker pool reading from a shared inbox instead of spawning unbounded workers.",
			)
		}
		if ev.rt.activeWorkers.CompareAndSwap(cur, cur+1) {
			break
		}
	}
	ev.rt.wg.Add(1)
	isModCall := s.Call.Module != ""
	go func() {
		defer ev.rt.wg.Done()
		defer ev.rt.activeWorkers.Add(-1)
		defer func() {
			if r := recover(); r != nil {
				ev.rt.recordError(fmt.Errorf("worker panic: %v", r))
			}
		}()
		var err error
		if isModCall {
			_, err = target.callModuleFunction(s.Call.Callee, args, s.Line, s.Col)
		} else {
			_, err = target.callFunction(s.Call.Callee, args, s.Line, s.Col)
		}
		if err != nil {
			ev.rt.recordError(err)
		}
	}()
	return nil, nil, nil
}

var errTakeClosed = errors.New("inbox closed and empty")

// takeClosedError ends the enclosing loop; anywhere else it surfaces as its RuntimeError.
type takeClosedError struct{ *EaseError }

func (takeClosedError) Is(target error) bool { return target == errTakeClosed }

func (e takeClosedError) Unwrap() error { return e.EaseError }

func (ev *Evaluator) newTakeClosedError(e *TakeExpr) error {
	easeErr := newError(
		"RuntimeError",
		e.Line,
		e.Col,
		ev.source,
		"Cannot 'take' from a closed, empty inbox",
		"Read with 'take' inside a 'loop' to stop when the inbox closes, or give a fallback: take <inbox> or <value>.",
	)
	// Set here so withErrorFile keeps the wrapper that loops match on.
	easeErr.File = ev.errorFileLabel()
	return takeClosedError{easeErr}
}

func (ev *Evaluator) evalTakeExpr(e *TakeExpr, env *Env) (Value, error) {
	ib, err := ev.evalTakeInbox(e, env)
	if err != nil {
		return nil, err
	}
	if e.Fallback != nil {
		if item, hasItem := ib.TryRecv(); hasItem {
			return item, nil
		}
		return ev.EvalExpr(e.Fallback, env)
	}
	return ev.takeBlocking(e, ib)
}

func (ev *Evaluator) evalTakeInbox(e *TakeExpr, env *Env) (*InboxValue, error) {
	inboxVal, err := ev.EvalExpr(e.Inbox, env)
	if err != nil {
		return nil, err
	}
	if err := ev.checkNotConditionValue(inboxVal, e.Line, e.Col); err != nil {
		return nil, err
	}
	ib, ok := inboxVal.(*InboxValue)
	if !ok {
		return nil, newError(
			"TypeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("'take' requires an inbox, got %s", TypeName(inboxVal)),
			"Create an inbox with 'ch = inbox of <type>' first.",
		)
	}
	return ib, nil
}

func (ev *Evaluator) takeBlocking(e *TakeExpr, ib *InboxValue) (Value, error) {
	item, hasItem, recvErr := ib.Recv(ev.ctx())
	if recvErr != nil {
		if workerErr := ev.rt.getErr(); workerErr != nil {
			return nil, workerErr
		}
		return nil, newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			"Inbox 'take' cancelled during shutdown",
			"The program ended while 'take' was waiting; close the inbox once all producers are done so readers finish first.",
		)
	}
	if !hasItem {
		return nil, ev.newTakeClosedError(e)
	}
	return item, nil
}
