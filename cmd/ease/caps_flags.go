package main

import (
	"ease-lang/internal/ease"
	"strings"
)

func splitCapList(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseCapabilityFlags(args []string) (ease.CapabilityPolicy, []string) {
	var policy ease.CapabilityPolicy
	allowAllFlag := false
	sandboxExplicit := false
	anyCapFlag := false
	remaining := make([]string, 0, len(args))
	afterDashDash := false

	for _, a := range args {
		if afterDashDash {
			remaining = append(remaining, a)
			continue
		}
		if a == "--" {
			afterDashDash = true
			remaining = append(remaining, a)
			continue
		}
		switch {
		case a == "--sandbox":
			sandboxExplicit = true
			anyCapFlag = true
		case a == "--allow-all":
			allowAllFlag = true
			policy.AllowAllRead = true
			policy.AllowAllWrite = true
			policy.AllowAllNet = true
			policy.AllowAllRun = true
			policy.AllowEnv = true
			policy.AllowUI = true
			policy.AllowMedia = true
		case a == "--allow-read":
			anyCapFlag = true
			policy.AllowAllRead = true
		case strings.HasPrefix(a, "--allow-read="):
			anyCapFlag = true
			policy.AllowRead = append(policy.AllowRead, splitCapList(strings.TrimPrefix(a, "--allow-read="))...)
		case a == "--allow-write":
			anyCapFlag = true
			policy.AllowAllWrite = true
		case strings.HasPrefix(a, "--allow-write="):
			anyCapFlag = true
			policy.AllowWrite = append(policy.AllowWrite, splitCapList(strings.TrimPrefix(a, "--allow-write="))...)
		case a == "--allow-net":
			anyCapFlag = true
			policy.AllowAllNet = true
		case strings.HasPrefix(a, "--allow-net="):
			anyCapFlag = true
			policy.AllowNet = append(policy.AllowNet, splitCapList(strings.TrimPrefix(a, "--allow-net="))...)
		case a == "--allow-run":
			anyCapFlag = true
			policy.AllowAllRun = true
		case strings.HasPrefix(a, "--allow-run="):
			anyCapFlag = true
			policy.AllowRun = append(policy.AllowRun, splitCapList(strings.TrimPrefix(a, "--allow-run="))...)
		case a == "--allow-env":
			anyCapFlag = true
			policy.AllowEnv = true
		case a == "--allow-ui":
			anyCapFlag = true
			policy.AllowUI = true
		case a == "--allow-media":
			anyCapFlag = true
			policy.AllowMedia = true
		default:
			remaining = append(remaining, a)
		}
	}

	if allowAllFlag && !sandboxExplicit {
		policy.Enforce = false
	} else if anyCapFlag {
		policy.Enforce = true
	}
	return policy, remaining
}
