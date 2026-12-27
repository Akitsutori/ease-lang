package ease

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func (p *Parser) collectSignatures(seen map[string]bool, activeStack []string, extraArities map[string]int) (map[string]int, error) {
	arities := make(map[string]int, len(builtinArities)+len(extraArities))
	maps.Copy(arities, builtinArities)
	maps.Copy(arities, extraArities)

	importSeen := make(map[string]bool, len(seen))
	maps.Copy(importSeen, seen)

	blockDepth := 0
	for i := 0; i < len(p.tokens); i++ {
		tok := p.tokens[i]
		switch tok.Type {
		case TOK_IMPORT:
			if blockDepth == 0 {
				if err := p.collectImportSignature(i, activeStack); err != nil {
					return nil, err
				}
			}
		case TOK_TO:
			if blockDepth == 0 {
				p.collectToSignature(i, arities)
			}
			if !p.hasArrowBeforeLineEnd(i + 1) {
				blockDepth++
			}
		case TOK_MATCH, TOK_TEST:
			blockDepth++
		case TOK_LOOP:
			if !p.hasArrowBeforeLineEnd(i + 1) {
				blockDepth++
			}
		case TOK_DEF:
			if i+2 < len(p.tokens) && p.tokens[i+1].Type == TOK_IDENT && p.tokens[i+2].Type == TOK_NEWLINE {
				blockDepth++
			}
		case TOK_IF:
			if !p.hasArrowBeforeLineEnd(i + 1) {
				blockDepth++
			}
		case TOK_EXPECT:
			if p.isExpectBlockStart(i + 1) {
				blockDepth++
			}
		case TOK_WITH, TOK_WHERE:
			if i+1 < len(p.tokens) && p.tokens[i+1].Type == TOK_NEWLINE {
				blockDepth++
			}
		case TOK_END:
			if (i == 0 || p.tokens[i-1].Type != TOK_ARROW) && blockDepth > 0 {
				blockDepth--
			}
		}
	}
	return arities, nil
}

func (p *Parser) collectImportSignature(i int, activeStack []string) error {
	if i+1 >= len(p.tokens) {
		return nil
	}
	tok := p.tokens[i]
	if p.tokens[i+1].Type == TOK_IDENT || p.tokens[i+1].Type == TOK_TEXT {
		return p.collectStdImport(i, tok, activeStack)
	}
	if p.tokens[i+1].Type == TOK_STRING && i+3 < len(p.tokens) && p.tokens[i+2].Type == TOK_AS && p.tokens[i+3].Type == TOK_IDENT {
		return p.collectFileImport(i, tok, activeStack)
	}
	return nil
}

func (p *Parser) collectStdImport(i int, tok Token, activeStack []string) error {
	modName := p.tokens[i+1].Lexeme
	alias := modName
	if i+3 < len(p.tokens) && p.tokens[i+2].Type == TOK_AS && p.tokens[i+3].Type == TOK_IDENT {
		alias = p.tokens[i+3].Lexeme
	}
	modSrc, err := loadStdModuleSource(modName)
	if err != nil {
		return newError(
			"ImportError",
			tok.Line,
			tok.Col,
			p.source,
			err.Error(),
			"Check available standard modules under std/, e.g. 'import network'.",
		)
	}
	modProg, modErr := parseProgramWithContext(modSrc, "", map[string]bool{}, activeStack, nil, true, false)
	if modErr != nil {
		return modErr
	}
	p.stdModuleOrigNames[alias] = modName
	p.registerModuleArities(alias, modProg, modSrc)
	return nil
}

func readLimitedEaseFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if info, statErr := f.Stat(); statErr == nil && info.Size() > maxFileSize {
		return nil, fmt.Errorf("file exceeds %d MB limit", maxFileSize/(1024*1024))
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxFileSize {
		return nil, fmt.Errorf("file exceeds %d MB limit", maxFileSize/(1024*1024))
	}
	return raw, nil
}

func (p *Parser) collectFileImport(i int, tok Token, activeStack []string) error {
	pathStr := p.tokens[i+1].Lexeme
	alias := p.tokens[i+3].Lexeme
	baseDir := "."
	if p.sourcePath != "" {
		baseDir = filepath.Dir(p.sourcePath)
	}
	joined := filepath.Clean(filepath.Join(baseDir, pathStr))
	absPath, err := filepath.Abs(joined)
	if err != nil {
		absPath = joined
	}
	if slices.Contains(activeStack, absPath) {
		return newError(
			"ImportError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Cyclic import detected: %s -> %s", filepath.Base(p.sourcePath), pathStr),
			"Remove the circular import between these module files.",
		)
	}
	rawBytes, readErr := readLimitedEaseFile(absPath)
	if readErr != nil {
		return newError(
			"ImportError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Cannot import %q: %v", pathStr, readErr),
			"Check that the imported file path exists relative to the current file.",
		)
	}
	modSrc := string(rawBytes)
	nextStack := append(slices.Clone(activeStack), absPath)
	modProg, modErr := parseProgramWithContext(modSrc, absPath, map[string]bool{}, nextStack, nil, false, false)
	if modErr != nil {
		return modErr
	}
	if modProg.IsEmpty() {
		return newError(
			"ImportError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Imported file %q contains no Ease declarations", pathStr),
			"Save the module file and export at least one 'def' or 'to' declaration.",
		)
	}
	p.registerModuleArities(alias, modProg, modSrc)
	return nil
}

func (p *Parser) registerModuleArities(alias string, modProg *Program, modSrc string) {
	modFns := make(map[string]int, len(modProg.Functions))
	for _, fn := range modProg.Functions {
		modFns[fn.Name] = len(fn.Params)
	}
	p.moduleArities[alias] = modFns
	p.fileImports[alias] = modProg
	p.fileImportSrcs[alias] = modSrc
}

func (p *Parser) collectToSignature(i int, arities map[string]int) {
	if i+1 >= len(p.tokens) || p.tokens[i+1].Type != TOK_IDENT {
		return
	}
	fnName := p.tokens[i+1].Lexeme
	paramCount := p.countLeadingIdentParams(i + 2)
	if _, isBuiltin := builtinArities[fnName]; !isBuiltin {
		arities[fnName] = paramCount
	}
}

func (p *Parser) countLeadingIdentParams(startIdx int) int {
	paramCount := 0
	for j := startIdx; j < len(p.tokens) && p.tokens[j].Type == TOK_IDENT; j++ {
		paramCount++
	}
	return paramCount
}

func (p *Parser) hasArrowBeforeLineEnd(startIdx int) bool {
	for k := startIdx; k < len(p.tokens); k++ {
		if p.tokens[k].Type == TOK_NEWLINE || p.tokens[k].Type == TOK_EOF {
			return false
		}
		if p.tokens[k].Type == TOK_ARROW {
			return true
		}
	}
	return false
}

