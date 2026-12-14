package ease

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// CapabilityPolicy controls sandbox permissions for side-effecting built-ins.
// The zero value (Enforce == false) allows all operations for backward compatibility.
type CapabilityPolicy struct {
	Enforce       bool     `json:"enforce"`
	AllowAllRead  bool     `json:"allow_all_read,omitempty"`
	AllowRead     []string `json:"allow_read,omitempty"`
	AllowAllWrite bool     `json:"allow_all_write,omitempty"`
	AllowWrite    []string `json:"allow_write,omitempty"`
	AllowAllNet   bool     `json:"allow_all_net,omitempty"`
	AllowNet      []string `json:"allow_net,omitempty"`
	AllowAllRun   bool     `json:"allow_all_run,omitempty"`
	AllowRun      []string `json:"allow_run,omitempty"`
	AllowEnv      bool     `json:"allow_env,omitempty"`
	AllowUI       bool     `json:"allow_ui,omitempty"`
	AllowMedia    bool     `json:"allow_media,omitempty"`
}

// AllowAllPolicy returns a policy with enforcement disabled.
func AllowAllPolicy() CapabilityPolicy {
	return CapabilityPolicy{Enforce: false}
}

// StrictSandboxPolicy returns a default-deny policy allowing only CapPure operations.
func StrictSandboxPolicy() CapabilityPolicy {
	return CapabilityPolicy{Enforce: true}
}

func (p CapabilityPolicy) Clone() CapabilityPolicy {
	out := p
	out.AllowRead = slices.Clone(p.AllowRead)
	out.AllowWrite = slices.Clone(p.AllowWrite)
	out.AllowNet = slices.Clone(p.AllowNet)
	out.AllowRun = slices.Clone(p.AllowRun)
	return out
}

func (p CapabilityPolicy) CheckBuiltin(name string) error {
	if !p.Enforce {
		return nil
	}
	spec, ok := builtinRegistry[name]
	if !ok {
		return nil
	}
	switch spec.Capability {
	case CapPure:
		return nil
	case CapFSRead:
		if !p.AllowAllRead && len(p.AllowRead) == 0 {
			return fmt.Errorf("capability fs-read denied for %q (pass --allow-read)", builtinDisplayName(name, spec))
		}
	case CapFSWrite:
		if !p.AllowAllWrite && len(p.AllowWrite) == 0 {
			return fmt.Errorf("capability fs-write denied for %q (pass --allow-write)", builtinDisplayName(name, spec))
		}
	case CapNet:
		if !p.AllowAllNet && len(p.AllowNet) == 0 {
			return fmt.Errorf("capability net denied for %q (pass --allow-net)", builtinDisplayName(name, spec))
		}
	case CapSysExec:
		if !p.AllowAllRun && len(p.AllowRun) == 0 {
			return fmt.Errorf("capability sys-exec denied for %q (pass --allow-run)", builtinDisplayName(name, spec))
		}
	case CapSysEnv:
		if !p.AllowEnv {
			return fmt.Errorf("capability sys-env denied for %q (pass --allow-env)", builtinDisplayName(name, spec))
		}
	case CapUI:
		if !p.AllowUI {
			return fmt.Errorf("capability ui denied for %q (pass --allow-ui)", builtinDisplayName(name, spec))
		}
	case CapMedia:
		if !p.AllowMedia {
			return fmt.Errorf("capability media denied for %q (pass --allow-media)", builtinDisplayName(name, spec))
		}
	}
	return nil
}

func builtinDisplayName(name string, spec builtinSpec) string {
	if spec.InternalHint != "" {
		return spec.InternalHint
	}
	return name
}

func resolvePathWithSymlinks(rawPath string) (string, error) {
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved), nil
	}
	// Walk up to the longest existing ancestor so non-existent targets (e.g. `save`)
	// still resolve symlinks on their parent directories.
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

