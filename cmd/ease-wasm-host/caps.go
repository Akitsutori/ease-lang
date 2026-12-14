package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type hostCapPolicy struct {
	Enforce       bool     `json:"enforce"`
	AllowAllRead  bool     `json:"allow_all_read,omitempty"`
	AllowRead     []string `json:"allow_read,omitempty"`
	AllowAllWrite bool     `json:"allow_all_write,omitempty"`
	AllowWrite    []string `json:"allow_write,omitempty"`
	AllowAllRun   bool     `json:"allow_all_run,omitempty"`
	AllowRun      []string `json:"allow_run,omitempty"`
	AllowEnv      bool     `json:"allow_env,omitempty"`
	AllowUI       bool     `json:"allow_ui,omitempty"`
	AllowMedia    bool     `json:"allow_media,omitempty"`
}

func loadHostCapPolicyFromEnv(getenv func(string) string) (hostCapPolicy, error) {
	if getenv == nil {
		return hostCapPolicy{}, nil
	}
	raw := strings.TrimSpace(getenv("EASE_CAPS"))
	if raw == "" {
		return hostCapPolicy{}, nil
	}
	return parseHostCapJSON(raw)
}

func parseHostCapJSON(raw string) (hostCapPolicy, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
		return hostCapPolicy{Enforce: true}, fmt.Errorf("invalid EASE_CAPS policy: expected JSON object")
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	var p hostCapPolicy
	for inner != "" {
		var key string
		var ok bool
		key, inner, ok = consumeJSONString(inner)
		if !ok {
			return hostCapPolicy{Enforce: true}, fmt.Errorf("invalid EASE_CAPS policy key")
		}
		inner = strings.TrimSpace(inner)
		if !strings.HasPrefix(inner, ":") {
			return hostCapPolicy{Enforce: true}, fmt.Errorf("invalid EASE_CAPS policy syntax")
		}
		inner = strings.TrimSpace(inner[1:])
		var err error
		inner, err = applyHostCapJSONField(&p, key, inner)
		if err != nil {
			return hostCapPolicy{Enforce: true}, err
		}
		inner = strings.TrimSpace(inner)
		if strings.HasPrefix(inner, ",") {
			inner = strings.TrimSpace(inner[1:])
		} else if inner != "" {
			return hostCapPolicy{Enforce: true}, fmt.Errorf("invalid EASE_CAPS trailing syntax")
		}
	}
	return p, nil
}

func applyHostCapJSONField(p *hostCapPolicy, key, rest string) (string, error) {
	switch key {
	case "enforce", "allow_all_read", "allow_all_write", "allow_all_run", "allow_env", "allow_ui", "allow_media":
		b, next, ok := consumeJSONBool(rest)
		if !ok {
			return "", fmt.Errorf("invalid boolean for EASE_CAPS.%s", key)
		}
		switch key {
		case "enforce":
			p.Enforce = b
		case "allow_all_read":
			p.AllowAllRead = b
		case "allow_all_write":
			p.AllowAllWrite = b
		case "allow_all_run":
			p.AllowAllRun = b
		case "allow_env":
			p.AllowEnv = b
		case "allow_ui":
			p.AllowUI = b
		case "allow_media":
			p.AllowMedia = b
		}
		return next, nil
	case "allow_read", "allow_write", "allow_run":
		arr, next, ok := consumeJSONStringArray(rest)
		if !ok {
			return "", fmt.Errorf("invalid string array for EASE_CAPS.%s", key)
		}
		switch key {
		case "allow_read":
			p.AllowRead = arr
		case "allow_write":
			p.AllowWrite = arr
		case "allow_run":
			p.AllowRun = arr
		}
		return next, nil
	default:
		return "", fmt.Errorf("unknown EASE_CAPS key %q", key)
	}
}

func consumeJSONBool(s string) (bool, string, bool) {
	if after, ok := strings.CutPrefix(s, "true"); ok {
		return true, after, true
	}
	if after, ok := strings.CutPrefix(s, "false"); ok {
		return false, after, true
	}
	return false, s, false
}

func consumeJSONString(s string) (string, string, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "\"") {
		return "", s, false
	}
	var b strings.Builder
	escaped := false
	for i := 1; i < len(s); i++ {
		ch := s[i]
		if escaped {
			b.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			return b.String(), s[i+1:], true
		}
		b.WriteByte(ch)
	}
	return "", s, false
}