func (p *Parser) isExpectBlockStart(startIdx int) bool {
	for k := startIdx; k < len(p.tokens); k++ {
		if p.tokens[k].Type == TOK_NEWLINE || p.tokens[k].Type == TOK_EOF {
			return false
		}
		if p.tokens[k].Type == TOK_ARROW {
			return k+1 < len(p.tokens) && (p.tokens[k+1].Type == TOK_NEWLINE || p.tokens[k+1].Type == TOK_EOF)
		}
	}
	return false
}

func (p *Parser) checkStdModuleName() bool {
	return p.check(TOK_IDENT) || p.check(TOK_TEXT)
}

func (p *Parser) parseProgram() (*Program, error) {
	prog := &Program{}
	p.skipNewlines()

	for !p.check(TOK_EOF) {
		switch p.current().Type {
		case TOK_IMPORT:
			impTok := p.advance()
			if p.check(TOK_STRING) {
				pathTok := p.advance()
				if !p.match(TOK_AS) || !p.check(TOK_IDENT) {
					tok := p.current()
					return nil, newError(
						"SyntaxError",
						tok.Line,
						tok.Col,
						p.source,
						"Expected 'as <alias>' after imported file path",
						"Example: import \"./billing.ease\" as billing",
					)
				}
				aliasTok := p.advance()
				if err := p.expectStmtEnd("'import' statement"); err != nil {
					return nil, err
				}
				prog.Imports = append(prog.Imports, &ImportDecl{
					Line: impTok.Line, Col: impTok.Col,
					Name:         aliasTok.Lexeme,
					Path:         pathTok.Lexeme,
					Alias:        aliasTok.Lexeme,
					IsFileImport: true,
					ModuleProg:   p.fileImports[aliasTok.Lexeme],
					ModuleSource: p.fileImportSrcs[aliasTok.Lexeme],
				})
				continue
			}
			if !p.checkStdModuleName() {
				tok := p.current()
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					fmt.Sprintf("Expected module name or file path after 'import', got %q", tok.Lexeme),
					"Example: import network or import \"./billing.ease\" as billing",
				)
			}
			modTok := p.advance()
			alias := modTok.Lexeme
			if p.match(TOK_AS) {
				if !p.check(TOK_IDENT) {
					tok := p.current()
					return nil, newError(
						"SyntaxError",
						tok.Line,
						tok.Col,
						p.source,
						"Expected module alias after 'as'",
						fmt.Sprintf("Example: import %s as my_%s", modTok.Lexeme, modTok.Lexeme),
					)
				}
				alias = p.advance().Lexeme
			}
			if err := p.expectStmtEnd("'import' statement"); err != nil {
				return nil, err
			}
			prog.Imports = append(prog.Imports, &ImportDecl{
				Line: impTok.Line, Col: impTok.Col,
				Name:         modTok.Lexeme,
				Alias:        alias,
				IsFileImport: false,
				ModuleProg:   p.fileImports[alias],
				ModuleSource: p.fileImportSrcs[alias],
			})
		case TOK_TO:
			fn, err := p.parseFuncDecl()
			if err != nil {
				return nil, err
			}
			prog.Functions = append(prog.Functions, fn)
		case TOK_DEF:
			def, union, constStmt, err := p.parseDefOrUnion()
			if err != nil {
				return nil, err
			}
			if constStmt != nil {
				prog.Body = append(prog.Body, constStmt)
			} else if union != nil {
				prog.Unions = append(prog.Unions, union)
			} else {
				prog.Defs = append(prog.Defs, def)
			}
		case TOK_TEST:
			blk, err := p.parseTopTestBlock()
			if err != nil {
				return nil, err
			}
			prog.Checks = append(prog.Checks, blk)
		case TOK_STEP:
			blk, err := p.parseStepBlock()
			if err != nil {
				return nil, err
			}
			prog.Body = append(prog.Body, blk)
		default:
			stmt, err := p.parseStmt()
			if err != nil {
				return nil, err
			}
			prog.Body = append(prog.Body, stmt)
		}
		p.skipNewlines()
	}

	hasStep := false
	for _, st := range prog.Body {
		if _, isStep := st.(*StepBlock); isStep {
			hasStep = true
			break
		}
	}
	if hasStep {
		for _, st := range prog.Body {
			switch st.(type) {
			case *StepBlock, *ConstDeclStmt:
				continue
			default:
				line, col := st.Pos()
				return nil, newError(
					"SyntaxError",
					line,
					col,
					p.source,
					"Loose top-level statements are not allowed in a runbook file with 'step' blocks",
					"Files containing 'step' blocks cannot mix loose top-level statements; move setup and summary statements inside 'step ... end' blocks.",
				)
			}
		}
	} else if !p.allowTopLevelStatements {
		for _, st := range prog.Body {
			switch s := st.(type) {
			case *ConstDeclStmt, *SayStmt, *ExprStmt, *ReturnStmt, *LoopStopStmt, *VoidReturnStmt:
				continue
			case *AssignStmt:
				return nil, newError(
					"SyntaxError",
					s.Line,
					s.Col,
					p.source,
					fmt.Sprintf("Top-level variable assignment %q is not allowed", s.Name),
					fmt.Sprintf("Use 'def %s = ...' for a pure constant, or move local variables inside a 'to ... end' procedure or 'step \"...\" ... end' runbook.", s.Name),
				)
			case *CheckGuardStmt, *LoopStmt:
				line, col := st.Pos()
				return nil, newError(
					"SyntaxError",
					line,
					col,
					p.source,
					"Top-level control flow is not allowed",
					"Move control flow inside a 'to ... end' procedure (and call it at top level) or a 'step \"...\" ... end' runbook.",
				)
			case *SpawnStmt:
				return nil, newError(
					"SyntaxError",
					s.Line,
					s.Col,
					p.source,
					"Top-level 'spawn' is not allowed",
					"Move 'spawn' inside a 'to ... end' procedure or 'step \"...\" ... end' runbook.",
				)
			default:
				line, col := st.Pos()
				return nil, newError(
					"SyntaxError",
					line,
					col,
					p.source,
					"Statement is not allowed at top level",
					"Move statements inside a 'to ... end' procedure or 'step \"...\" ... end' runbook.",
				)
			}
		}
	}

	p.resolveDefTextPatterns(prog)
	return prog, nil
}

