// CONTRACT: internal/ease/doc_render.go
// Purpose: Pure text and Markdown formatters for ModuleDoc and DocSymbol values.
// Forbidden: No I/O, no API parsing, no HTML generation, no hardcoded API descriptions.
// Depends-On: doc.go.
// Exports: RenderDocModuleList, RenderDocModule, RenderDocSymbols, RenderDocSymbol, RenderDoc*Markdown.

package ease

import (
	"fmt"
	"strings"
)

// RenderDocModuleList formats the output for `ease doc`.
func RenderDocModuleList(summaries []ModuleSummary) string {
	var b strings.Builder
	b.WriteString("Standard modules:\n")
	maxW := 0
	for _, s := range summaries {
		if len(s.Name) > maxW {
			maxW = len(s.Name)
		}
	}
	for _, s := range summaries {
		desc := s.Doc
		if desc == "" {
			desc = "(no description)"
		}
		fmt.Fprintf(&b, "  %-*s  %s\n", maxW, s.Name, desc)
	}
	return b.String()
}

// RenderDocModule formats the overview for `ease doc <module>`.
func RenderDocModule(mod *ModuleDoc) string {
	var b strings.Builder
	fmt.Fprintf(&b, "module %s\n", mod.Name)
	if mod.Doc != "" {
		b.WriteByte('\n')
		writeIndented(&b, mod.Doc, "  ")
	}

	if len(mod.Consts) > 0 {
		b.WriteString("\nConstants:\n")
		for _, c := range mod.Consts {
			fmt.Fprintf(&b, "  def %s = %s\n", c.Name, c.Value)
			if line := firstDocLine(c.Doc); line != "" {
				fmt.Fprintf(&b, "    %s\n", line)
			}
		}
	}

	if len(mod.Unions) > 0 {
		b.WriteString("\nUnions:\n")
		for _, u := range mod.Unions {
			fmt.Fprintf(&b, "  def %s = %s\n", u.Name, strings.Join(u.Variants, " | "))
			if line := firstDocLine(u.Doc); line != "" {
				fmt.Fprintf(&b, "    %s\n", line)
			}
		}
	}

	if len(mod.Records) > 0 {
		b.WriteString("\nRecords:\n")
		for _, r := range mod.Records {
			fieldNames := make([]string, len(r.Fields))
			for i, f := range r.Fields {
				if f.Required {
					fieldNames[i] = f.Name + " (required)"
				} else {
					fieldNames[i] = f.Name
				}
			}
			fmt.Fprintf(&b, "  def %s (%s)\n", r.Name, strings.Join(fieldNames, ", "))
			if line := firstDocLine(r.Doc); line != "" {
				fmt.Fprintf(&b, "    %s\n", line)
			}
		}
	}

	if len(mod.Functions) > 0 {
		b.WriteString("\nFunctions:\n")
		for _, fn := range mod.Functions {
			fmt.Fprintf(&b, "  %s", formatFuncSignature(mod.Name, fn))
			if fn.Capability != CapPure {
				fmt.Fprintf(&b, "  [%s]", fn.Capability)
			}
			b.WriteByte('\n')
			if line := firstDocLine(fn.Doc); line != "" {
				fmt.Fprintf(&b, "    %s\n", line)
			}
		}
	}

	return b.String()
}

func firstDocLine(doc string) string {
	for line := range strings.SplitSeq(doc, "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			return t
		}
	}
	return ""
}

