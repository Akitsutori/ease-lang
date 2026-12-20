package llama

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// GPULock is an exclusive lock file: only one local model may use the 16 GB GPU at a time.
type GPULock struct{ path string }

// lockPath is shared by every runner on this machine; tests point it elsewhere.
var lockPath = filepath.Join(os.TempDir(), "ease-llama-gpu.lock")

// AcquireGPULock fails fast when another runner holds the lock. A lock whose process no
// longer exists is stale and is taken over.
func AcquireGPULock() (*GPULock, error) {
	path := lockPath
	for range 2 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d", os.Getpid())
			_ = f.Close()
			return &GPULock{path: path}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if holder, alive := lockHolder(path); alive {
			return nil, fmt.Errorf("GPU busy: process %d holds %s; wait for it to finish", holder, path)
		}
		_ = os.Remove(path)
	}
	return nil, fmt.Errorf("could not take GPU lock %s", path)
}

func lockHolder(path string) (int, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, false
	}
	return pid, processAlive(pid)
}

func processAlive(pid int) bool {
	out, err := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/NH").Output()
	return err == nil && strings.Contains(string(out), strconv.Itoa(pid))
}

// Release removes the lock file.
func (l *GPULock) Release() {
	if l != nil {
		_ = os.Remove(l.path)
	}
}

// gpuApps lists processes holding GPU memory, as reported by nvidia-smi.
func gpuApps() ([]string, error) {
	out, err := exec.Command("nvidia-smi", "--query-compute-apps=pid,process_name,used_memory", "--format=csv,noheader").Output()
	if err != nil {
		return nil, fmt.Errorf("nvidia-smi: %w", err)
	}
	var apps []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			apps = append(apps, line)
		}
	}
	return apps, nil
}

// ensureNoOtherLlama refuses to start when a llama-server we did not start holds GPU memory.
// It never stops foreign processes.
func ensureNoOtherLlama() error {
	apps, err := gpuApps()
	if err != nil {
		return err
	}
	for _, app := range apps {
		if strings.Contains(strings.ToLower(app), "llama") {
			return fmt.Errorf("another llama process holds GPU memory: %s", app)
		}
	}
	return nil
}

func waitGPUReleased(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ensureNoOtherLlama() == nil {
			return
		}
		time.Sleep(time.Second)
	}
}

// UsedVRAMMiB returns the GPU memory in use, for recording what a configuration needs.
func UsedVRAMMiB() (int, error) {
	out, err := exec.Command("nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0, fmt.Errorf("nvidia-smi: %w", err)
	}
	first := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return strconv.Atoi(first)
}