func (p *Parser) parseFuncDecl() (*FuncDecl, error) {
	toTok := p.advance() // consume `to`
	if !p.check(TOK_IDENT) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Expected function name after 'to', got %q", tok.Lexeme),
			"Example: to greet name ... end",
		)
	}
	nameTok := p.advance()

	var params []string
	for p.check(TOK_IDENT) {
		paramTok := p.advance()
		if _, isBuiltin := builtinArities[paramTok.Lexeme]; isBuiltin {
			return nil, newError(
				"TypeError",
				paramTok.Line,
				paramTok.Col,
				p.source,
				fmt.Sprintf("Cannot name parameter %q the same as a built-in function", paramTok.Lexeme),
				"Choose a domain-specific name (e.g. 'total' instead of 'count', 'kind' instead of 'type').",
			)
		}
		params = append(params, paramTok.Lexeme)
		if p.check(TOK_COMMA) {
			tok := p.current()
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Commas are not allowed in function parameter lists",
				fmt.Sprintf("Write parameters separated by spaces: to %s param1 param2", nameTok.Lexeme),
			)
		}
	}

	var returnType, returnElemType, returnKeyType string
	var returnTypeLine, returnTypeCol int
	if p.check(TOK_AS) {
		asTok := p.current()
		return nil, newError(
			"SyntaxError",
			asTok.Line,
			asTok.Col,
			p.source,
			"Use 'returns <type>' instead of 'as <type>' to declare a function return type",
			fmt.Sprintf("Write: to %s ... returns <type> (e.g. to %s ... returns number)", nameTok.Lexeme, nameTok.Lexeme),
		)
	}
	if p.match(TOK_RETURNS) {
		if p.check(TOK_SEQUENCE_KW) || p.check(TOK_SET_KW) || p.check(TOK_BAG_KW) || p.check(TOK_GRID_KW) {
			cTok := p.advance()
			cKind := cTok.Lexeme
			if !p.match(TOK_OF) {
				tok := p.current()
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					fmt.Sprintf("Expected 'of <type>' after 'returns %s' in function return type", cKind),
					fmt.Sprintf("Write: to %s ... returns %s of <type> (e.g. returns %s of number)", nameTok.Lexeme, cKind, cKind),
				)
			}
			elemName, elemLine, elemCol, err := p.parseNestedTypeTarget(
				fmt.Sprintf("Expected element type ('number', 'text', or a 'def' type) after 'returns %s of'", cKind),
				fmt.Sprintf("Example: to %s ... returns %s of number", nameTok.Lexeme, cKind),
			)
			if err != nil {
				return nil, err
			}
			if elemName == "json" || elemName == "csv" || elemName == "bytes" {
				return nil, newError(
					"TypeError",
					elemLine,
					elemCol,
					p.source,
					fmt.Sprintf("%q is a conversion/I/O format, not a valid %s element return type", elemName, cKind),
					fmt.Sprintf("Return a '%s of <def>' record, '%s of text', or '%s of number' instead.", cKind, cKind, cKind),
				)
			}
			returnType = cKind + "<" + elemName + ">"
			returnElemType = elemName
			returnTypeLine, returnTypeCol = cTok.Line, cTok.Col
		} else if p.check(TOK_MAP_KW) {
			mTok := p.advance()
			valName, keyName, valLine, valCol, keyLine, keyCol, err := p.parseMapTypeSpec("returns map")
			if err != nil {
				return nil, err
			}
			if valName == "json" || valName == "csv" || valName == "bytes" {
				return nil, newError(
					"TypeError",
					valLine,
					valCol,
					p.source,
					fmt.Sprintf("%q is a conversion/I/O format, not a valid map value return type", valName),
					"Return a 'map of <Val> by <Key>' with 'text', 'number', a 'def' record, or a union instead.",
				)
			}
			if keyName == "json" || keyName == "csv" || keyName == "bytes" {
				return nil, newError(
					"TypeError",
					keyLine,
					keyCol,
					p.source,
					fmt.Sprintf("%q is a conversion/I/O format, not a valid map key return type", keyName),
					"Return a 'map of <Val> by <Key>' with a hashable key type such as 'text' or 'number'.",
				)
			}
			returnType = "map<" + keyName + "," + valName + ">"
			returnElemType = valName
			returnKeyType = keyName
			returnTypeLine, returnTypeCol = mTok.Line, mTok.Col
		} else {
			tName, tLine, tCol, err := p.parseTypeTarget(
				"Expected return type ('number', 'text', 'sequence/set/bag of <type>', 'map of <Val> by <Key>', or a 'def' type) after 'returns'",
				fmt.Sprintf("Example: to %s ... returns number", nameTok.Lexeme),
			)
			if err != nil {
				return nil, err
			}
			if tName == "json" || tName == "csv" || tName == "bytes" {
				return nil, newError(
					"TypeError",
					tLine,
					tCol,
					p.source,
					fmt.Sprintf("%q is a conversion/I/O format, not a valid function return type", tName),
					"Return a 'def' record, 'text', 'number', 'sequence/set/bag of <type>', or 'map of <Val> by <Key>' instead.",
				)
			}
			returnType = tName
			returnTypeLine, returnTypeCol = tLine, tCol
		}
		if p.check(TOK_OR) {
			tok := p.current()
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"'or' fallback cannot be used in a function return type declaration",
				fmt.Sprintf("Declare only the return type: to %s ... returns %s", nameTok.Lexeme, formatReturnTypeDisplay(returnType, returnElemType, returnKeyType)),
			)
		}
	}

	if arrowTok := p.current(); p.match(TOK_ARROW) {
		return p.parseSingleLineFuncDecl(toTok, nameTok, params, returnType, returnElemType, returnKeyType, returnTypeLine, returnTypeCol, arrowTok)
	}

	if !p.check(TOK_NEWLINE) && !p.check(TOK_EOF) && !p.check(TOK_END) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Unexpected %q in function header", tok.Lexeme),
			fmt.Sprintf("Write 'to %s param1 param2' followed by a new line.", nameTok.Lexeme),
		)
	}
	p.skipNewlines()
	p.pushBlock("to", nameTok.Lexeme, toTok.Line)
	defer p.popBlock()

	body, err := p.parseBlockBody(toTok, fmt.Sprintf("Function 'to %s' is missing a closing 'end'", nameTok.Lexeme), "Every 'to ...' block must end with 'end' on its own line.", p.parseStmt)
	if err != nil {
		return nil, err
	}

	if !p.match(TOK_END) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Expected 'end' to close function %q", nameTok.Lexeme),
			"Add 'end' after the function body.",
		)
	}

	return &FuncDecl{
		Line: toTok.Line, Col: toTok.Col,
		Name:           nameTok.Lexeme,
		Params:         params,
		ReturnType:     returnType,
		ReturnElemType: returnElemType,
		ReturnKeyType:  returnKeyType,
		ReturnTypeLine: returnTypeLine,
		ReturnTypeCol:  returnTypeCol,
		Body:           body,
	}, nil
}

