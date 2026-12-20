// Package llama starts one llama-server at a time and talks to its OpenAI-compatible API.
// The GPU has 16 GB, so every start goes through an exclusive lock (see gpu.go).
package llama

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ServerConfig describes one llama-server launch.
type ServerConfig struct {
	Bin          string
	HFHome       string
	Model        string // Hugging Face spec, e.g. unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS
	Port         int
	CtxSize      int
	KVQuant      string
	ReasoningOff bool
	Budget       int  // thinking budget, ignored when ReasoningOff
	GPULayers    int  // -1 = llama-server default
	MTP          bool // enable PrismML built-in MTP speculative decoding + Flash Attention
	Offline      bool
	LogPath      string
}

// Server is a running llama-server holding the GPU lock.
type Server struct {
	URL  string
	cmd  *exec.Cmd
	log  *os.File
	lock *GPULock
}

// Args returns the llama-server command line for cfg.
func (cfg ServerConfig) Args() []string {
	modelFlag := "-hf"
	if strings.HasSuffix(strings.ToLower(cfg.Model), ".gguf") {
		modelFlag = "-m"
	}
	args := []string{
		modelFlag, cfg.Model,
		"--port", strconv.Itoa(cfg.Port),
		"-c", strconv.Itoa(cfg.CtxSize),
		"-ctk", cfg.KVQuant,
		"-ctv", cfg.KVQuant,
	}
	if cfg.ReasoningOff {
		args = append(args, "--reasoning", "off")
	} else {
		args = append(args, "--reasoning", "on", "--reasoning-format", "deepseek", "--reasoning-budget", strconv.Itoa(cfg.Budget))
	}
	if cfg.GPULayers >= 0 {
		args = append(args, "-ngl", strconv.Itoa(cfg.GPULayers))
	}
	if cfg.MTP {
		args = append(args, "-fa", "on", "--spec-type", "draft-mtp", "--spec-draft-n-max", "2")
	}
	if cfg.Offline {
		args = append(args, "--offline")
	}
	return args
}

// Start takes the GPU lock, refuses to start while another llama-server holds GPU memory,
// launches the server and waits until /health answers.
func Start(cfg ServerConfig, healthTimeout time.Duration) (*Server, error) {
	lock, err := AcquireGPULock()
	if err != nil {
		return nil, err
	}
	if err = ensureNoOtherLlama(); err != nil {
		lock.Release()
		return nil, err
	}
	srv, err := launch(cfg, lock)
	if err != nil {
		lock.Release()
		return nil, err
	}
	if err := srv.waitHealthy(healthTimeout); err != nil {
		srv.Stop()
		return nil, fmt.Errorf("llama-server not healthy (log: %s): %w", cfg.LogPath, err)
	}
	return srv, nil
}

func launch(cfg ServerConfig, lock *GPULock) (*Server, error) {
	logFile, err := os.Create(cfg.LogPath)
	if err != nil {
		return nil, fmt.Errorf("create server log: %w", err)
	}
	cmd := exec.Command(cfg.Bin, cfg.Args()...)
	cmd.Env = append(os.Environ(), "HF_HOME="+cfg.HFHome)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, fmt.Errorf("start llama-server: %w", err)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d", cfg.Port)
	return &Server{URL: url, cmd: cmd, log: logFile, lock: lock}, nil
}

func (s *Server) waitHealthy(timeout time.Duration) error {
	exited := make(chan error, 1)
	go func() { exited <- s.cmd.Wait() }()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			s.cmd = nil
			return fmt.Errorf("llama-server exited early: %v", err)
		default:
		}
		if resp, err := client.Get(s.URL + "/health"); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("no /health after %s", timeout)
}

// Stop kills the server, waits until its GPU memory is released and frees the lock.
func (s *Server) Stop() {
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		time.Sleep(time.Second)
	}
	_ = s.log.Close()
	waitGPUReleased(30 * time.Second)
	s.lock.Release()
}
