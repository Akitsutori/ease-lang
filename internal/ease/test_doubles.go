package ease

import (
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"
)

type testRuntimeState struct {
	mu         sync.RWMutex
	hasNow     bool
	fixedNow   time.Time
	hasClock   bool
	fixedClock float64
	memfs      *memFS
}

func newTestRuntimeState() *testRuntimeState {
	return &testRuntimeState{}
}

func (ts *testRuntimeState) reset() {
	if ts == nil {
		return
	}
	ts.mu.Lock()
	ts.hasNow = false
	ts.fixedNow = time.Time{}
	ts.hasClock = false
	ts.fixedClock = 0
	ts.memfs = nil
	ts.mu.Unlock()
}

func (ts *testRuntimeState) setNow(iso string) error {
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(iso))
	if err != nil {
		return fmt.Errorf("invalid RFC3339 timestamp %q: %w", iso, err)
	}
	ts.mu.Lock()
	ts.hasNow = true
	ts.fixedNow = parsed.UTC()
	ts.mu.Unlock()
	return nil
}

func (ts *testRuntimeState) setClock(ms float64) error {
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
		return fmt.Errorf("clock requires a non-negative finite number of milliseconds, got %s", FormatValue(ms))
	}
	ts.mu.Lock()
	ts.hasClock = true
	ts.fixedClock = ms
	ts.mu.Unlock()
	return nil
}

func (ts *testRuntimeState) advance(ms float64) error {
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
		return fmt.Errorf("advance requires a non-negative finite number of milliseconds, got %s", FormatValue(ms))
	}
	ts.mu.Lock()
	if ts.hasNow {
		ts.fixedNow = ts.fixedNow.Add(time.Duration(ms * float64(time.Millisecond)))
	}
	if ts.hasClock {
		ts.fixedClock += ms
	}
	ts.mu.Unlock()
	return nil
}

func (ts *testRuntimeState) enableMemFS(now time.Time) {
	ts.mu.Lock()
	ts.memfs = newMemFS(now)
	ts.mu.Unlock()
}

func (ts *testRuntimeState) now() (time.Time, bool) {
	if ts == nil {
		return time.Time{}, false
	}
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.fixedNow, ts.hasNow
}

func (ts *testRuntimeState) clock() (float64, bool) {
	if ts == nil {
		return 0, false
	}
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.fixedClock, ts.hasClock
}

func (ts *testRuntimeState) hasVirtualTime() bool {
	if ts == nil {
		return false
	}
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.hasNow || ts.hasClock
}

func (ts *testRuntimeState) fs() *memFS {
	if ts == nil {
		return nil
	}
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.memfs
}

type memFile struct {
	data    []byte
	modTime time.Time
}

type memFS struct {
	mu    sync.RWMutex
	dirs  map[string]time.Time
	files map[string]*memFile
}

func newMemFS(now time.Time) *memFS {
	return &memFS{
		dirs:  map[string]time.Time{"/": now.UTC()},
		files: make(map[string]*memFile),
	}
}

func normalizeMemPath(p string) string {
	s := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	cleaned := path.Clean(s)
	if !strings.HasPrefix(cleaned, "/") {
		return "/" + cleaned
	}
	return cleaned
}

func (m *memFS) readFile(rawPath string) (data []byte, isDir bool, err error) {
	p := normalizeMemPath(rawPath)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.dirs[p]; ok {
		return nil, true, fmt.Errorf("is a directory")
	}
	f, ok := m.files[p]
	if !ok {
		return nil, false, fmt.Errorf("no such file or directory")
	}
	return slices.Clone(f.data), false, nil
}

func (m *memFS) writeFile(rawPath string, data []byte, now time.Time) error {
	p := normalizeMemPath(rawPath)
	parent := path.Dir(p)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, isDir := m.dirs[p]; isDir {
		return fmt.Errorf("is a directory")
	}
	if _, hasParent := m.dirs[parent]; !hasParent {
		return fmt.Errorf("parent directory %q does not exist", parent)
	}
	m.files[p] = &memFile{
		data:    slices.Clone(data),
		modTime: now.UTC(),
	}
	return nil
}