func (p *Parser) parseSingleLineFuncDecl(toTok, nameTok Token, params []string, returnType, returnElemType, returnKeyType string, returnTypeLine, returnTypeCol int, arrowTok Token) (*FuncDecl, error) {
	if returnType == "" {
		return nil, newError(
			"SyntaxError",
			arrowTok.Line,
			arrowTok.Col,
			p.source,
			fmt.Sprintf("Single-line 'to %s ... -> <expr>' requires an explicit 'returns <type>'", nameTok.Lexeme),
			fmt.Sprintf("Add 'returns <type>' before '->' (e.g. 'to %s ... returns number -> <expr>'), or use a multi-line 'to %s ... end' block for void procedures.", nameTok.Lexeme, nameTok.Lexeme),
		)
	}
	prevArrowLine, err := p.enterArrowLine(arrowTok)
	if err != nil {
		return nil, err
	}
	defer func() { p.arrowLine = prevArrowLine }()

	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) || p.check(TOK_END) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Single-line 'to %s ... -> <expr>' cannot span multiple lines or end with 'end'", nameTok.Lexeme),
			fmt.Sprintf("Put the return expression on the same line right after '->' (with no 'end'), or omit '->' on the header for a multi-line 'to %s ... end' block.", nameTok.Lexeme),
		)
	}
	if startErr := p.validateArrowExprStart(); startErr != nil {
		return nil, startErr
	}
	val, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if p.pos > 0 && p.tokens[p.pos-1].Line != arrowTok.Line {
		tok := p.tokens[p.pos-1]
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Single-line 'to %s ... -> <expr>' must stay on one line", nameTok.Lexeme),
			fmt.Sprintf("Keep the return expression on one line, or omit '->' on the header for a multi-line 'to %s ... end' block.", nameTok.Lexeme),
		)
	}
	if p.check(TOK_END) {
		endTok := p.current()
		return nil, newError(
			"SyntaxError",
			endTok.Line,
			endTok.Col,
			p.source,
			fmt.Sprintf("Single-line 'to %s ... -> <expr>' cannot end with 'end'", nameTok.Lexeme),
			fmt.Sprintf("Remove the trailing 'end' (single-line 'to ... returns <type> -> <expr>' ends at the line break), or omit '->' on the header for a multi-line 'to %s ... end' block.", nameTok.Lexeme),
		)
	}
	if p.check(TOK_ELSE) {
		elseTok := p.current()
		return nil, newError(
			"SyntaxError",
			elseTok.Line,
			elseTok.Col,
			p.source,
			"Unexpected 'else' after single-line 'to' declaration",
			"Remove 'else' or use a multi-line 'to ... end' block.",
		)
	}
	if err := p.expectStmtEnd(fmt.Sprintf("single-line 'to %s' declaration", nameTok.Lexeme)); err != nil {
		return nil, err
	}
	return &FuncDecl{
		Line: toTok.Line, Col: toTok.Col,
		Name:           nameTok.Lexeme,
		Params:         params,
		ReturnType:     returnType,
		ReturnElemType: returnElemType,
		ReturnKeyType:  returnKeyType,
		ReturnTypeLine: returnTypeLine,
		ReturnTypeCol:  returnTypeCol,
		Body: []Stmt{
			&ReturnStmt{Line: arrowTok.Line, Col: arrowTok.Col, Value: val},
		},
	}, nil
}

func formatReturnTypeDisplay(retType, elemType, keyType string) string {
	if keyType != "" && elemType != "" && strings.HasPrefix(retType, "map<") {
		return "map of " + elemType + " by " + keyType
	}
	if elemType != "" {
		for _, kind := range []string{"set", "bag", "sequence", "grid"} {
			if strings.HasPrefix(retType, kind+"<") {
				return kind + " of " + elemType
			}
		}
		return "sequence of " + elemType
	}
	return retType
}

func (p *Parser) isUnionDelimiter(t TokenType) bool {
	switch t {
	case TOK_PIPE, TOK_NEWLINE, TOK_EOF, TOK_END, TOK_ELSE:
		return true
	default:
		return false
	}
}

func isComparisonOp(t TokenType) bool {
	return t == TOK_LT || t == TOK_LTE || t == TOK_GT || t == TOK_GTE
}

func (p *Parser) parseNumberConstraint() (Expr, error) {
	numTok := p.advance() // consume `number`
	var bounds []NumberBound
	for isComparisonOp(p.current().Type) {
		opTok := p.advance()
		valExpr, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		bounds = append(bounds, NumberBound{
			Line:  opTok.Line,
			Col:   opTok.Col,
			Op:    opTok.Lexeme,
			Value: valExpr,
		})
		if !p.match(TOK_AND) {
			break
		}
		if !isComparisonOp(p.current().Type) {
			tok := p.current()
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				fmt.Sprintf("Expected comparison operator (<, <=, >, >=) after 'and' in number constraint, got %q", tok.Lexeme),
				"Example: def Port = number >= 1 and <= 65535",
			)
		}
	}
	return &NumberConstraintExpr{
		Line: numTok.Line, Col: numTok.Col,
		Bounds: bounds,
	}, nil
}

func (p *Parser) parseDefInterpOrPattern() (Expr, bool, error) {
	tok := p.current()
	segments := make([]TextPatternSegment, 0, len(tok.Segments))
	var rawBuilder strings.Builder
	hasRepeat := false
	hasGeneralExpr := false

	for _, seg := range tok.Segments {
		if !seg.IsExpr {
			rawBuilder.WriteString(seg.Text)
			if seg.Text != "" {
				segments = append(segments, TextPatternSegment{
					Line:    seg.Line,
					Col:     seg.Col,
					IsExpr:  false,
					Literal: seg.Text,
				})
			}
			continue
		}

		rawBuilder.WriteByte('{')
		rawBuilder.WriteString(seg.Text)
		rawBuilder.WriteByte('}')

		subTokens, err := NewLexer(seg.Text).Tokenize()
		if err != nil {
			if eErr, ok := err.(*EaseError); ok {
				errLine, errCol := offsetSourcePos(eErr.Line, eErr.Col, seg.Line, seg.Col)
				return nil, false, newError("SyntaxError", errLine, errCol, p.source, eErr.Message, eErr.Hint)
			}
			return nil, false, err
		}
		offsetTokenPositions(subTokens, seg.Line, seg.Col)
		subParser := &Parser{
			tokens:        subTokens,
			source:        p.source,
			depth:         p.depth,
			funcArities:   p.funcArities,
			moduleArities: p.moduleArities,
		}

		var typeRef Expr
		if subParser.check(TOK_IDENT) || (subParser.check(TOK_TEXT) && subParser.peekNext().Type == TOK_DOT) {
			idTok := subParser.advance()
			typeRef = &IdentExpr{Line: idTok.Line, Col: idTok.Col, Name: idTok.Lexeme}
			if subParser.match(TOK_DOT) && subParser.check(TOK_IDENT) {
				fldTok := subParser.advance()
				typeRef = &FieldExpr{
					Line: idTok.Line, Col: idTok.Col,
					Target: typeRef,
					Field:  fldTok.Lexeme,
				}
			}
		}

		if typeRef != nil && subParser.match(TOK_COLON) {
			hasRepeat = true
			numTok := subParser.current()
			if numTok.Type != TOK_NUMBER {
				return nil, false, newError(
					"SyntaxError",
					numTok.Line,
					numTok.Col,
					p.source,
					fmt.Sprintf("Expected positive integer repeat count after ':' in text pattern, got %q", numTok.Lexeme),
					"Example: def CardLast4 = \"{Digit: 4}\"",
				)
			}
			subParser.advance()
			n, convErr := strconv.Atoi(numTok.Lexeme)
			if convErr != nil || n < 1 {
				return nil, false, newError(
					"SyntaxError",
					numTok.Line,
					numTok.Col,
					p.source,
					fmt.Sprintf("Text pattern repeat count after ':' must be a positive integer (>= 1), got %q", numTok.Lexeme),
					"Example: def CardLast4 = \"{Digit: 4}\"",
				)
			}
			if !subParser.check(TOK_EOF) {
				extra := subParser.current()
				return nil, false, newError(
					"SyntaxError",
					extra.Line,
					extra.Col,
					p.source,
					fmt.Sprintf("Unexpected %q in text pattern segment", extra.Lexeme),
					"Use '{Type}' or '{Type: N}' in text pattern definitions.",
				)
			}
			segments = append(segments, TextPatternSegment{
				Line:    seg.Line,
				Col:     seg.Col,
				IsExpr:  true,
				TypeRef: typeRef,
				Repeat:  n,
			})
			continue
		}

		if typeRef == nil || !subParser.check(TOK_EOF) {
			hasGeneralExpr = true
			continue
		}

		segments = append(segments, TextPatternSegment{
			Line:    seg.Line,
			Col:     seg.Col,
			IsExpr:  true,
			TypeRef: typeRef,
			Repeat:  1,
		})
	}

	if hasRepeat {
		if hasGeneralExpr {
			return nil, false, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Cannot mix type repetition '{Type: N}' with value expressions in 'def'",
				"Use only type references (e.g. \"{Country}-{Digit: 5}\") for text pattern types.",
			)
		}
		p.advance() // consume TOK_INTERP_STRING
		return &TextPatternExpr{
			Line: tok.Line, Col: tok.Col,
			Raw:      rawBuilder.String(),
			Segments: segments,
		}, false, nil
	}

	expr, err := p.parseExpr()
	return expr, false, err
}