func isPathWithin(targetResolved, allowedResolved string) bool {
	if runtime.GOOS == "windows" {
		rel, err := filepath.Rel(strings.ToLower(allowedResolved), strings.ToLower(targetResolved))
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
	rel, err := filepath.Rel(allowedResolved, targetResolved)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (p CapabilityPolicy) CheckPath(capKind Capability, rawPath string) error {
	if !p.Enforce {
		return nil
	}
	var allowAll bool
	var allowed []string
	var flagHint string
	switch capKind {
	case CapFSRead:
		allowAll = p.AllowAllRead
		allowed = p.AllowRead
		flagHint = "--allow-read"
	case CapFSWrite:
		allowAll = p.AllowAllWrite
		allowed = p.AllowWrite
		flagHint = "--allow-write"
	default:
		return nil
	}
	if allowAll {
		return nil
	}
	if len(allowed) == 0 {
		return fmt.Errorf("capability %s denied for path %q (pass %s)", capKind, rawPath, flagHint)
	}
	targetResolved, err := resolvePathWithSymlinks(rawPath)
	if err != nil {
		return fmt.Errorf("capability %s denied for path %q: %v", capKind, rawPath, err)
	}
	for _, root := range allowed {
		if strings.TrimSpace(root) == "" {
			continue
		}
		rootResolved, rErr := resolvePathWithSymlinks(root)
		if rErr != nil {
			continue
		}
		if isPathWithin(targetResolved, rootResolved) {
			return nil
		}
	}
	return fmt.Errorf("capability %s denied for path %q (outside allowed paths)", capKind, rawPath)
}

func matchNetPattern(host string, addr netip.Addr, hasAddr bool, pattern string) bool {
	pat := strings.TrimSpace(strings.ToLower(pattern))
	if pat == "" {
		return false
	}
	if prefix, err := netip.ParsePrefix(pat); err == nil {
		return hasAddr && prefix.Contains(addr)
	}
	if patAddr, err := netip.ParseAddr(pat); err == nil {
		return hasAddr && patAddr.Unmap() == addr
	}
	if strings.HasPrefix(pat, "*.") {
		suffix := pat[1:] // ".example.com"
		return len(host) > len(suffix) && strings.HasSuffix(host, suffix)
	}
	return host == pat
}

func (p CapabilityPolicy) CheckNetHost(rawHost string) error {
	if !p.Enforce || p.AllowAllNet {
		return nil
	}
	if len(p.AllowNet) == 0 {
		return fmt.Errorf("capability net denied for host %q (pass --allow-net)", rawHost)
	}
	host := strings.TrimSpace(strings.ToLower(rawHost))
	addr, addrErr := netip.ParseAddr(host)
	hasAddr := addrErr == nil
	if hasAddr {
		addr = addr.Unmap()
	}
	for _, pat := range p.AllowNet {
		if matchNetPattern(host, addr, hasAddr, pat) {
			return nil
		}
	}
	return fmt.Errorf("capability net denied for host %q (not in --allow-net)", rawHost)
}

func hasPathSep(s string) bool {
	return strings.ContainsRune(s, '/') || strings.ContainsRune(s, '\\')
}

func (p CapabilityPolicy) CheckRunProgram(program string) error {
	if !p.Enforce || p.AllowAllRun {
		return nil
	}
	if len(p.AllowRun) == 0 {
		return fmt.Errorf("capability sys-exec denied for %q (pass --allow-run)", program)
	}
	progTrim := strings.TrimSpace(program)
	progHasSep := hasPathSep(progTrim)
	for _, allowed := range p.AllowRun {
		aTrim := strings.TrimSpace(allowed)
		if aTrim == "" {
			continue
		}
		if !hasPathSep(aTrim) {
			// Bare program name only matches bare program name (prevents ./evil/echo bypass).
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
	return fmt.Errorf("capability sys-exec denied for %q (not in --allow-run)", program)
}
