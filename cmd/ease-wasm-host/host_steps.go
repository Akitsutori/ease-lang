package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tetratelabs/wazero/api"
)

func (s *hostState) stopStepTicker() {
	if s.stepStopCh != nil {
		close(s.stepStopCh)
		s.stepTickWg.Wait()
		s.stepStopCh = nil
	}
}

func (s *hostState) finishStepLine(status string) {
	s.stopStepTicker()
	elapsedMs := max(int64(math.Round(float64(time.Since(s.stepStartTime).Microseconds())/1000.0)), 0)
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	if !s.stepOpen {
		return
	}
	s.stepOpen = false
	finalLine := fmt.Sprintf("%s%s (%dms)", s.stepPrefix, status, elapsedMs)
	if !s.isStdoutTTY || s.stepInterrupted {
		fmt.Fprintf(os.Stdout, "%s\n", finalLine)
	} else {
		pad := ""
		if len(finalLine) < s.stepLastLen {
			pad = strings.Repeat(" ", s.stepLastLen-len(finalLine))
		}
		fmt.Fprintf(os.Stdout, "\r%s%s\n", finalLine, pad)
	}
	s.stepLastLen = 0
	s.stepInterrupted = false
}

func (s *hostState) tickStepLine() {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	if !s.stepOpen {
		return
	}
	ms := max(int64(math.Round(float64(time.Since(s.stepStartTime).Microseconds())/1000.0)), 0)
	line := fmt.Sprintf("%s(%dms)", s.stepPrefix, ms)
	if s.stepInterrupted {
		fmt.Fprint(os.Stdout, line)
		s.stepInterrupted = false
		s.stepLastLen = len(line)
		return
	}
	pad := ""
	if len(line) < s.stepLastLen {
		pad = strings.Repeat(" ", s.stepLastLen-len(line))
	}
	fmt.Fprintf(os.Stdout, "\r%s%s", line, pad)
	s.stepLastLen = len(line)
}

func (s *hostState) formatStepFailure(title string, startLine, failLine uint32, stepLineText, failLineText, detail string) string {
	var b strings.Builder
	locLine := failLine
	if locLine == 0 {
		locLine = startLine
	}
	fmt.Fprintf(&b, "FAIL  step %q (%s:%d)\n", title, s.progLabel, locLine)
	if stepLineText != "" {
		maxLine := max(startLine, locLine)
		width := max(2, len(strconv.Itoa(int(maxLine))))
		fmt.Fprintf(&b, "  %*d | %s\n", width, startLine, stepLineText)
		indent := "    "
		if locLine != startLine && failLineText != "" {
			if locLine-startLine > 1 {
				fmt.Fprintf(&b, "  %*s | %s...\n", width, ".", indent)
			}
			fmt.Fprintf(&b, "  %*d | %s\n", width, locLine, failLineText)
		}
		if detail != "" {
			fmt.Fprintf(&b, "  %*s | %s-> %s\n", width, "", indent, detail)
		}
	} else if detail != "" {
		fmt.Fprintf(&b, "      -> %s\n", detail)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (s *hostState) exitHost(code int) {
	s.hostExited = true
	s.hostExitCode = code
	if s.activeMod != nil {
		_ = s.activeMod.CloseWithExitCode(s.ctx, uint32(code))
	}
}

func (s *hostState) panicHost(msg string) {
	if s.stepOpen {
		title := s.stepTitle
		sLine := s.stepStartLine
		s.finishStepLine("FAILED")
		full := s.formatStepFailure(title, sLine, sLine, "", "", msg)
		s.lastErrMsg = full
		fmt.Fprintln(os.Stderr, full)
		s.exitHost(1)
		return
	}
	full := "RuntimeError: " + msg
	s.lastErrMsg = full
	fmt.Fprintln(os.Stderr, full)
	s.exitHost(1)
}

func (s *hostState) hostStepBegin(_ context.Context, mod api.Module, idx, total, titlePtr, titleLen, startLine uint32) {
	title := readWasmString(mod, titlePtr, titleLen)
	s.stepIdx = idx
	s.stepTotal = total
	s.stepTitle = title
	s.stepStartLine = startLine
	s.stepStartTime = time.Now()
	s.stepPrefix = fmt.Sprintf("==> [%d/%d] %s ... ", s.stepIdx, s.stepTotal, s.stepTitle)
	s.ioMu.Lock()
	s.stepOpen = true
	s.stepInterrupted = false
	s.stepLastLen = 0
	if s.isStdoutTTY {
		fmt.Fprint(os.Stdout, s.stepPrefix)
		s.stepLastLen = len(s.stepPrefix)
	}
	s.ioMu.Unlock()
	if !s.isStdoutTTY {
		return
	}
	s.stepStopCh = make(chan struct{})
	stopCh := s.stepStopCh
	s.stepTickWg.Go(func() {
		defer func() {
			_ = recover()
		}()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				s.tickStepLine()
			}
		}
	})
}

func (s *hostState) hostStepEnd() {
	s.finishStepLine("ok")
}

func (s *hostState) hostStepFail(_ context.Context, mod api.Module, failLine, detailPtr, detailLen, stepLinePtr, stepLineLen, failLinePtr, failLineLen uint32) {
	detail := readWasmString(mod, detailPtr, detailLen)
	stepLineText := readWasmString(mod, stepLinePtr, stepLineLen)
	failLineText := readWasmString(mod, failLinePtr, failLineLen)
	title := s.stepTitle
	sLine := s.stepStartLine
	s.finishStepLine("FAILED")
	full := s.formatStepFailure(title, sLine, failLine, stepLineText, failLineText, detail)
	s.lastErrMsg = full
	fmt.Fprintln(os.Stderr, full)
	s.exitHost(1)
}