func consumeJSONStringArray(s string) ([]string, string, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "[") {
		return nil, s, false
	}
	rest := strings.TrimSpace(s[1:])
	var out []string
	if after, ok := strings.CutPrefix(rest, "]"); ok {
		return out, after, true
	}
	for {
		item, next, ok := consumeJSONString(rest)
		if !ok {
			return nil, s, false
		}
		out = append(out, item)
		rest = strings.TrimSpace(next)
		if after, ok := strings.CutPrefix(rest, "]"); ok {
			return out, after, true
		}
		if after, ok := strings.CutPrefix(rest, ","); ok {
			rest = strings.TrimSpace(after)
			continue
		}
		return nil, s, false
	}
}

func resolveHostPathWithSymlinks(rawPath string) (string, error) {
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved), nil
	}
	cur := abs
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs), nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, resolved)
			for _, seg := range slices.Backward(tail) {
				parts = append(parts, seg)
			}
			return filepath.Clean(filepath.Join(parts...)), nil
		}
	}
}

func isHostPathWithin(targetResolved, allowedResolved string) bool {
	if runtime.GOOS == "windows" {
		rel, err := filepath.Rel(strings.ToLower(allowedResolved), strings.ToLower(targetResolved))
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
	rel, err := filepath.Rel(allowedResolved, targetResolved)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (p hostCapPolicy) checkPath(kind, rawPath string) error {
	if !p.Enforce {
		return nil
	}
	allowAll := p.AllowAllRead
	allowed := p.AllowRead
	if kind == "fs-write" {
		allowAll = p.AllowAllWrite
		allowed = p.AllowWrite
	}
	if allowAll {
		return nil
	}
	if len(allowed) == 0 {
		return fmt.Errorf("capability %s denied for path %q", kind, rawPath)
	}
	targetResolved, err := resolveHostPathWithSymlinks(rawPath)
	if err != nil {
		return fmt.Errorf("capability %s denied for path %q: %v", kind, rawPath, err)
	}
	for _, root := range allowed {
		if strings.TrimSpace(root) == "" {
			continue
		}
		rootResolved, rErr := resolveHostPathWithSymlinks(root)
		if rErr != nil {
			continue
		}
		if isHostPathWithin(targetResolved, rootResolved) {
			return nil
		}
	}
	return fmt.Errorf("capability %s denied for path %q (outside allowed paths)", kind, rawPath)
}

func hasHostPathSep(s string) bool {
	return strings.ContainsRune(s, '/') || strings.ContainsRune(s, '\\')
}

func (p hostCapPolicy) checkRunProgram(program string) error {
	if !p.Enforce || p.AllowAllRun {
		return nil
	}
	if len(p.AllowRun) == 0 {
		return fmt.Errorf("capability sys-exec denied for %q", program)
	}
	progTrim := strings.TrimSpace(program)
	progHasSep := hasHostPathSep(progTrim)
	for _, allowed := range p.AllowRun {
		aTrim := strings.TrimSpace(allowed)
		if aTrim == "" {
			continue
		}
		if !hasHostPathSep(aTrim) {
			if !progHasSep {
				if runtime.GOOS == "windows" {
					if strings.EqualFold(progTrim, aTrim) {
						return nil
					}
				} else if progTrim == aTrim {
					return nil
				}
			}
			continue
		}
		cleanAllowed := filepath.Clean(aTrim)
		cleanProg := filepath.Clean(progTrim)
		if runtime.GOOS == "windows" {
			if strings.EqualFold(cleanProg, cleanAllowed) {
				return nil
			}
		} else if cleanProg == cleanAllowed {
			return nil
		}
	}
	return fmt.Errorf("capability sys-exec denied for %q", program)
}

func (p hostCapPolicy) checkEnv(label string) error {
	if p.Enforce && !p.AllowEnv {
		return fmt.Errorf("capability sys-env denied for %q", label)
	}
	return nil
}

func (p hostCapPolicy) checkUI(label string) error {
	if p.Enforce && !p.AllowUI {
		return fmt.Errorf("capability ui denied for %q", label)
	}
	return nil
}

func (p hostCapPolicy) checkMedia(label string) error {
	if p.Enforce && !p.AllowMedia {
		return fmt.Errorf("capability media denied for %q", label)
	}
	return nil
}
