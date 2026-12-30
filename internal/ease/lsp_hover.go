// CONTRACT: internal/ease/lsp_hover.go
// Purpose: Markdown hover documentation for modules, symbols, builtins, and record fields.
// Forbidden: No duplicate doc formatters, no hardcoded stdModuleDocs, no disk caching.
// Depends-On: doc.go (BuildModuleDocFromAST, LookupDocSymbols), doc_render.go, lsp_scope.go.
// Exports: HoverForURI.

package ease

import (
	"fmt"
	"strings"
)

type lspBuiltinDoc struct {
	sig  string
	desc string
}

var builtinDocs = buildBuiltinDocs()

func HoverForURI(uri, source string, pos LSPPosition) *LSPHover {
	s := NewLSPServer(nil, nil)
	s.setDoc(uri, source)
	return s.hoverForURI(uri, pos)
}

func (s *LSPServer) hoverForURI(uri string, pos LSPPosition) *LSPHover {
	prog, src, lines, ok := s.resolveProgramWithFallback(uri)
	if !ok || prog == nil {
		return nil
	}
	tok, found := lspTokenAt(src, lines, pos)
	if !found || tok.isString {
		return nil
	}
	sc := collectLSPScope(prog, tok.line)
	tokRange := symbolRange(lines, tok.line, tok.col, utf16Len(tok.word))

	makeHover := func(md string) *LSPHover {
		return &LSPHover{
			Contents: LSPMarkupContent{Kind: "markdown", Value: md},
			Range:    &tokRange,
		}
	}

	// 1. Qualified `mod:fn` or `mod.Rec`.
	if tok.qualLeft != "" {
		if imp, isImp := sc.imports[tok.qualLeft]; isImp && imp.ModuleProg != nil {
			modDoc := BuildModuleDocFromAST(tok.qualLeft, imp.ModuleSource, imp.ModuleProg)
			if matches := LookupDocSymbols(modDoc, tok.word); len(matches) > 0 {
				return makeHover(RenderDocSymbolsMarkdown(matches))
			}
		}
		// Qualified record field access via existing LSP type inference (`rec.field`).
		if tok.qualSep == "." {
			if recType := lspInferExprType(&IdentExpr{Name: tok.qualLeft}, sc); recType != "" {
				if md := hoverRecordField(prog, src, sc, recType, tok.word); md != "" {
					return makeHover(md)
				}
			}
		}
	}

	// 1b. Field inside a `with` update block (`rec with field = ...`) using existing LSP type inference.
	if md := hoverWithField(prog, src, sc, tok); md != "" {
		return makeHover(md)
	}

	// 2. Module alias (stdlib or imported file module).
	if imp, isImp := sc.imports[tok.word]; isImp {
		if imp.ModuleProg != nil {
			modName := imp.Name
			if imp.IsFileImport {
				modName = tok.word
			}
			modDoc := BuildModuleDocFromAST(modName, imp.ModuleSource, imp.ModuleProg)
			return makeHover(RenderDocModuleMarkdown(modDoc))
		}
		if imp.IsFileImport {
			return makeHover(fmt.Sprintf("**module `%s`** (`%s`)", tok.word, imp.Path))
		}
	}

	// 3. Built-in verb.
	if doc, isBuiltin := builtinDocs[tok.word]; isBuiltin {
		return makeHover(fmt.Sprintf("```ease\n%s\n```\n%s", doc.sig, doc.desc))
	}

	// 4. Local/imported declaration (`to`, `def`, `union`, `const`).
	localDoc := BuildModuleDocFromAST("", src, prog)
	if matches := LookupDocSymbols(localDoc, tok.word); len(matches) > 0 {
		return makeHover(RenderDocSymbolsMarkdown(matches))
	}

	// 5. Function parameter or variable.
	if _, isParam := sc.params[tok.word]; isParam {
		return makeHover(fmt.Sprintf("**parameter `%s`**", tok.word))
	}
	if _, isVar := sc.vars[tok.word]; isVar {
		t := sc.varTypes[tok.word]
		if t != "" {
			return makeHover(fmt.Sprintf("**variable `%s`**: `%s`", tok.word, t))
		}
		return makeHover(fmt.Sprintf("**variable `%s`**", tok.word))
	}
	if tok.word == "it" {
		if t := sc.varTypes["it"]; t != "" {
			return makeHover(fmt.Sprintf("**loop item `it`**: `%s`", t))
		}
	}

	return nil
}

func hoverWithField(prog *Program, src string, sc *lspScopeInfo, tok lspCursorToken) string {
	var foundBase Expr
	walkAllExprs(prog, func(e Expr) {
		if foundBase != nil {
			return
		}
		if we, ok := e.(*WithExpr); ok {
			for _, u := range we.Updates {
				if u.Name == tok.word && u.Line == tok.line && u.Col == tok.col {
					foundBase = we.Base
					return
				}
			}
		}
	})
	if foundBase == nil {
		return ""
	}
	recType := lspInferExprType(foundBase, sc)
	if recType == "" {
		return ""
	}
	return hoverRecordField(prog, src, sc, recType, tok.word)
}

func hoverRecordField(prog *Program, src string, sc *lspScopeInfo, recType, fieldName string) string {
	modAlias := ""
	typeName := recType
	if dot := strings.IndexByte(recType, '.'); dot > 0 {
		modAlias = recType[:dot]
		typeName = recType[dot+1:]
	}
	var modDoc *ModuleDoc
	if modAlias != "" {
		if imp := sc.imports[modAlias]; imp != nil && imp.ModuleProg != nil {
			modDoc = BuildModuleDocFromAST(modAlias, imp.ModuleSource, imp.ModuleProg)
		}
	} else {
		modDoc = BuildModuleDocFromAST("", src, prog)
	}
	if modDoc == nil {
		return ""
	}
	for _, r := range modDoc.Records {
		if r.Name != typeName {
			continue
		}
		for _, f := range r.Fields {
			if f.Name != fieldName {
				continue
			}
			var b strings.Builder
			fmt.Fprintf(&b, "```ease\n%s.%s", qualDotName(modDoc.Name, r.Name), f.Name)
			if len(f.Allowed) > 0 {
				fmt.Fprintf(&b, " = %s", strings.Join(f.Allowed, " | "))
			} else if f.Default != "" {
				fmt.Fprintf(&b, " = %s", f.Default)
			}
			if f.Required {
				b.WriteString("  # required")
			}
			b.WriteString("\n```")
			if f.Doc != "" {
				fmt.Fprintf(&b, "\n\n%s", f.Doc)
			}
			return b.String()
		}
	}
	return ""
}

// ReferencesForURI finds all references in a single source string (exported for tests).