func interpToTextPatternIfTypeRefs(e Expr, knownTypes map[string]bool) (*TextPatternExpr, bool) {
	interp, ok := e.(*InterpStringExpr)
	if !ok {
		return nil, false
	}
	var segs []TextPatternSegment
	var rawBuilder strings.Builder
	hasTypeRef := false
	for _, part := range interp.Parts {
		if !part.IsExpr {
			rawBuilder.WriteString(part.Text)
			if part.Text != "" {
				segs = append(segs, TextPatternSegment{
					Line:    interp.Line,
					Col:     interp.Col,
					IsExpr:  false,
					Literal: part.Text,
				})
			}
			continue
		}
		switch pt := part.Expr.(type) {
		case *IdentExpr:
			if !knownTypes[pt.Name] {
				return nil, false
			}
			hasTypeRef = true
			rawBuilder.WriteByte('{')
			rawBuilder.WriteString(pt.Name)
			rawBuilder.WriteByte('}')
			segs = append(segs, TextPatternSegment{
				Line:    pt.Line,
				Col:     pt.Col,
				IsExpr:  true,
				TypeRef: pt,
				Repeat:  1,
			})
		case *FieldExpr:
			id, ok := pt.Target.(*IdentExpr)
			if !ok || !knownTypes[id.Name+"."+pt.Field] {
				return nil, false
			}
			hasTypeRef = true
			rawBuilder.WriteByte('{')
			rawBuilder.WriteString(id.Name)
			rawBuilder.WriteByte('.')
			rawBuilder.WriteString(pt.Field)
			rawBuilder.WriteByte('}')
			segs = append(segs, TextPatternSegment{
				Line:    pt.Line,
				Col:     pt.Col,
				IsExpr:  true,
				TypeRef: pt,
				Repeat:  1,
			})
		default:
			return nil, false
		}
	}
	if !hasTypeRef {
		return nil, false
	}
	l, c := interp.Pos()
	return &TextPatternExpr{
		Line: l, Col: c,
		Raw:      rawBuilder.String(),
		Segments: segs,
	}, true
}

func (p *Parser) resolveDefTextPatterns(prog *Program) {
	if prog == nil {
		return
	}
	knownTypes := make(map[string]bool, len(prog.Unions))
	for _, u := range prog.Unions {
		knownTypes[u.Name] = true
	}
	for _, imp := range prog.Imports {
		if imp.ModuleProg == nil {
			continue
		}
		alias := imp.Alias
		if alias == "" {
			alias = imp.Name
		}
		for _, u := range imp.ModuleProg.Unions {
			knownTypes[alias+"."+u.Name] = true
		}
	}

	changed := true
	for changed {
		changed = false
		keptBody := prog.Body[:0]
		for _, st := range prog.Body {
			if cs, ok := st.(*ConstDeclStmt); ok {
				if pat, isPat := interpToTextPatternIfTypeRefs(cs.Value, knownTypes); isPat {
					prog.Unions = append(prog.Unions, &UnionDecl{
						posInfo:  cs.posInfo,
						Name:     cs.Name,
						Variants: []Expr{pat},
					})
					knownTypes[cs.Name] = true
					changed = true
					continue
				}
			}
			keptBody = append(keptBody, st)
		}
		prog.Body = keptBody
	}

	for _, d := range prog.Defs {
		for i := range d.Fields {
			if pat, isPat := interpToTextPatternIfTypeRefs(d.Fields[i].Default, knownTypes); isPat {
				d.Fields[i].Default = pat
			}
			for j := range d.Fields[i].Allowed {
				if pat, isPat := interpToTextPatternIfTypeRefs(d.Fields[i].Allowed[j], knownTypes); isPat {
					d.Fields[i].Allowed[j] = pat
				}
			}
		}
	}
	for _, u := range prog.Unions {
		for j := range u.Variants {
			if pat, isPat := interpToTextPatternIfTypeRefs(u.Variants[j], knownTypes); isPat {
				u.Variants[j] = pat
			}
		}
	}
}

func (p *Parser) parseUnionOrFieldExpr() (Expr, bool, error) {
	if p.check(TOK_NUMBER_KW) && isComparisonOp(p.peekNext().Type) {
		expr, err := p.parseNumberConstraint()
		return expr, false, err
	}
	if (p.check(TOK_TEXT) || p.check(TOK_NUMBER_KW)) && p.isUnionDelimiter(p.peekNext().Type) {
		tok := p.advance()
		return &IdentExpr{Line: tok.Line, Col: tok.Col, Name: tok.Lexeme}, true, nil
	}
	if p.check(TOK_INTERP_STRING) {
		return p.parseDefInterpOrPattern()
	}
	expr, err := p.parseExpr()
	return expr, false, err
}