func (m *memFS) stat(rawPath string) (kind string, size int64, mod time.Time) {
	p := normalizeMemPath(rawPath)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if modT, ok := m.dirs[p]; ok {
		return "dir", 0, modT
	}
	if f, ok := m.files[p]; ok {
		return "file", int64(len(f.data)), f.modTime
	}
	return "missing", 0, time.Time{}
}

func (m *memFS) list(rawDir string) ([]string, error) {
	dir := normalizeMemPath(rawDir)
	m.mu.RLock()
	defer m.mu.RUnlock()
	if _, ok := m.files[dir]; ok {
		return nil, fmt.Errorf("not a directory")
	}
	if _, ok := m.dirs[dir]; !ok {
		return nil, fmt.Errorf("no such directory")
	}
	prefix := dir
	if prefix != "/" {
		prefix += "/"
	}
	var names []string
	for d := range m.dirs {
		if d == dir || !strings.HasPrefix(d, prefix) {
			continue
		}
		rest := strings.TrimPrefix(d, prefix)
		if !strings.Contains(rest, "/") {
			names = append(names, norm.NFC.String(rest))
		}
	}
	for f := range m.files {
		if !strings.HasPrefix(f, prefix) {
			continue
		}
		rest := strings.TrimPrefix(f, prefix)
		if !strings.Contains(rest, "/") {
			names = append(names, norm.NFC.String(rest))
		}
	}
	slices.Sort(names)
	return names, nil
}

func (m *memFS) mkdirAll(rawDir string, now time.Time) error {
	dir := normalizeMemPath(rawDir)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, isFile := m.files[dir]; isFile {
		return fmt.Errorf("file exists at %q", dir)
	}
	parts := strings.Split(strings.TrimPrefix(dir, "/"), "/")
	var curBuf strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		curBuf.WriteByte('/')
		curBuf.WriteString(part)
		cur := curBuf.String()
		if _, isFile := m.files[cur]; isFile {
			return fmt.Errorf("not a directory: %q", cur)
		}
		if _, exists := m.dirs[cur]; !exists {
			m.dirs[cur] = now.UTC()
		}
	}
	return nil
}

func (m *memFS) removeAll(rawPath string) {
	p := normalizeMemPath(rawPath)
	if p == "/" {
		return
	}
	prefix := p + "/"
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, p)
	delete(m.dirs, p)
	for f := range m.files {
		if strings.HasPrefix(f, prefix) {
			delete(m.files, f)
		}
	}
	for d := range m.dirs {
		if strings.HasPrefix(d, prefix) {
			delete(m.dirs, d)
		}
	}
}

func (m *memFS) copyFile(rawSrc, rawDst string, now time.Time) error {
	src := normalizeMemPath(rawSrc)
	dst := normalizeMemPath(rawDst)
	dstParent := path.Dir(dst)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, isDir := m.dirs[src]; isDir {
		return fmt.Errorf("cannot copy directory %q", rawSrc)
	}
	srcFile, ok := m.files[src]
	if !ok {
		return fmt.Errorf("source %q does not exist", rawSrc)
	}
	if _, isDir := m.dirs[dst]; isDir {
		return fmt.Errorf("destination %q is a directory", rawDst)
	}
	if _, hasParent := m.dirs[dstParent]; !hasParent {
		return fmt.Errorf("destination parent %q does not exist", dstParent)
	}
	m.files[dst] = &memFile{
		data:    slices.Clone(srcFile.data),
		modTime: now.UTC(),
	}
	return nil
}

