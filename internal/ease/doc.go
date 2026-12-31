// CONTRACT: internal/ease/doc.go
// Purpose: Dynamic, stateless API documentation model built live from Ease AST, typechecker, and builtinRegistry.
// Forbidden: No caching, no persistence, no hardcoded stdModuleDocs, no lexer/parser changes.
// Depends-On: stdlib.go, parser.go, typecheck.go (validateProgramTypesWithMode), builtin_registry.go.
// Exports: ModuleDoc, DocSymbol, LoadModuleDoc, LoadFileModuleDoc, BuildModuleDocFromAST, LookupDocSymbols.

package ease

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ModuleDoc is an ephemeral, dynamically constructed API model for one Ease module.
// It is never cached or persisted across calls.
type ModuleDoc struct {
	Name      string     `json:"name"`
	Doc       string     `json:"doc,omitempty"`
	Consts    []ConstDoc `json:"consts,omitempty"`
	Unions    []UnionDoc `json:"unions,omitempty"`
	Records   []TypeDoc  `json:"records,omitempty"`
	Functions []FuncDoc  `json:"functions,omitempty"`
}

// ConstDoc describes a top-level `def name = expr` constant.
type ConstDoc struct {
	Name  string   `json:"name"`
	Value string   `json:"value"`
	Doc   string   `json:"doc,omitempty"`
	Line  int      `json:"line"`
	Host  *HostDoc `json:"host,omitempty"`
}

// UnionDoc describes a `def Name = v1 | v2 | ...` union or domain type.
type UnionDoc struct {
	Name     string   `json:"name"`
	Variants []string `json:"variants"`
	Doc      string   `json:"doc,omitempty"`
	Line     int      `json:"line"`
}

// FieldDoc describes one field of a `def Name ... end` record.
type FieldDoc struct {
	Name     string   `json:"name"`
	Default  string   `json:"default,omitempty"`
	Allowed  []string `json:"allowed,omitempty"`
	Required bool     `json:"required"`
	Doc      string   `json:"doc,omitempty"`
	Line     int      `json:"line"`
}

// TypeDoc describes a `def Name ... end` record.
type TypeDoc struct {
	Name   string     `json:"name"`
	Doc    string     `json:"doc,omitempty"`
	Fields []FieldDoc `json:"fields"`
	Line   int        `json:"line"`
}

// HostDoc describes the exact internal built-in linked to a wrapper function/const via AST call matching.
type HostDoc struct {
	Name         string     `json:"name"`
	InternalHint string     `json:"internal_hint"`
	Arity        int        `json:"arity"`
	IsVoid       bool       `json:"is_void"`
	Capability   Capability `json:"capability"`
}

// FuncDoc describes a `to name params [returns type] ... end` function.
type FuncDoc struct {
	Name       string     `json:"name"`
	Params     []string   `json:"params,omitempty"`
	ReturnType string     `json:"return_type,omitempty"`
	IsVoid     bool       `json:"is_void"`
	Capability Capability `json:"capability"`
	Doc        string     `json:"doc,omitempty"`
	Line       int        `json:"line"`
	Host       *HostDoc   `json:"host,omitempty"`
}

// DocSymbol is a resolved single symbol inside a ModuleDoc.
type DocSymbol struct {
	Module string    `json:"module"`
	Kind   string    `json:"kind"` // "union", "record", "function", "const"
	Union  *UnionDoc `json:"union,omitempty"`
	Record *TypeDoc  `json:"record,omitempty"`
	Func   *FuncDoc  `json:"func,omitempty"`
	Const  *ConstDoc `json:"const,omitempty"`
}

// DocLookupResult is the canonical JSON schema returned for symbol lookups (including collisions).
type DocLookupResult struct {
	Module  string      `json:"module"`
	Symbol  string      `json:"symbol"`
	Matches []DocSymbol `json:"matches"`
}

// ModuleSummary is a lightweight entry for `ease doc` module listing.
type ModuleSummary struct {
	Name string `json:"name"`
	Doc  string `json:"doc,omitempty"`
}

// ListStdModuleSummaries dynamically reads every available module header without using stdModuleDocs.
// Fails strictly if EASE_STD is explicitly set to an invalid path.
func ListStdModuleSummaries() ([]ModuleSummary, error) {
	names, err := ListStdModulesStrict()
	if err != nil {
		return nil, err
	}
	out := make([]ModuleSummary, 0, len(names))
	for _, name := range names {
		src, readErr := loadStdModuleSourceStrict(name)
		if readErr != nil {
			return nil, readErr
		}
		lines := splitLinesNormalized(src)
		hdr := extractModuleHeaderComment(lines)
		out = append(out, ModuleSummary{
			Name: name,
			Doc:  firstLine(hdr),
		})
	}
	return out, nil
}