func (p *Parser) parseDefOrUnion() (*DefDecl, *UnionDecl, Stmt, error) {
	defTok := p.advance() // consume `def`
	if !p.check(TOK_IDENT) {
		tok := p.current()
		return nil, nil, nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Expected constant, record, or union name after 'def', got %q", tok.Lexeme),
			"Example: def x = 1, def player ... end, or def ticket = \"vip\" | \"standard\"",
		)
	}
	nameTok := p.advance()
	if p.match(TOK_ASSIGN) {
		first, isBaseKw, err := p.parseUnionOrFieldExpr()
		if err != nil {
			return nil, nil, nil, err
		}
		if p.match(TOK_PIPE) {
			variants := []Expr{first}
			for {
				v, _, err := p.parseUnionOrFieldExpr()
				if err != nil {
					return nil, nil, nil, err
				}
				variants = append(variants, v)
				if !p.match(TOK_PIPE) {
					break
				}
			}
			if err := p.expectStmtEnd("union definition"); err != nil {
				return nil, nil, nil, err
			}
			return nil, &UnionDecl{
				Line: defTok.Line, Col: defTok.Col,
				Name:     nameTok.Lexeme,
				Variants: variants,
			}, nil, nil
		}
		if isBaseKw {
			id := first.(*IdentExpr)
			hint := fmt.Sprintf("Add a domain constraint like 'def %s = number >= 0', combine with '|' into a union, or use '%s' directly.", nameTok.Lexeme, id.Name)
			if id.Name == "text" {
				hint = fmt.Sprintf("Add a domain constraint like 'def %s = \"{Digit: 4}\"' or '\"a\" | \"b\"', or use 'text' directly.", nameTok.Lexeme)
			}
			return nil, nil, nil, newError(
				"SyntaxError",
				id.Line,
				id.Col,
				p.source,
				fmt.Sprintf("Constant 'def %s' cannot have bare type %q as value", nameTok.Lexeme, id.Name),
				hint,
			)
		}
		if _, isNumC := first.(*NumberConstraintExpr); isNumC {
			if err := p.expectStmtEnd("domain type definition"); err != nil {
				return nil, nil, nil, err
			}
			return nil, &UnionDecl{
				Line: defTok.Line, Col: defTok.Col,
				Name:     nameTok.Lexeme,
				Variants: []Expr{first},
			}, nil, nil
		}
		if _, isTextPat := first.(*TextPatternExpr); isTextPat {
			if err := p.expectStmtEnd("text pattern definition"); err != nil {
				return nil, nil, nil, err
			}
			return nil, &UnionDecl{
				Line: defTok.Line, Col: defTok.Col,
				Name:     nameTok.Lexeme,
				Variants: []Expr{first},
			}, nil, nil
		}
		if err := p.expectStmtEnd("constant definition"); err != nil {
			return nil, nil, nil, err
		}
		return nil, nil, &ConstDeclStmt{
			Line: defTok.Line, Col: defTok.Col,
			Name:  nameTok.Lexeme,
			Value: first,
		}, nil
	}
	if err := p.expectStmtEnd("def header"); err != nil {
		return nil, nil, nil, err
	}
	p.skipNewlines()

	var fields []DefField
	for !p.check(TOK_END) {
		if p.check(TOK_EOF) {
			return nil, nil, nil, newError(
				"SyntaxError",
				defTok.Line,
				defTok.Col,
				p.source,
				fmt.Sprintf("Record 'def %s' is missing 'end'", nameTok.Lexeme),
				"Close every 'def' block with 'end'.",
			)
		}
		fieldTok, ok := p.matchFieldIdent()
		if !ok {
			tok := p.current()
			return nil, nil, nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				fmt.Sprintf("Expected field name in 'def %s', got %q", nameTok.Lexeme, tok.Lexeme),
				"Write one 'field = default_value' per line.",
			)
		}
		if fieldTok.Lexeme == "index" {
			return nil, nil, nil, newError(
				"SyntaxError",
				fieldTok.Line,
				fieldTok.Col,
				p.source,
				fmt.Sprintf("Field name %q in 'def %s' is reserved for 'it.index' inside 'loop'", fieldTok.Lexeme, nameTok.Lexeme),
				"Choose another field name such as 'idx' or 'pos'.",
			)
		}
		if !p.match(TOK_ASSIGN) {
			tok := p.current()
			return nil, nil, nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				fmt.Sprintf("Expected '=' after field '%s' in 'def %s'", fieldTok.Lexeme, nameTok.Lexeme),
				fmt.Sprintf("Write: %s = <default value>", fieldTok.Lexeme),
			)
		}
		valExpr, isFieldBaseKw, err := p.parseUnionOrFieldExpr()
		if err != nil {
			return nil, nil, nil, err
		}
		if _, isNumC := valExpr.(*NumberConstraintExpr); isNumC {
			return nil, nil, nil, newError(
				"SyntaxError",
				fieldTok.Line,
				fieldTok.Col,
				p.source,
				fmt.Sprintf("Inline domain constraint in record field '%s' of 'def %s' is not allowed", fieldTok.Lexeme, nameTok.Lexeme),
				fmt.Sprintf("Define a named domain type first (e.g. 'def %s_type = number >= 1') and use '%s = %s_type' in 'def %s'.", fieldTok.Lexeme, fieldTok.Lexeme, fieldTok.Lexeme, nameTok.Lexeme),
			)
		}
		if _, isTextPat := valExpr.(*TextPatternExpr); isTextPat {
			return nil, nil, nil, newError(
				"SyntaxError",
				fieldTok.Line,
				fieldTok.Col,
				p.source,
				fmt.Sprintf("Inline text pattern in record field '%s' of 'def %s' is not allowed", fieldTok.Lexeme, nameTok.Lexeme),
				fmt.Sprintf("Define a named pattern type first (e.g. 'def %s_type = \"...\"') and use '%s = %s_type' in 'def %s'.", fieldTok.Lexeme, fieldTok.Lexeme, fieldTok.Lexeme, nameTok.Lexeme),
			)
		}
		var allowed []Expr
		if p.match(TOK_PIPE) {
			allowed = append(allowed, valExpr)
			for {
				optExpr, _, err := p.parseUnionOrFieldExpr()
				if err != nil {
					return nil, nil, nil, err
				}
				allowed = append(allowed, optExpr)
				if !p.match(TOK_PIPE) {
					break
				}
			}
		}
		_ = isFieldBaseKw
		if err := p.expectStmtEnd("def field"); err != nil {
			return nil, nil, nil, err
		}
		fields = append(fields, DefField{
			Line:    fieldTok.Line,
			Col:     fieldTok.Col,
			Name:    fieldTok.Lexeme,
			Default: valExpr,
			Allowed: allowed,
		})
		p.skipNewlines()
	}
	p.advance() // consume `end`

	return &DefDecl{
		Line: defTok.Line, Col: defTok.Col,
		Name:   nameTok.Lexeme,
		Fields: fields,
	}, nil, nil, nil
}