func (m *memFS) movePath(rawSrc, rawDst string, now time.Time) error {
	src := normalizeMemPath(rawSrc)
	dst := normalizeMemPath(rawDst)
	dstParent := path.Dir(dst)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, hasParent := m.dirs[dstParent]; !hasParent {
		return fmt.Errorf("destination parent %q does not exist", dstParent)
	}
	if f, isFile := m.files[src]; isFile {
		if _, isDir := m.dirs[dst]; isDir {
			return fmt.Errorf("cannot overwrite directory %q with file", rawDst)
		}
		delete(m.files, src)
		m.files[dst] = &memFile{data: f.data, modTime: now.UTC()}
		return nil
	}
	if dMod, isDir := m.dirs[src]; isDir {
		if _, isFile := m.files[dst]; isFile {
			return fmt.Errorf("cannot overwrite file %q with directory", rawDst)
		}
		srcPrefix := src + "/"
		delete(m.dirs, src)
		m.dirs[dst] = dMod
		for d, mt := range m.dirs {
			if strings.HasPrefix(d, srcPrefix) {
				delete(m.dirs, d)
				m.dirs[dst+"/"+strings.TrimPrefix(d, srcPrefix)] = mt
			}
		}
		for f, mf := range m.files {
			if strings.HasPrefix(f, srcPrefix) {
				delete(m.files, f)
				m.files[dst+"/"+strings.TrimPrefix(f, srcPrefix)] = mf
			}
		}
		return nil
	}
	return fmt.Errorf("source %q does not exist", rawSrc)
}

func (m *memFS) appendFile(rawPath string, content []byte, now time.Time) error {
	p := normalizeMemPath(rawPath)
	parent := path.Dir(p)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, isDir := m.dirs[p]; isDir {
		return fmt.Errorf("is a directory")
	}
	if _, hasParent := m.dirs[parent]; !hasParent {
		return fmt.Errorf("parent directory %q does not exist", parent)
	}
	if existing, ok := m.files[p]; ok {
		existing.data = append(existing.data, content...)
		existing.modTime = now.UTC()
		return nil
	}
	m.files[p] = &memFile{
		data:    slices.Clone(content),
		modTime: now.UTC(),
	}
	return nil
}

func (ev *Evaluator) activeMemFS() *memFS {
	if ev == nil || ev.testState == nil {
		return nil
	}
	return ev.testState.fs()
}

func (ev *Evaluator) currentNow() time.Time {
	if ev != nil && ev.testState != nil {
		if t, ok := ev.testState.now(); ok {
			return t
		}
	}
	if ev != nil && ev.nowFunc != nil {
		return ev.nowFunc().UTC()
	}
	return time.Now().UTC()
}

func (ev *Evaluator) execTestSetNow(args []Value, line, col int) error {
	iso, ok := args[0].(string)
	if !ok {
		return newError("TypeError", line, col, ev.source, fmt.Sprintf("testing:now requires a text RFC3339 timestamp, got %s", TypeName(args[0])), "Example: testing:now \"2026-12-27T10:00:00Z\"")
	}
	if ev.testState == nil {
		ev.testState = newTestRuntimeState()
	}
	if err := ev.testState.setNow(iso); err != nil {
		return newError("RuntimeError", line, col, ev.source, err.Error(), "Pass a valid RFC3339 UTC timestamp, e.g. \"2026-12-27T10:00:00Z\".")
	}
	return nil
}

func (ev *Evaluator) execTestSetClock(args []Value, line, col int) error {
	ms, ok := args[0].(float64)
	if !ok {
		return newError("TypeError", line, col, ev.source, fmt.Sprintf("testing:clock requires a number of milliseconds, got %s", TypeName(args[0])), "Example: testing:clock 1000")
	}
	if ev.testState == nil {
		ev.testState = newTestRuntimeState()
	}
	if err := ev.testState.setClock(ms); err != nil {
		return newError("RuntimeError", line, col, ev.source, err.Error(), "Pass a non-negative finite number of milliseconds.")
	}
	return nil
}

func (ev *Evaluator) execTestAdvance(args []Value, line, col int) error {
	ms, ok := args[0].(float64)
	if !ok {
		return newError("TypeError", line, col, ev.source, fmt.Sprintf("testing:advance requires a number of milliseconds, got %s", TypeName(args[0])), "Example: testing:advance 500")
	}
	if ev.testState == nil {
		ev.testState = newTestRuntimeState()
	}
	if err := ev.testState.advance(ms); err != nil {
		return newError("RuntimeError", line, col, ev.source, err.Error(), "Pass a non-negative finite number of milliseconds.")
	}
	return nil
}

func (ev *Evaluator) execTestEnableMemFS() {
	if ev.testState == nil {
		ev.testState = newTestRuntimeState()
	}
	ev.testState.enableMemFS(ev.currentNow())
}