// IsDocFilePath reports whether a doc target refers to a local `.ease` file rather than a stdlib module name.
func IsDocFilePath(target string) bool {
	return strings.HasSuffix(target, ".ease") || strings.ContainsAny(target, `/\`)
}

// LoadModuleDoc dynamically loads, parses, typechecks, and constructs a fresh ModuleDoc
// for the named standard module. Fails strictly if EASE_STD is explicitly set to an invalid path.
// No caching or persistence is performed.
func LoadModuleDoc(name string) (*ModuleDoc, error) {
	src, err := loadStdModuleSourceStrict(name)
	if err != nil {
		return nil, err
	}
	prog, err := parseProgramWithContext(src, "", map[string]bool{}, nil, nil, true, false)
	if err != nil {
		return nil, fmt.Errorf("parse module %q: %w", name, err)
	}
	// Run the existing typechecker on this freshly parsed, isolated AST so
	// DefField.Required is populated using the exact compiler rules without
	// affecting any shared state.
	if err := validateProgramTypesWithMode(prog, src, true); err != nil {
		return nil, fmt.Errorf("typecheck module %q: %w", name, err)
	}
	return BuildModuleDocFromAST(name, src, prog), nil
}

// LoadFileModuleDoc dynamically loads, parses, typechecks, and constructs a fresh ModuleDoc
// for a local `.ease` file. No caching or persistence is performed.
func LoadFileModuleDoc(path string) (*ModuleDoc, error) {
	raw, err := readLimitedEaseFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	src := string(raw)
	prog, err := ParseProgramFromFile(src, path)
	if err != nil {
		return nil, err
	}
	if err := validateProgramTypesWithMode(prog, src, false); err != nil {
		return nil, err
	}
	modName := strings.TrimSuffix(filepath.Base(path), ".ease")
	return BuildModuleDocFromAST(modName, src, prog), nil
}

// ParseDocTarget splits CLI arguments into (moduleOrFile, symbolName).
// Supports: `screen`, `screen draw`, `screen.Sprite`, `screen:draw`,
// `./player.ease`, `./player.ease move`, `./player.ease.Player`, `./player.ease:move`.
func ParseDocTarget(args []string) (string, string) {
	if len(args) == 0 {
		return "", ""
	}
	if len(args) >= 2 {
		return strings.TrimSpace(args[0]), strings.TrimSpace(args[1])
	}
	raw := strings.TrimSpace(args[0])
	if idx := strings.Index(raw, ".ease:"); idx >= 0 {
		mod := raw[:idx+len(".ease")]
		sym := raw[idx+len(".ease:"):]
		if sym != "" {
			return mod, sym
		}
		return mod, ""
	}
	if idx := strings.Index(raw, ".ease."); idx >= 0 {
		mod := raw[:idx+len(".ease")]
		sym := raw[idx+len(".ease."):]
		if sym != "" {
			return mod, sym
		}
		return mod, ""
	}
	if IsDocFilePath(raw) {
		return raw, ""
	}
	if mod, sym, ok := strings.Cut(raw, ":"); ok && mod != "" && sym != "" {
		return mod, sym
	}
	if mod, sym, ok := strings.Cut(raw, "."); ok && mod != "" && sym != "" {
		return mod, sym
	}
	return raw, ""
}

// LookupDocSymbols returns all matching symbols named `symbol` in deterministic order
// (union, record, function, const) so name collisions are never silently dropped.
func LookupDocSymbols(mod *ModuleDoc, symbol string) []DocSymbol {
	if mod == nil || symbol == "" {
		return nil
	}
	var out []DocSymbol
	for i := range mod.Unions {
		if mod.Unions[i].Name == symbol {
			out = append(out, DocSymbol{Module: mod.Name, Kind: "union", Union: &mod.Unions[i]})
		}
	}
	for i := range mod.Records {
		if mod.Records[i].Name == symbol {
			out = append(out, DocSymbol{Module: mod.Name, Kind: "record", Record: &mod.Records[i]})
		}
	}
	for i := range mod.Functions {
		if mod.Functions[i].Name == symbol {
			out = append(out, DocSymbol{Module: mod.Name, Kind: "function", Func: &mod.Functions[i]})
		}
	}
	for i := range mod.Consts {
		if mod.Consts[i].Name == symbol {
			out = append(out, DocSymbol{Module: mod.Name, Kind: "const", Const: &mod.Consts[i]})
		}
	}
	return out
}

// LookupDocSymbol returns the first matching symbol by name inside a ModuleDoc.
// Use LookupDocSymbols when collision awareness is required.
func LookupDocSymbol(mod *ModuleDoc, symbol string) (*DocSymbol, bool) {
	matches := LookupDocSymbols(mod, symbol)
	if len(matches) == 0 {
		return nil, false
	}
	return &matches[0], true
}

// BuildModuleDocFromAST constructs a stateless ModuleDoc directly from a parsed AST and its raw source.
// Shared by CLI (`ease doc`) and LSP (`ease lsp`).
func BuildModuleDocFromAST(name, src string, prog *Program) *ModuleDoc {
	lines := splitLinesNormalized(src)
	doc := &ModuleDoc{
		Name: name,
		Doc:  extractModuleHeaderComment(lines),
	}
	if prog == nil {
		return doc
	}
	doc.Consts = collectConstDocs(lines, prog.Body)
	doc.Unions = collectUnionDocs(lines, prog.Unions)
	doc.Records = collectRecordDocs(lines, prog.Defs)
	doc.Functions = collectFuncDocs(lines, prog.Functions)
	return doc
}

func collectConstDocs(lines []string, body []Stmt) []ConstDoc {
	var out []ConstDoc
	for _, st := range body {
		cs, ok := st.(*ConstDeclStmt)
		if !ok {
			continue
		}
		cd := ConstDoc{
			Name:  cs.Name,
			Value: formatExprStub(cs.Value),
			Doc:   extractFieldOrDeclComment(lines, cs.Line),
			Line:  cs.Line,
		}
		hostName := ""
		switch v := cs.Value.(type) {
		case *IdentExpr:
			hostName = v.Name
		case *CallExpr:
			if v.Module == "" {
				hostName = v.Callee
			}
		}
		if hostName != "" {
			if spec, found := lookupInternalBuiltinSpec(hostName); found {
				cd.Host = &HostDoc{
					Name:         hostName,
					InternalHint: spec.InternalHint,
					Arity:        spec.Arity,
					IsVoid:       spec.IsVoid,
					Capability:   spec.Capability,
				}
			}
		}
		out = append(out, cd)
	}
	return out
}

func collectUnionDocs(lines []string, unions []*UnionDecl) []UnionDoc {
	var out []UnionDoc
	for _, u := range unions {
		if u.Imported {
			continue
		}
		variants := make([]string, len(u.Variants))
		for i, v := range u.Variants {
			variants[i] = formatExprStub(v)
		}
		out = append(out, UnionDoc{
			Name:     u.Name,
			Variants: variants,
			Doc:      extractLeadingComment(lines, u.Line),
			Line:     u.Line,
		})
	}
	return out
}

func collectRecordDocs(lines []string, defs []*DefDecl) []TypeDoc {
	var out []TypeDoc
	for _, d := range defs {
		if d.Imported {
			continue
		}
		fields := make([]FieldDoc, len(d.Fields))
		for i, f := range d.Fields {
			fd := FieldDoc{
				Name:     f.Name,
				Required: f.Required,
				Doc:      extractFieldOrDeclComment(lines, f.Line),
				Line:     f.Line,
			}
			if len(f.Allowed) > 0 {
				allowed := make([]string, len(f.Allowed))
				for j, opt := range f.Allowed {
					allowed[j] = formatExprStub(opt)
				}
				fd.Allowed = allowed
			} else if f.Domain != nil && f.Default != nil {
				fd.Default = formatExprStub(f.Domain) + " with " + formatExprStub(f.Default)
			} else if f.Default != nil {
				fd.Default = formatExprStub(f.Default)
			}
			fields[i] = fd
		}
		out = append(out, TypeDoc{
			Name:   d.Name,
			Doc:    extractLeadingComment(lines, d.Line),
			Fields: fields,
			Line:   d.Line,
		})
	}
	return out
}

func collectFuncDocs(lines []string, funcs []*FuncDecl) []FuncDoc {
	out := make([]FuncDoc, 0, len(funcs))
	for _, fn := range funcs {
		retDisplay := ""
		if fn.ReturnType != "" {
			retDisplay = formatReturnTypeDisplay(fn.ReturnType, fn.ReturnElemType, fn.ReturnKeyType)
		}
		hasReturn := fn.ReturnType != "" || stmtsHaveReturn(fn.Body)
		host := findHostDocInFunc(fn.Body)
		capVal := CapPure
		isVoid := !hasReturn
		if host != nil {
			capVal = host.Capability
			if host.IsVoid {
				isVoid = true
			}
		}
		params := make([]string, len(fn.Params))
		copy(params, fn.Params)
		out = append(out, FuncDoc{
			Name:       fn.Name,
			Params:     params,
			ReturnType: retDisplay,
			IsVoid:     isVoid,
			Capability: capVal,
			Doc:        extractLeadingComment(lines, fn.Line),
			Line:       fn.Line,
			Host:       host,
		})
	}
	return out
}

func lookupInternalBuiltinSpec(name string) (builtinSpec, bool) {
	spec, ok := builtinRegistry[name]
	if !ok || spec.InternalHint == "" {
		return builtinSpec{}, false
	}
	return spec, true
}

func findHostDocInFunc(body []Stmt) *HostDoc {
	var found *HostDoc
	walkStmtsAndExprs(body, nil, func(e Expr) {
		if found != nil {
			return
		}
		ce, ok := e.(*CallExpr)
		if !ok || ce.Module != "" {
			return
		}
		if spec, isHost := lookupInternalBuiltinSpec(ce.Callee); isHost {
			found = &HostDoc{
				Name:         ce.Callee,
				InternalHint: spec.InternalHint,
				Arity:        spec.Arity,
				IsVoid:       spec.IsVoid,
				Capability:   spec.Capability,
			}
		}
	})
	return found
}

// extractModuleHeaderComment reads a contiguous `#` comment block starting at line 1,
// only when separated from the first declaration by a blank line (or EOF).
func extractModuleHeaderComment(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	end := 0
	for end < len(lines) {
		trimmed := strings.TrimSpace(lines[end])
		if !strings.HasPrefix(trimmed, "#") {
			break
		}
		end++
	}
	if end == 0 {
		return ""
	}
	if end < len(lines) && strings.TrimSpace(lines[end]) != "" {
		// Immediately followed by a declaration — treat as declaration comment, not module header.
		return ""
	}
	return cleanCommentLines(lines[:end])
}

// extractLeadingComment reads contiguous `#` comment lines immediately above 1-based declLine.
// A blank line or non-comment line terminates the block.
func extractLeadingComment(lines []string, declLine int) string {
	idx := declLine - 2
	if idx < 0 || idx >= len(lines) {
		return ""
	}
	end := idx + 1
	start := end
	for start > 0 {
		trimmed := strings.TrimSpace(lines[start-1])
		if !strings.HasPrefix(trimmed, "#") {
			break
		}
		start--
	}
	if start == end {
		return ""
	}
	return cleanCommentLines(lines[start:end])
}

func extractFieldOrDeclComment(lines []string, declLine int) string {
	above := extractLeadingComment(lines, declLine)
	inline := extractInlineComment(lines, declLine)
	if above != "" && inline != "" {
		return above + "\n" + inline
	}
	if above != "" {
		return above
	}
	return inline
}

// extractInlineComment returns the trailing `#` comment text on 1-based line1,
// ignoring `#` characters inside single- or double-quoted string literals.
func extractInlineComment(lines []string, line1 int) string {
	idx := line1 - 1
	if idx < 0 || idx >= len(lines) {
		return ""
	}
	ln := lines[idx]
	inQuote := byte(0)
	escaped := false
	for i := 0; i < len(ln); i++ {
		ch := ln[i]
		if inQuote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			continue
		}
		if ch == '#' {
			return strings.TrimSpace(ln[i+1:])
		}
	}
	return ""
}

func cleanCommentLines(raw []string) string {
	cleaned := make([]string, 0, len(raw))
	for _, ln := range raw {
		t := strings.TrimSpace(ln)
		t = strings.TrimPrefix(t, "#")
		t = strings.TrimPrefix(t, " ")
		cleaned = append(cleaned, t)
	}
	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}

func firstLine(s string) string {
	if s == "" {
		return ""
	}
	if head, _, ok := strings.Cut(s, "\n"); ok {
		return strings.TrimSpace(head)
	}
	return strings.TrimSpace(s)
}