func (p *Parser) parseTopTestBlock() (*CheckBlock, error) {
	tTok := p.advance() // consume `test`
	title := "test"
	if p.check(TOK_STRING) {
		title = p.advance().Lexeme
	}
	p.skipNewlines()

	prevInTest := p.inTestBlock
	p.inTestBlock = true
	defer func() { p.inTestBlock = prevInTest }()
	p.pushBlock("test", title, tTok.Line)
	defer p.popBlock()

	givens, err := p.parseTestGivens()
	if err != nil {
		return nil, err
	}

	body, err := p.parseBlockBody(tTok, "'test' block is missing 'end'", "Close every 'test' block with 'end'.", p.parseTestItem)
	if err != nil {
		return nil, err
	}
	p.advance() // consume `end`

	return &CheckBlock{
		Line: tTok.Line, Col: tTok.Col,
		Title:  title,
		Givens: givens,
		Body:   body,
	}, nil
}

func (p *Parser) isGivenBindingStart() bool {
	return p.current().Type == TOK_IDENT &&
		p.current().Lexeme == "given" &&
		p.peekNext().Type == TOK_IDENT &&
		p.peekAt(2).Type == TOK_IS
}

func (p *Parser) parseTestGivens() ([]GivenBinding, error) {
	var givens []GivenBinding
	for p.isGivenBindingStart() {
		g, err := p.parseGivenBinding()
		if err != nil {
			return nil, err
		}
		givens = append(givens, g)
		p.skipNewlines()
	}
	return givens, nil
}

func (p *Parser) parseGivenBinding() (GivenBinding, error) {
	gTok := p.advance()    // consume `given`
	nameTok := p.advance() // consume `<name>`
	p.advance()            // consume `is`

	domain, err := p.parseGivenDomainExpr()
	if err != nil {
		return GivenBinding{}, err
	}
	if p.check(TOK_PIPE) {
		pipeTok := p.current()
		return GivenBinding{}, newError(
			"SyntaxError",
			pipeTok.Line,
			pipeTok.Col,
			p.source,
			"Inline '|' unions are not allowed in 'given' bindings",
			"Define a named union with 'def' first (e.g. 'def Priority = \"urgent\" | \"low\"'), then write 'given x is Priority'.",
		)
	}
	if err := p.expectStmtEnd("'given' binding"); err != nil {
		return GivenBinding{}, err
	}
	return GivenBinding{
		Line: gTok.Line, Col: gTok.Col,
		Name:   nameTok.Lexeme,
		Domain: domain,
	}, nil
}

func (p *Parser) parseGivenDomainExpr() (Expr, error) {
	tok := p.current()
	if tok.Type == TOK_SEQUENCE_KW {
		return p.parseGivenSequenceDomain()
	}
	if tok.Type == TOK_NUMBER_KW && isComparisonOp(p.peekNext().Type) {
		return p.parseNumberConstraint()
	}
	if tok.Type == TOK_NUMBER_KW || (tok.Type == TOK_TEXT && p.peekNext().Type != TOK_DOT) {
		p.advance()
		return &IdentExpr{Line: tok.Line, Col: tok.Col, Name: tok.Lexeme}, nil
	}
	if tok.Type == TOK_IDENT || (tok.Type == TOK_TEXT && p.peekNext().Type == TOK_DOT) {
		p.advance()
		expr := Expr(&IdentExpr{Line: tok.Line, Col: tok.Col, Name: tok.Lexeme})
		if p.match(TOK_DOT) {
			if !p.check(TOK_IDENT) {
				fldTok := p.current()
				return nil, newError(
					"SyntaxError",
					fldTok.Line,
					fldTok.Col,
					p.source,
					fmt.Sprintf("Expected type name after '%s.' in 'given' binding", tok.Lexeme),
					fmt.Sprintf("Example: given x is %s.MyType", tok.Lexeme),
				)
			}
			fldTok := p.advance()
			expr = &FieldExpr{Line: tok.Line, Col: tok.Col, Target: expr, Field: fldTok.Lexeme}
		}
		return expr, nil
	}
	if tok.Type == TOK_STRING || tok.Type == TOK_INTERP_STRING {
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Inline text patterns or literals are not allowed in 'given' bindings",
			"Define a named pattern or union with 'def' first (e.g. 'def Tag4 = \"{Digit: 4}\"'), then write 'given x is Tag4'.",
		)
	}
	return nil, newError(
		"SyntaxError",
		tok.Line,
		tok.Col,
		p.source,
		fmt.Sprintf("Expected domain type after 'is' in 'given' binding, got %q", tok.Lexeme),
		"Example: given x is Age, given x is sequence of OrderAction, given x is number >= -1000 and <= 1000, or given x is text",
	)
}

func (p *Parser) parseGivenSequenceDomain() (Expr, error) {
	seqTok := p.advance() // consume `sequence`
	if !p.match(TOK_OF) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Expected 'of <Type>' after 'sequence' in 'given' binding",
			"Example: given steps is sequence of OrderAction",
		)
	}
	elemTok := p.current()
	if elemTok.Type == TOK_SEQUENCE_KW {
		return nil, newError(
			"SyntaxError",
			elemTok.Line,
			elemTok.Col,
			p.source,
			"Nested 'sequence of' is not supported in 'given' bindings",
			"Use 'sequence of <Type>' with a scalar, union, pattern, or record element type.",
		)
	}
	if elemTok.Type == TOK_NUMBER_KW && isComparisonOp(p.peekNext().Type) {
		return nil, newError(
			"SyntaxError",
			elemTok.Line,
			elemTok.Col,
			p.source,
			"Inline number bounds are not allowed directly inside 'sequence of'",
			"Define a named domain type first (e.g. 'def Small = number >= 1 and <= 10'), then write 'given xs is sequence of Small'.",
		)
	}
	elemExpr, err := p.parseGivenDomainExpr()
	if err != nil {
		return nil, err
	}
	elemName := ""
	switch ex := elemExpr.(type) {
	case *IdentExpr:
		elemName = ex.Name
	case *FieldExpr:
		if id, ok := ex.Target.(*IdentExpr); ok {
			elemName = id.Name + "." + ex.Field
		}
	}
	if elemName == "" {
		return nil, newError(
			"SyntaxError",
			elemTok.Line,
			elemTok.Col,
			p.source,
			"Expected element type name after 'sequence of' in 'given' binding",
			"Example: given steps is sequence of OrderAction",
		)
	}
	return &TypedSequenceExpr{
		Line: seqTok.Line, Col: seqTok.Col,
		Kind:     "sequence",
		ElemType: elemName,
		TypeLine: elemTok.Line,
		TypeCol:  elemTok.Col,
	}, nil
}

