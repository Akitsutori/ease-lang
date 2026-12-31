package ease

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

//go:embed std/*.ease
var stdFS embed.FS

var (
	stdWarnMu   sync.Mutex
	stdWarnSeen = make(map[string]bool)
)

func warnInvalidStdDirOnce(dir string, err error) {
	stdWarnMu.Lock()
	if stdWarnSeen[dir] {
		stdWarnMu.Unlock()
		return
	}
	stdWarnSeen[dir] = true
	stdWarnMu.Unlock()
	fmt.Fprintf(os.Stderr, "[ease] warning: EASE_STD=%q is invalid (%v); falling back to embedded standard library\n", dir, err)
}

func validateStdOverrideDir() (string, bool, error) {
	stdEnv := strings.TrimSpace(os.Getenv("EASE_STD"))
	if stdEnv == "" || stdEnv == "0" || strings.EqualFold(stdEnv, "false") {
		return "", false, nil
	}
	dir := stdEnv
	if stdEnv == "1" || strings.EqualFold(stdEnv, "true") {
		dir = "std"
	}
	info, err := os.Stat(dir)
	if err != nil {
		return dir, true, fmt.Errorf("EASE_STD directory %q does not exist or is inaccessible: %w", dir, err)
	}
	if !info.IsDir() {
		return dir, true, fmt.Errorf("EASE_STD path %q is not a directory", dir)
	}
	return dir, true, nil
}

func stdOverrideDir() (string, bool) {
	dir, active, err := validateStdOverrideDir()
	if !active {
		return "", false
	}
	if err != nil {
		warnInvalidStdDirOnce(dir, err)
		return "", false
	}
	return dir, true
}

func listStdModulesFrom(stdDir string, hasOverride bool) []string {
	seen := make(map[string]struct{})
	if entries, err := stdFS.ReadDir("std"); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".ease") {
				seen[strings.TrimSuffix(e.Name(), ".ease")] = struct{}{}
			}
		}
	}
	if hasOverride {
		if entries, err := os.ReadDir(stdDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(e.Name(), ".ease") {
					seen[strings.TrimSuffix(e.Name(), ".ease")] = struct{}{}
				}
			}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// ListStdModules returns all available standard module names (embedded plus valid EASE_STD overrides), sorted and deduplicated.
// If EASE_STD is invalid, it logs a warning once and falls back to the embedded modules.
func ListStdModules() []string {
	dir, active := stdOverrideDir()
	return listStdModulesFrom(dir, active)
}

// IsStdModule reports whether name is an available standard library module.
func IsStdModule(name string) bool {
	return slices.Contains(ListStdModules(), name)
}

func unknownModuleHint(name string) string {
	if IsStdModule(name) {
		return fmt.Sprintf("Add 'import %s' at the top of the file.", name)
	}
	return fmt.Sprintf("Import the module first, e.g.: import \"./%s.ease\" as %s", name, name)
}

// ListStdModulesStrict returns all available standard module names and fails if EASE_STD is explicitly set to an invalid path.
func ListStdModulesStrict() ([]string, error) {
	dir, active, err := validateStdOverrideDir()
	if err != nil {
		return nil, err
	}
	return listStdModulesFrom(dir, active), nil
}

func loadStdModuleSourceStrict(name string) (string, error) {
	dir, active, err := validateStdOverrideDir()
	if err != nil {
		return "", err
	}
	if active {
		diskPath := filepath.Join(dir, name+".ease")
		if raw, readErr := os.ReadFile(diskPath); readErr == nil {
			fmt.Fprintf(os.Stderr, "[ease] note: using std/%s.ease override from %s (EASE_STD)\n", name, diskPath)
			return string(raw), nil
		}
	}
	raw, readErr := stdFS.ReadFile("std/" + name + ".ease")
	if readErr != nil {
		return "", fmt.Errorf("standard module %q not found", name)
	}
	return string(raw), nil
}

func loadStdModuleSource(name string) (string, error) {
	if stdDir, ok := stdOverrideDir(); ok {
		diskPath := filepath.Join(stdDir, name+".ease")
		if raw, err := os.ReadFile(diskPath); err == nil {
			fmt.Fprintf(os.Stderr, "[ease] note: using std/%s.ease override from %s (EASE_STD)\n", name, diskPath)
			return string(raw), nil
		}
	}
	raw, err := stdFS.ReadFile("std/" + name + ".ease")
	if err != nil {
		return "", fmt.Errorf("standard module %q not found", name)
	}
	return string(raw), nil
}

func resolveProgramImports(prog *Program, source string) error {
	for _, imp := range prog.Imports {
		if imp.IsFileImport || imp.ModuleProg != nil {
			continue
		}
		if _, err := loadStdModuleSource(imp.Name); err != nil {
			return newError(
				"ImportError",
				imp.Line,
				imp.Col,
				source,
				err.Error(),
				"Check available standard modules under std/, e.g. 'import network'.",
			)
		}
	}
	return nil
}