// RenderDocSymbols formats one or more matching symbols (showing a collision notice if len > 1).
func RenderDocSymbols(modName, symName string, syms []DocSymbol) string {
	if len(syms) == 0 {
		return ""
	}
	if len(syms) == 1 {
		return RenderDocSymbol(&syms[0])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Note: %d symbols named %q in module %q:\n\n", len(syms), symName, modName)
	for i := range syms {
		if i > 0 {
			b.WriteString("\n---\n\n")
		}
		b.WriteString(RenderDocSymbol(&syms[i]))
	}
	return b.String()
}

// RenderDocSymbol formats detailed documentation for `ease doc <module> <symbol>`.
func RenderDocSymbol(sym *DocSymbol) string {
	var b strings.Builder
	switch sym.Kind {
	case "union":
		u := sym.Union
		fmt.Fprintf(&b, "def %s.%s = %s\n", sym.Module, u.Name, strings.Join(u.Variants, " | "))
		if u.Doc != "" {
			b.WriteByte('\n')
			b.WriteString(u.Doc)
			b.WriteByte('\n')
		}
	case "record":
		r := sym.Record
		fmt.Fprintf(&b, "def %s.%s\n", sym.Module, r.Name)
		writeRecordFields(&b, r.Fields, true)
		b.WriteString("end\n")
		if r.Doc != "" {
			b.WriteByte('\n')
			b.WriteString(r.Doc)
			b.WriteByte('\n')
		}
	case "function":
		fn := sym.Func
		fmt.Fprintf(&b, "%s\n", formatFuncSignature(sym.Module, *fn))
		if fn.Doc != "" {
			b.WriteByte('\n')
			b.WriteString(fn.Doc)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
		kind := "returns value"
		if fn.IsVoid {
			kind = "void"
		}
		fmt.Fprintf(&b, "Kind:       %s\n", kind)
		fmt.Fprintf(&b, "Capability: %s\n", fn.Capability)
	case "const":
		c := sym.Const
		fmt.Fprintf(&b, "def %s.%s = %s\n", sym.Module, c.Name, c.Value)
		if c.Doc != "" {
			b.WriteByte('\n')
			b.WriteString(c.Doc)
			b.WriteByte('\n')
		}
		if c.Host != nil {
			fmt.Fprintf(&b, "\nCapability: %s\n", c.Host.Capability)
		}
	}
	return b.String()
}

// RenderDocSymbolsMarkdown renders one or more DocSymbols as Markdown for LSP hover.
func RenderDocSymbolsMarkdown(syms []DocSymbol) string {
	if len(syms) == 0 {
		return ""
	}
	parts := make([]string, 0, len(syms))
	for i := range syms {
		parts = append(parts, RenderDocSymbolMarkdown(&syms[i]))
	}
	return strings.Join(parts, "\n\n---\n\n")
}

// RenderDocSymbolMarkdown renders a single DocSymbol as Markdown for LSP hover.
func RenderDocSymbolMarkdown(sym *DocSymbol) string {
	var b strings.Builder
	switch sym.Kind {
	case "union":
		u := sym.Union
		name := qualDotName(sym.Module, u.Name)
		fmt.Fprintf(&b, "```ease\ndef %s = %s\n```", name, strings.Join(u.Variants, " | "))
		if u.Doc != "" {
			fmt.Fprintf(&b, "\n\n%s", u.Doc)
		}
	case "record":
		r := sym.Record
		name := qualDotName(sym.Module, r.Name)
		fmt.Fprintf(&b, "```ease\ndef %s\n", name)
		writeRecordFields(&b, r.Fields, true)
		b.WriteString("end\n```")
		if r.Doc != "" {
			fmt.Fprintf(&b, "\n\n%s", r.Doc)
		}
	case "function":
		fn := sym.Func
		fmt.Fprintf(&b, "```ease\n%s\n```", formatFuncSignature(sym.Module, *fn))
		if fn.Doc != "" {
			fmt.Fprintf(&b, "\n\n%s", fn.Doc)
		}
		kind := "returns value (`->`)"
		if fn.IsVoid {
			kind = "void procedure"
		}
		fmt.Fprintf(&b, "\n\n*%s · capability: `%s`*", kind, fn.Capability)
	case "const":
		c := sym.Const
		name := qualDotName(sym.Module, c.Name)
		fmt.Fprintf(&b, "```ease\ndef %s = %s\n```", name, c.Value)
		if c.Doc != "" {
			fmt.Fprintf(&b, "\n\n%s", c.Doc)
		}
		if c.Host != nil {
			fmt.Fprintf(&b, "\n\n*capability: `%s`*", c.Host.Capability)
		}
	}
	return b.String()
}

// RenderDocModuleMarkdown renders a module overview header as Markdown for LSP hover.
func RenderDocModuleMarkdown(mod *ModuleDoc) string {
	if mod == nil {
		return ""
	}
	if mod.Doc != "" {
		return fmt.Sprintf("**module `%s`**\n\n%s", mod.Name, mod.Doc)
	}
	return fmt.Sprintf("**module `%s`**", mod.Name)
}

func writeRecordFields(b *strings.Builder, fields []FieldDoc, includeDoc bool) {
	for _, f := range fields {
		var line strings.Builder
		fmt.Fprintf(&line, "    %s", f.Name)
		if len(f.Allowed) > 0 {
			fmt.Fprintf(&line, " = %s", strings.Join(f.Allowed, " | "))
		} else if f.Default != "" {
			fmt.Fprintf(&line, " = %s", f.Default)
		}
		if f.Required {
			line.WriteString("  # required")
		}
		if includeDoc && f.Doc != "" {
			if strings.Contains(f.Doc, "\n") {
				for dl := range strings.SplitSeq(f.Doc, "\n") {
					fmt.Fprintf(b, "    # %s\n", dl)
				}
			} else {
				fmt.Fprintf(&line, "  # %s", f.Doc)
			}
		}
		b.WriteString(line.String())
		b.WriteByte('\n')
	}
}

func qualDotName(modName, symName string) string {
	if modName != "" {
		return modName + "." + symName
	}
	return symName
}

func formatFuncSignature(modName string, fn FuncDoc) string {
	var b strings.Builder
	if modName != "" {
		fmt.Fprintf(&b, "to %s:%s", modName, fn.Name)
	} else {
		fmt.Fprintf(&b, "to %s", fn.Name)
	}
	for _, p := range fn.Params {
		b.WriteByte(' ')
		b.WriteString(p)
	}
	if fn.ReturnType != "" {
		fmt.Fprintf(&b, " returns %s", fn.ReturnType)
	}
	return b.String()
}

func writeIndented(b *strings.Builder, text, prefix string) {
	for line := range strings.SplitSeq(text, "\n") {
		b.WriteString(prefix)
		b.WriteString(line)
		b.WriteByte('\n')
	}
}