func (p *Parser) parseStepBlock() (*StepBlock, error) {
	sTok := p.advance() // consume `step`
	if p.check(TOK_INTERP_STRING) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'step' title must be a plain string literal (no '{...}' interpolation)",
			"Use a static string literal, e.g. step \"Check config\".",
		)
	}
	if !p.check(TOK_STRING) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Expected string title after 'step'",
			"Example: step \"Build check\" ... end",
		)
	}
	title := p.advance().Lexeme
	if err := p.expectStmtEnd("'step' header"); err != nil {
		return nil, err
	}
	p.skipNewlines()

	prevInStep := p.inStepBlock
	p.inStepBlock = true
	defer func() { p.inStepBlock = prevInStep }()
	p.pushBlock("step", title, sTok.Line)
	defer p.popBlock()

	body, err := p.parseBlockBody(sTok, "'step' block is missing 'end'", "Close every 'step' block with 'end'.", func() (Stmt, error) {
		if p.check(TOK_EXPECT) {
			return p.parseExpectStmt()
		}
		return p.parseStmt()
	})
	if err != nil {
		return nil, err
	}
	p.advance() // consume `end`
	if err := p.expectStmtEnd("'step' block"); err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, newError(
			"TypeError",
			sTok.Line,
			sTok.Col,
			p.source,
			fmt.Sprintf("Step %q has an empty body", title),
			"Add statements or 'expect' checks inside the 'step' block.",
		)
	}
	return &StepBlock{
		Line: sTok.Line, Col: sTok.Col,
		Title: title,
		Body:  body,
	}, nil
}

func (p *Parser) parseTestItem() (Stmt, error) {
	switch p.current().Type {
	case TOK_LOOP, TOK_SAY, TOK_SPAWN, TOK_MATCH:
		return p.parseStmt()
	case TOK_IF:
		tok := p.current()
		if p.peekNext().Type == TOK_NEWLINE {
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Expected condition expression after 'if'",
				"Write a multi-line 'if <cond> ... end' block, or use 'expect <expr>' for test assertions.",
			)
		}
		stmt, err := p.parseCheckGuardStmt()
		if err != nil {
			return nil, err
		}
		if chk, ok := stmt.(*CheckGuardStmt); ok && !chk.IsEffectBlock {
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Single-line 'if ... ->' is not used in 'test'; use 'expect ...' for assertions or a multi-line 'if <cond> ... end' block",
				"Prefix test assertions with 'expect', e.g. 'expect x is 5', or omit '->' for a multi-line 'if <cond> ... end' block.",
			)
		}
		return stmt, nil
	case TOK_EXPECT:
		return p.parseExpectStmt()
	}
	if p.isGivenBindingStart() {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'given' bindings must appear at the top of the 'test' block before any setup statements or 'expect' assertions",
			"Move all 'given ... is ...' lines to the top of the 'test' block.",
		)
	}
	if p.current().Type == TOK_IDENT && p.peekNext().Type == TOK_ASSIGN {
		return p.parseStmt()
	}
	if p.current().Type == TOK_IDENT && (p.current().Lexeme == "check" || p.current().Lexeme == "return") {
		return p.parseStmt()
	}

	p.disallowTopIs = true
	expr, err := p.parseExpr()
	p.disallowTopIs = false
	if err != nil {
		return nil, err
	}
	if err := p.checkNoFieldOrIndexAssign(expr); err != nil {
		return nil, err
	}
	line, col := expr.Pos()

	if p.check(TOK_IS) || p.check(TOK_ARROW) || isConditionExpr(expr) {
		return nil, newError(
			"SyntaxError",
			line,
			col,
			p.source,
			"Test assertions must start with 'expect'",
			"Prefix test assertions with 'expect', e.g. 'expect x is 5'.",
		)
	}

	if err := p.expectStmtEnd("test statement"); err != nil {
		return nil, err
	}
	switch ex := expr.(type) {
	case *CallExpr:
		return &ExprStmt{Line: line, Col: col, Expression: expr}, nil
	case *CastExpr:
		if call, isCall := ex.Target.(*CallExpr); isCall && call.Module != "" && call.Callee == "save" {
			return &ExprStmt{Line: line, Col: col, Expression: expr}, nil
		}
	}
	return nil, newError(
		"SyntaxError",
		line,
		col,
		p.source,
		"Test assertions must start with 'expect'",
		"Prefix test assertions with 'expect', e.g. 'expect x is 5'.",
	)
}

func (p *Parser) parseExpectStmt() (Stmt, error) {
	expTok := p.advance() // consume `expect`
	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		return nil, newError(
			"SyntaxError",
			expTok.Line,
			expTok.Col,
			p.source,
			"Expected assertion expression after 'expect'",
			"Write e.g. 'expect x is 5' or 'expect size xs > 0'.",
		)
	}

	p.disallowTopIs = true
	expr, err := p.parseExpr()
	p.disallowTopIs = false
	if err != nil {
		return nil, err
	}
	if err := p.checkNoFieldOrIndexAssign(expr); err != nil {
		return nil, err
	}
	line, col := expTok.Line, expTok.Col

	if p.check(TOK_ARROW) {
		arrowTok := p.current()
		return nil, newError(
			"SyntaxError",
			arrowTok.Line,
			arrowTok.Col,
			p.source,
			"'expect ... -> ... end' error blocks have been removed from Ease",
			"Model expected failures as explicit 'def' unions/records or 'or <fallback>' and assert the concrete outcome.",
		)
	}

	if p.match(TOK_IS) {
		negated := p.match(TOK_NOT)
		isBareContainerType := (p.check(TOK_SEQUENCE_KW) || p.check(TOK_SET_KW) || p.check(TOK_BAG_KW) || p.check(TOK_MAP_KW) || p.check(TOK_GRID_KW)) && p.isTypeAssertionEnd(p.peekNext().Type)
		if (p.check(TOK_TEXT) && p.peekNext().Type != TOK_DOT) || p.check(TOK_NUMBER_KW) || isBareContainerType {
			typeTok := p.advance()
			if err := p.expectStmtEnd("'is' type assertion"); err != nil {
				return nil, err
			}
			tc := &TypeCheckExpr{
				Line: line, Col: col,
				Target:   expr,
				TypeName: typeTok.Lexeme,
				Negated:  negated,
			}
			return &CheckIsStmt{
				Line: line, Col: col,
				Actual:   tc,
				Expected: &BoolExpr{Line: line, Col: col, Value: true},
			}, nil
		}
		rhs, err := p.parseTerm()
		if err != nil {
			return nil, err
		}
		if p.check(TOK_AND) || p.check(TOK_OR) {
			op := "is"
			if negated {
				op = "is-not"
			}
			cond := Expr(&BinaryExpr{Line: line, Col: col, Left: expr, Op: op, Right: rhs})
			cond, err = p.parseLogicTail(cond)
			if err != nil {
				return nil, err
			}
			if err := p.expectStmtEnd("test condition"); err != nil {
				return nil, err
			}
			return &CheckCondStmt{Line: line, Col: col, Condition: cond}, nil
		}
		if negated {
			if err := p.expectStmtEnd("'is not' assertion"); err != nil {
				return nil, err
			}
			return &CheckIsNotStmt{Line: line, Col: col, Actual: expr, Unexpected: rhs}, nil
		}
		if err := p.expectStmtEnd("'is' assertion"); err != nil {
			return nil, err
		}
		return &CheckIsStmt{Line: line, Col: col, Actual: expr, Expected: rhs}, nil
	}

	if err := p.expectStmtEnd("test assertion"); err != nil {
		return nil, err
	}
	return &CheckCondStmt{Line: line, Col: col, Condition: expr}, nil
}
