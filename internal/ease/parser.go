package ease

import (
	"fmt"
	"path/filepath"
	"strings"
)

const maxParseDepth = 256

type openBlock struct {
	kind       string
	name       string
	line       int
	lastIfLine int
}

// Parser converts Ease tokens into an AST Program using recursive descent.
type Parser struct {
	tokens             []Token
	source             string
	sourcePath         string
	pos                int
	depth              int
	disallowTopIs      bool
	stopChainedIs      bool
	disallowAs         bool
	disallowWhere      bool
	disallowWith       bool
	arrowLine          int
	inCallArg          bool
	inTestBlock        bool
	inSingleLineWith   bool
	blockStack         []openBlock
	funcArities        map[string]int
	moduleArities      map[string]map[string]int
	stdModuleOrigNames map[string]string
	fileImports        map[string]*Program
	fileImportSrcs     map[string]string
}

func (p *Parser) enterArrowLine(arrowTok Token) (int, error) {
	if p.arrowLine == arrowTok.Line {
		return 0, newError(
			"SyntaxError",
			arrowTok.Line,
			arrowTok.Col,
			p.source,
			"Only one '->' is allowed per line",
			"Bind intermediate results to a variable on the previous line, or use a multi-line block.",
		)
	}
	prev := p.arrowLine
	p.arrowLine = arrowTok.Line
	return prev, nil
}

func (p *Parser) pushBlock(kind, name string, line int) {
	p.blockStack = append(p.blockStack, openBlock{kind: kind, name: name, line: line})
}

func (p *Parser) popBlock() {
	if len(p.blockStack) > 0 {
		p.blockStack = p.blockStack[:len(p.blockStack)-1]
	}
}

func (p *Parser) recordEnclosingIf(line int) {
	for i := len(p.blockStack) - 1; i >= 0; i-- {
		if p.blockStack[i].kind == "to" || p.blockStack[i].kind == "test" {
			p.blockStack[i].lastIfLine = line
			return
		}
	}
}

func (p *Parser) unclosedBlockHint(startingTok, fallback string) string {
	if len(p.blockStack) == 0 {
		return fallback
	}
	top := p.blockStack[len(p.blockStack)-1]
	if top.kind == "if" {
		return fmt.Sprintf("Unclosed 'if' block started at line %d — add '-> <value | stop | end>' on line %d for a single-line guard, or close the 'if' block with its own 'end'.", top.line, top.line)
	}
	if top.kind == "to" && top.lastIfLine > 0 {
		return fmt.Sprintf("Function 'to %s' (started at line %d) is still open — check whether 'if' at line %d is missing '-> <value | stop | end>' or an extra 'end'.", top.name, top.line, top.lastIfLine)
	}
	label := top.kind
	if top.kind == "to" && top.name != "" {
		label = "to " + top.name
	}
	return fmt.Sprintf("Unclosed '%s' block started at line %d; close it with 'end' before starting '%s'.", label, top.line, startingTok)
}

func (p *Parser) eofBlockHint(fallback string) string {
	if len(p.blockStack) == 0 {
		return fallback
	}
	top := p.blockStack[len(p.blockStack)-1]
	if top.kind == "if" {
		return fmt.Sprintf("Unclosed 'if' block started at line %d — add '-> <value | stop | end>' on line %d for a single-line guard, or close the 'if' block with 'end'.", top.line, top.line)
	}
	if top.kind == "to" && top.lastIfLine > 0 {
		return fmt.Sprintf("Function 'to %s' (started at line %d) is still open — check whether 'if' at line %d is missing '-> <value | stop | end>' or an extra 'end'.", top.name, top.line, top.lastIfLine)
	}
	label := top.kind
	if top.kind == "to" && top.name != "" {
		label = "to " + top.name
	}
	return fmt.Sprintf("Unclosed '%s' block started at line %d. %s", label, top.line, fallback)
}

func (p *Parser) enterDepth() error {
	p.depth++
	if p.depth > maxParseDepth {
		tok := p.current()
		return newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Nesting deeper than %d levels", maxParseDepth),
			"Simplify deeply nested parentheses, expressions, or blocks.",
		)
	}
	return nil
}

func (p *Parser) exitDepth() {
	p.depth--
}

// ParseProgram lexes and parses `source` into a complete Program AST.
func ParseProgram(source string) (*Program, error) {
	return ParseProgramFromFile(source, "")
}

// ParseProgramFromFile lexes and parses `source` resolving relative file imports against `filePath`.
func ParseProgramFromFile(source, filePath string) (*Program, error) {
	return parseProgramWithContext(source, filePath, map[string]bool{}, nil, nil, false, false)
}

// ParseProgramWithArities lexes and parses `source` with pre-populated function arities (e.g. for REPL chunks).
func ParseProgramWithArities(source string, extraArities map[string]int) (*Program, error) {
	return parseProgramWithContext(source, "", map[string]bool{}, nil, extraArities, false, false)
}

// ParseProgramForRepl parses and validates an interactive REPL chunk, allowing the final
// top-level non-condition expression to be printed while enforcing all file rules everywhere else.
func ParseProgramForRepl(source string) (*Program, error) {
	return parseProgramWithContext(source, "", map[string]bool{}, nil, nil, false, true)
}

// ParseProgramFromFileForRepl is like ParseProgramForRepl with relative file imports resolved against filePath.
func ParseProgramFromFileForRepl(source, filePath string) (*Program, error) {
	return parseProgramWithContext(source, filePath, map[string]bool{}, nil, nil, false, true)
}

// ParseProgramWithAritiesForRepl parses an interactive debugger/watch expression with pre-populated arities.
func ParseProgramWithAritiesForRepl(source string, extraArities map[string]int) (*Program, error) {
	return parseProgramWithContext(source, "", map[string]bool{}, nil, extraArities, false, true)
}

func parseProgramWithSeen(source string, seen map[string]bool) (*Program, error) {
	return parseProgramWithContext(source, "", seen, nil, nil, false, false)
}

func parseProgramWithContext(source, sourcePath string, seen map[string]bool, activeStack []string, extraArities map[string]int, allowInternalBuiltins bool, allowTrailingValueExpr bool) (*Program, error) {
	tokens, err := NewLexer(source).Tokenize()
	if err != nil {
		return nil, err
	}
	if sourcePath != "" {
		if abs, absErr := filepath.Abs(sourcePath); absErr == nil {
			sourcePath = abs
		}
		if len(activeStack) == 0 {
			activeStack = []string{sourcePath}
		}
	}
	p := &Parser{
		tokens:             tokens,
		source:             source,
		sourcePath:         sourcePath,
		moduleArities:      make(map[string]map[string]int),
		stdModuleOrigNames: make(map[string]string),
		fileImports:        make(map[string]*Program),
		fileImportSrcs:     make(map[string]string),
	}
	arities, err := p.collectSignatures(seen, activeStack, extraArities)
	if err != nil {
		return nil, err
	}
	p.funcArities = arities
	prog, err := p.parseProgram()
	if err != nil {
		return nil, err
	}
	if err := resolveProgramImports(prog, source, seen); err != nil {
		return nil, err
	}
	if err := validateProgramTypesWithOptions(prog, source, allowInternalBuiltins, allowTrailingValueExpr); err != nil {
		return nil, err
	}
	return prog, nil
}

func isFieldIdentToken(t TokenType) bool {
	switch t {
	case TOK_IDENT, TOK_NUMBER_KW, TOK_TEXT, TOK_SEQUENCE_KW, TOK_SET_KW, TOK_BAG_KW, TOK_MAP_KW, TOK_GRID_KW, TOK_FIRST, TOK_LAST, TOK_GET:
		return true
	default:
		return false
	}
}

func (p *Parser) matchFieldIdent() (Token, bool) {
	if isFieldIdentToken(p.current().Type) {
		return p.advance(), true
	}
	return Token{}, false
}

func (p *Parser) current() Token {
	if p.pos >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[p.pos]
}

func (p *Parser) peekNext() Token {
	if p.pos+1 >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[p.pos+1]
}

func (p *Parser) advance() Token {
	tok := p.current()
	if p.pos < len(p.tokens)-1 {
		p.pos++
	}
	return tok
}

func (p *Parser) check(t TokenType) bool {
	return p.current().Type == t
}

func (p *Parser) match(types ...TokenType) bool {
	for _, t := range types {
		if p.check(t) {
			p.advance()
			return true
		}
	}
	return false
}

func (p *Parser) skipNewlines() {
	for p.check(TOK_NEWLINE) {
		p.advance()
	}
}

func minusSpaceHint(tok Token, defaultHint string) string {
	if tok.Type == TOK_NUMBER && strings.HasPrefix(tok.Lexeme, "-") {
		return "Put spaces around '-' for subtraction (e.g. 'x - 2'); '-2' without a space is parsed as a negative number argument."
	}
	return defaultHint
}

func (p *Parser) expectStmtEnd(context string) error {
	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) || p.check(TOK_END) || p.check(TOK_ELSE) {
		p.skipNewlines()
		return nil
	}
	tok := p.current()
	hint := "Put each statement on its own line."
	if tok.Type == TOK_COMMA {
		hint = "Commas are only used in lists (e.g. list 1, 2, 3), not in function calls or statements."
	}
	hint = minusSpaceHint(tok, hint)
	return newError(
		"SyntaxError",
		tok.Line,
		tok.Col,
		p.source,
		fmt.Sprintf("Unexpected %q after %s", tok.Lexeme, context),
		hint,
	)
}

func (p *Parser) parseStmt() (Stmt, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	tok := p.current()
	switch tok.Type {
	case TOK_SAY:
		p.advance()
		val, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if err := p.expectStmtEnd("'say' statement"); err != nil {
			return nil, err
		}
		return &SayStmt{posInfo: posInfo{Line: tok.Line, Col: tok.Col}, Value: val}, nil
	case TOK_LOOP:
		return p.parseLoopStmt()
	case TOK_FOR:
		return p.parseForEachStmt()
	case TOK_IF:
		return p.parseCheckGuardStmt()
	case TOK_EXPECT:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'expect' can only be used inside a 'test ... end' block; use 'if' for runtime guards",
			"Write 'if <cond> -> ...' or 'if <cond> ... end' for runtime guards, and 'expect ...' only inside 'test ... end'.",
		)
	case TOK_MATCH:
		return p.parseMatchStmt()
	case TOK_SWARM:
		return p.parseSwarmLoopStmt()
	case TOK_SPAWN:
		return p.parseSpawnStmt()
	case TOK_ARROW:
		arrowTok := p.advance()
		return p.parseArrowAction(arrowTok)
	case TOK_TAKE:
		return p.parseTakeStmt()
	case TOK_ELSE:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Unexpected 'else' outside a multi-line 'if' or 'match' block",
			"Single-line 'if <cond> -> <val>' cannot be followed by 'else'. Omit '->' for an 'if <cond> ... else ... end' block.",
		)
	case TOK_TO:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Nested 'to' function definitions are not allowed inside blocks",
			p.unclosedBlockHint("to", "Define functions with 'to ... end' at the top level of the file."),
		)
	case TOK_DEF:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Nested 'def' record definitions are not allowed inside blocks",
			p.unclosedBlockHint("def", "Define records with 'def ... end' at the top level of the file."),
		)
	case TOK_TEST:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Nested 'test' blocks are not allowed inside functions or statements",
			p.unclosedBlockHint("test", "Close the enclosing block with 'end' before starting a 'test ... end' block."),
		)
	default:
		if tok.Type == TOK_IDENT && p.peekNext().Type != TOK_ASSIGN {
			if tok.Lexeme == "fail" {
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					"'fail' has been removed from Ease",
					"'fail' was removed; return an explicit error union/record with '-> ...' instead.",
				)
			}
			if tok.Lexeme == "decode_json" {
				return nil, newError(
					"TypeError",
					tok.Line,
					tok.Col,
					p.source,
					"'decode_json' was removed from Ease",
					"Use '<text> as json' or 'load <path> as json' instead.",
				)
			}
			if tok.Lexeme == "encode_json" {
				return nil, newError(
					"TypeError",
					tok.Line,
					tok.Col,
					p.source,
					"'encode_json' was removed from Ease",
					"Use '<value> as json' or 'save <path> <value> as json' instead.",
				)
			}
			if tok.Lexeme == "check" {
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					"'check' was replaced: use 'if' for conditions/guards, or 'expect' for assertions inside 'test' blocks",
					"Replace 'check <cond> -> ...' / 'check <cond> ... end' with 'if', or use 'expect ...' inside 'test ... end'.",
				)
			}
			if tok.Lexeme == "return" {
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					"Ease has no 'return' keyword: use '-> <value>' to return a value, or '-> end' to exit a void procedure early",
					"Write '-> <value>' in a value-returning function, or '-> end' in a void 'to' procedure.",
				)
			}
			if tok.Lexeme == "for" {
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					"'for' loops were removed; use 'loop' instead",
					"Write: loop items ... end (access the current item via 'it' and index via 'it.index').",
				)
			}
			if tok.Lexeme == "repeat" {
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					"'repeat' loops were removed; use 'loop range' instead",
					"Write: loop range 1 N ... end",
				)
			}
		}
		if tok.Type == TOK_SET_KW && p.peekNext().Type == TOK_IDENT && p.pos+2 < len(p.tokens) && p.tokens[p.pos+2].Type == TOK_ASSIGN {
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"'set' is not an assignment keyword in Ease",
				"Assign variables directly without 'set' (e.g. 'x = 1'), or build a set collection with 's = set 1, 2, 3'.",
			)
		}
		if tok.Type == TOK_IDENT && p.peekNext().Type == TOK_ASSIGN {
			return p.parseBareAssignStmt()
		}
		expr, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if err := p.checkNoFieldOrIndexAssign(expr); err != nil {
			return nil, err
		}
		if err := p.expectStmtEnd("expression"); err != nil {
			return nil, err
		}
		return &ExprStmt{posInfo: posInfo{Line: tok.Line, Col: tok.Col}, Expression: expr}, nil
	}
}

func (p *Parser) checkNoFieldOrIndexAssign(expr Expr) error {
	if !p.check(TOK_ASSIGN) {
		return nil
	}
	eqTok := p.current()
	switch target := expr.(type) {
	case *FieldExpr:
		if id, ok := target.Target.(*IdentExpr); ok && (p.moduleArities[id.Name] != nil || p.stdModuleOrigNames[id.Name] != "") {
			return newError(
				"SyntaxError",
				eqTok.Line,
				eqTok.Col,
				p.source,
				fmt.Sprintf("Cannot reassign module member '%s.%s'", id.Name, target.Field),
				"Module constants and definitions are read-only.",
			)
		}
		return newError(
			"SyntaxError",
			eqTok.Line,
			eqTok.Col,
			p.source,
			fmt.Sprintf("Cannot mutate field '.%s' in place; values in Ease are immutable", target.Field),
			fmt.Sprintf("Create an updated copy with 'with': '<var> = <record> with %s = <value>'.", target.Field),
		)
	case *LookupExpr:
		return newError(
			"SyntaxError",
			eqTok.Line,
			eqTok.Col,
			p.source,
			"Cannot mutate sequence element in place; sequences in Ease are immutable",
			"Create an updated copy with 'update': 'xs = update xs <pos> <value>'.",
		)
	}
	return nil
}

func (p *Parser) parseBareAssignStmt() (Stmt, error) {
	nameTok := p.advance()
	if _, isBuiltin := builtinArities[nameTok.Lexeme]; isBuiltin {
		return nil, newError(
			"TypeError",
			nameTok.Line,
			nameTok.Col,
			p.source,
			fmt.Sprintf("Cannot name variable %q the same as a built-in function", nameTok.Lexeme),
			"Choose a domain-specific name (e.g. 'total' instead of 'count', 'kind' instead of 'type').",
		)
	}
	p.advance() // '='
	val, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if err := p.expectStmtEnd("assignment"); err != nil {
		return nil, err
	}
	return &AssignStmt{posInfo: posInfo{Line: nameTok.Line, Col: nameTok.Col}, Name: nameTok.Lexeme, Value: val}, nil
}

func (p *Parser) parseLoopStmt() (Stmt, error) {
	loopTok := p.advance()
	if !p.check(TOK_NEWLINE) && !p.check(TOK_EOF) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'loop' is exclusively for infinite loops and takes no iterable",
			"Use 'for each in <sequence> ... end' (or 'for each in range 1 5 ... end') to iterate over items, and 'loop ... end' only for infinite loops with '-> stop' or '-> <value>'.",
		)
	}

	p.skipNewlines()
	p.pushBlock("loop", "", loopTok.Line)
	defer p.popBlock()

	var body []Stmt
	for !p.check(TOK_END) {
		if p.check(TOK_EOF) {
			return nil, newError(
				"SyntaxError",
				loopTok.Line,
				loopTok.Col,
				p.source,
				"'loop' is missing 'end'",
				p.eofBlockHint("Close every 'loop' block with 'end'."),
			)
		}
		var s Stmt
		var err error
		if p.inTestBlock {
			s, err = p.parseTestItem()
		} else {
			s, err = p.parseStmt()
		}
		if err != nil {
			return nil, err
		}
		body = append(body, s)
		p.skipNewlines()
	}
	p.advance() // consume `end`
	if err := p.expectStmtEnd("'loop' block"); err != nil {
		return nil, err
	}

	return &LoopStmt{
		posInfo:  posInfo{Line: loopTok.Line, Col: loopTok.Col},
		Iterable: nil,
		Body:     body,
	}, nil
}

// parseForEachHeader parses `each in <iterable>` after `TOK_FOR` has been consumed.
func (p *Parser) parseForEachHeader(prefix string, startTok Token) (Expr, error) {
	if p.check(TOK_IDENT) && p.current().Lexeme != "each" && p.peekNext().Type == TOK_IN {
		return nil, newError(
			"SyntaxError",
			p.current().Line,
			p.current().Col,
			p.source,
			fmt.Sprintf("Named loop variables like '%s %s in ...' are not supported", prefix, p.current().Lexeme),
			fmt.Sprintf("Write '%s each in <sequence>' and access the current element via 'it' (and 'it.index').", prefix),
		)
	}
	if !p.check(TOK_IDENT) || p.current().Lexeme != "each" {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Expected 'each' after '%s', got %q", prefix, cur.Lexeme),
			fmt.Sprintf("Write: %s each in <sequence>", prefix),
		)
	}
	p.advance() // consume `each`

	if p.check(TOK_IDENT) && p.peekNext().Type == TOK_IN {
		return nil, newError(
			"SyntaxError",
			p.current().Line,
			p.current().Col,
			p.source,
			fmt.Sprintf("Named loop variables like '%s each %s in ...' are not supported", prefix, p.current().Lexeme),
			fmt.Sprintf("Write '%s each in <sequence>' and access the current element via 'it' (and 'it.index').", prefix),
		)
	}
	if !p.match(TOK_IN) {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Expected 'in' after '%s each', got %q", prefix, cur.Lexeme),
			fmt.Sprintf("Write: %s each in <sequence>", prefix),
		)
	}
	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		return nil, newError(
			"SyntaxError",
			startTok.Line,
			startTok.Col,
			p.source,
			fmt.Sprintf("'%s each in' requires a sequence or 'range start end'", prefix),
			fmt.Sprintf("Write: %s each in items ... end or %s each in range 1 10 ... end", prefix, prefix),
		)
	}

	if p.check(TOK_IDENT) && p.current().Lexeme == "range" {
		rangeTok := p.advance()
		startExpr, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		endExpr, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &CallExpr{
			posInfo: posInfo{Line: rangeTok.Line, Col: rangeTok.Col},
			Callee:  "range",
			Args:    []Expr{startExpr, endExpr},
		}, nil
	}
	return p.parseExpr()
}

func (p *Parser) parseForEachStmt() (Stmt, error) {
	forTok := p.advance() // consume `for`
	iterExpr, err := p.parseForEachHeader("for", forTok)
	if err != nil {
		return nil, err
	}

	p.skipNewlines()
	p.pushBlock("for each", "", forTok.Line)
	defer p.popBlock()

	var body []Stmt
	for !p.check(TOK_END) {
		if p.check(TOK_EOF) {
			return nil, newError(
				"SyntaxError",
				forTok.Line,
				forTok.Col,
				p.source,
				"'for each in' is missing 'end'",
				p.eofBlockHint("Close every 'for each in' block with 'end'."),
			)
		}
		var s Stmt
		var err error
		if p.inTestBlock {
			s, err = p.parseTestItem()
		} else {
			s, err = p.parseStmt()
		}
		if err != nil {
			return nil, err
		}
		body = append(body, s)
		p.skipNewlines()
	}
	p.advance() // consume `end`
	if err := p.expectStmtEnd("'for each in' block"); err != nil {
		return nil, err
	}

	return &LoopStmt{
		posInfo:  posInfo{Line: forTok.Line, Col: forTok.Col},
		Iterable: iterExpr,
		Body:     body,
	}, nil
}

func (p *Parser) parseSwarmLoopStmt() (Stmt, error) {
	ex, err := p.parseSwarmLoopExpr()
	if err != nil {
		return nil, err
	}
	if err := p.expectStmtEnd("'swarm for each in' block"); err != nil {
		return nil, err
	}
	line, col := ex.Pos()
	return &ExprStmt{posInfo: posInfo{Line: line, Col: col}, Expression: ex}, nil
}

func (p *Parser) parseSwarmLoopExpr() (Expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	swarmTok := p.advance() // consume `swarm`
	if !p.match(TOK_FOR) {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Expected 'for each in' after 'swarm', got %q", cur.Lexeme),
			"Write: swarm for each in <sequence_or_range> ... end",
		)
	}

	iterExpr, err := p.parseForEachHeader("swarm for", swarmTok)
	if err != nil {
		return nil, err
	}

	if arrowTok := p.current(); p.match(TOK_ARROW) {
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
				"Expected expression after '->' in single-line 'swarm loop'",
				"Write: swarm loop <list_or_range> -> <expr> (with no 'end'), or put statements on new lines ending with 'end'.",
			)
		}
		if err := p.validateArrowExprStart(); err != nil {
			return nil, err
		}
		val, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return &SwarmLoopExpr{
			posInfo:  posInfo{Line: swarmTok.Line, Col: swarmTok.Col},
			Iterable: iterExpr,
			Body:     []Stmt{&ReturnStmt{posInfo: posInfo{Line: arrowTok.Line, Col: arrowTok.Col}, Value: val}},
		}, nil
	}

	if !p.match(TOK_NEWLINE) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Expected newline after 'swarm loop' iterable",
			"Write 'swarm loop <list_or_range>' followed by body statements on new lines, closing with 'end'.",
		)
	}
	p.skipNewlines()

	prevDisallowAs := p.disallowAs
	prevDisallowWhere := p.disallowWhere
	prevDisallowWith := p.disallowWith
	prevDisallowTopIs := p.disallowTopIs
	prevStopChainedIs := p.stopChainedIs
	prevInCallArg := p.inCallArg
	prevInTestBlock := p.inTestBlock
	p.disallowAs = false
	p.disallowWhere = false
	p.disallowWith = false
	p.disallowTopIs = false
	p.stopChainedIs = false
	p.inCallArg = false
	p.inTestBlock = false
	defer func() {
		p.disallowAs = prevDisallowAs
		p.disallowWhere = prevDisallowWhere
		p.disallowWith = prevDisallowWith
		p.disallowTopIs = prevDisallowTopIs
		p.stopChainedIs = prevStopChainedIs
		p.inCallArg = prevInCallArg
		p.inTestBlock = prevInTestBlock
	}()

	p.pushBlock("swarm loop", "", swarmTok.Line)
	defer p.popBlock()

	var body []Stmt
	for !p.check(TOK_END) {
		if p.check(TOK_EOF) {
			return nil, newError(
				"SyntaxError",
				swarmTok.Line,
				swarmTok.Col,
				p.source,
				"'swarm loop' is missing 'end'",
				p.eofBlockHint("Close every 'swarm loop' block with 'end'."),
			)
		}
		s, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		body = append(body, s)
		p.skipNewlines()
	}
	p.advance() // consume `end`

	return &SwarmLoopExpr{
		posInfo:  posInfo{Line: swarmTok.Line, Col: swarmTok.Col},
		Iterable: iterExpr,
		Body:     body,
	}, nil
}

func (p *Parser) parseSpawnStmt() (Stmt, error) {
	spawnTok := p.advance() // consume `spawn`
	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		return nil, newError(
			"SyntaxError",
			spawnTok.Line,
			spawnTok.Col,
			p.source,
			"'spawn' requires a function call, e.g. 'spawn handle_client conn'",
			"Write: spawn <fn> [arg1 arg2 ...] or spawn <mod>:<fn> [arg1 ...]",
		)
	}
	expr, err := p.parseExpr()
	if err != nil {
		return nil, newError(
			"SyntaxError",
			spawnTok.Line,
			spawnTok.Col,
			p.source,
			"'spawn' requires a function call, e.g. 'spawn handle_client conn'",
			err.Error(),
		)
	}
	call, ok := expr.(*CallExpr)
	if !ok {
		return nil, newError(
			"SyntaxError",
			spawnTok.Line,
			spawnTok.Col,
			p.source,
			"'spawn' requires a function call, e.g. 'spawn handle_client conn'",
			"Define a 'to' function and launch it with 'spawn fn arg1 arg2'.",
		)
	}
	if err := p.expectStmtEnd("'spawn' statement"); err != nil {
		return nil, err
	}
	return &SpawnStmt{
		posInfo: posInfo{Line: spawnTok.Line, Col: spawnTok.Col},
		Call:    call,
	}, nil
}

func (p *Parser) parseTakeStmt() (Stmt, error) {
	takeTok := p.advance() // consume `take`
	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		return nil, newError(
			"SyntaxError",
			takeTok.Line,
			takeTok.Col,
			p.source,
			"'take' requires an inbox expression",
			"Write: take <inbox> ... end",
		)
	}
	inboxExpr, err := p.parseExpr()
	if err != nil {
		return nil, err
	}

	if !p.match(TOK_NEWLINE) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Expected newline after 'take' inbox expression",
			"Write 'take <inbox>' followed by body statements on new lines, closing with 'end'.",
		)
	}
	p.skipNewlines()

	prevInTestBlock := p.inTestBlock
	p.inTestBlock = false
	defer func() { p.inTestBlock = prevInTestBlock }()
	p.pushBlock("take", "", takeTok.Line)
	defer p.popBlock()

	var body []Stmt
	for !p.check(TOK_END) {
		if p.check(TOK_EOF) {
			return nil, newError(
				"SyntaxError",
				takeTok.Line,
				takeTok.Col,
				p.source,
				"'take' block is missing 'end'",
				p.eofBlockHint("Close every 'take' block with 'end'."),
			)
		}
		s, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		body = append(body, s)
		p.skipNewlines()
	}
	p.advance() // consume `end`
	if err := p.expectStmtEnd("'take' block"); err != nil {
		return nil, err
	}
	return &TakeStmt{
		posInfo: posInfo{Line: takeTok.Line, Col: takeTok.Col},
		Inbox:   inboxExpr,
		Body:    body,
	}, nil
}

func (p *Parser) parseCheckGuardStmt() (Stmt, error) {
	ifTok := p.advance() // consume `if`

	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Expected condition expression after 'if'",
			"Write 'if <cond> -> <value | stop | end>' on one line, or 'if <cond>' followed by a statement block and 'end'.",
		)
	}

	// Form 1 (single-line) or Form 2 (multi-line block): `if <cond> ...`
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if arrowTok := p.current(); p.match(TOK_ARROW) {
		if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
			tok := p.current()
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Single-line 'if <cond> -> <value | stop | end>' cannot span multiple lines",
				"Start the action on the same line right after '->', or omit '->' on the 'if <cond>' line for a multi-line block ('if <cond>\\n  ...\\nend').",
			)
		}
		action, err := p.parseArrowAction(arrowTok)
		if err != nil {
			return nil, err
		}
		return &CheckGuardStmt{
			posInfo: posInfo{Line: ifTok.Line, Col: ifTok.Col},
			Rules: []CheckRule{
				{Line: ifTok.Line, Col: ifTok.Col, Cond: cond, Action: action},
			},
		}, nil
	}

	// Form 2: Multi-line block: `if <cond>\n  stmts...\n  [else\n  stmts...]\nend`
	if err := p.expectStmtEnd("'if <condition>'"); err != nil {
		return nil, err
	}
	p.skipNewlines()
	p.recordEnclosingIf(ifTok.Line)
	p.pushBlock("if", "", ifTok.Line)
	defer p.popBlock()
	var body []Stmt
	for !p.check(TOK_END) && !p.check(TOK_ELSE) {
		if p.check(TOK_EOF) {
			return nil, newError(
				"SyntaxError",
				ifTok.Line,
				ifTok.Col,
				p.source,
				"'if' block is missing 'end'",
				p.eofBlockHint("Close every 'if' block with 'end'."),
			)
		}
		var s Stmt
		var err error
		if p.inTestBlock {
			s, err = p.parseTestItem()
		} else {
			s, err = p.parseStmt()
		}
		if err != nil {
			return nil, err
		}
		body = append(body, s)
		p.skipNewlines()
	}

	var elseBody []Stmt
	if p.match(TOK_ELSE) {
		if p.match(TOK_ARROW) {
			tok := p.current()
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"'else ->' is not valid in an 'if' block",
				"Put 'else' on its own line followed by statements (and '-> <value>' if returning).",
			)
		}
		if err := p.expectStmtEnd("'else'"); err != nil {
			return nil, err
		}
		p.skipNewlines()
		for !p.check(TOK_END) {
			if p.check(TOK_EOF) {
				return nil, newError(
					"SyntaxError",
					ifTok.Line,
					ifTok.Col,
					p.source,
					"'if ... else' block is missing 'end'",
					"Close every 'if ... else' block with 'end'.",
				)
			}
			var s Stmt
			var err error
			if p.inTestBlock {
				s, err = p.parseTestItem()
			} else {
				s, err = p.parseStmt()
			}
			if err != nil {
				return nil, err
			}
			elseBody = append(elseBody, s)
			p.skipNewlines()
		}
	}

	if !p.match(TOK_END) {
		tok := p.current()
		return nil, newError("SyntaxError", tok.Line, tok.Col, p.source, "Expected 'end' to close 'if' block", "Add 'end' after your 'if' block.")
	}
	if err := p.expectStmtEnd("'if' block"); err != nil {
		return nil, err
	}
	return &CheckGuardStmt{
		posInfo:       posInfo{Line: ifTok.Line, Col: ifTok.Col},
		IsBlock:       true,
		IsEffectBlock: true,
		Cond:          cond,
		Body:          body,
		ElseBody:      elseBody,
	}, nil
}

func (p *Parser) parseArrowAction(arrowTok Token) (Stmt, error) {
	if p.check(TOK_IDENT) && p.current().Lexeme == "stop" {
		next := p.peekNext().Type
		if next == TOK_NEWLINE || next == TOK_EOF || next == TOK_END {
			prevArrowLine, err := p.enterArrowLine(arrowTok)
			if err != nil {
				return nil, err
			}
			defer func() { p.arrowLine = prevArrowLine }()
			kwTok := p.advance()
			if err := p.expectStmtEnd("'-> stop'"); err != nil {
				return nil, err
			}
			return &LoopStopStmt{posInfo: posInfo{Line: kwTok.Line, Col: kwTok.Col}}, nil
		}
	}
	if p.check(TOK_END) {
		next := p.peekNext().Type
		if next == TOK_NEWLINE || next == TOK_EOF || next == TOK_END {
			prevArrowLine, err := p.enterArrowLine(arrowTok)
			if err != nil {
				return nil, err
			}
			defer func() { p.arrowLine = prevArrowLine }()
			endTok := p.advance()
			if err := p.expectStmtEnd("'-> end'"); err != nil {
				return nil, err
			}
			return &VoidReturnStmt{posInfo: posInfo{Line: endTok.Line, Col: endTok.Col}}, nil
		}
	}
	if p.check(TOK_IDENT) && p.current().Lexeme == "return" {
		retTok := p.current()
		return nil, newError(
			"SyntaxError",
			retTok.Line,
			retTok.Col,
			p.source,
			"Ease has no 'return' keyword: use '-> <value>' to return a value, or '-> end' to exit a void procedure early",
			"Put the return expression directly after '->', or write '-> end' to exit a void 'to' procedure.",
		)
	}
	return p.parseArrowReturnValueOnly(arrowTok)
}

func (p *Parser) validateArrowExprStart() error {
	tok := p.current()
	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		return newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Expected value expression after '->'",
			"Start the value expression on the same line right after '->', or omit '->' ('if <cond>\\n  -> <value>\\nend') for multi-line guards.",
		)
	}
	switch tok.Type {
	case TOK_SAY, TOK_LOOP, TOK_FOR, TOK_IF, TOK_EXPECT, TOK_SPAWN, TOK_TAKE, TOK_TO, TOK_DEF, TOK_TEST, TOK_END:
		if tok.Type == TOK_LOOP || tok.Type == TOK_FOR {
			return newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Statements and nested '->' iterations are not allowed after '->'",
				"Bind 'for each in <seq> -> <expr>' to a variable on the previous line, or use a multi-line block.",
			)
		}
		return newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Statements and side effects are not allowed after '->'",
			"Put only a value expression after '->' (or use a multi-line block without '->' for side effects).",
		)
	}
	if tok.Type == TOK_IDENT && p.peekNext().Type == TOK_ASSIGN {
		return newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Assignments are not allowed after '->'",
			"Return a value expression directly (e.g. '-> x + 1'), or omit '->' on the 'if <cond>' header to run assignments inside a multi-line 'if <cond> ... end' block.",
		)
	}
	if tok.Type == TOK_IDENT && tok.Lexeme == "fail" {
		return newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'fail' has been removed from Ease",
			"'fail' was removed; return an explicit error union/record with '-> ...' instead.",
		)
	}
	if tok.Type == TOK_IDENT && tok.Lexeme == "decode_json" {
		return newError(
			"TypeError",
			tok.Line,
			tok.Col,
			p.source,
			"'decode_json' was removed from Ease",
			"Use '<text> as json' or 'load <path> as json' instead.",
		)
	}
	if tok.Type == TOK_IDENT && tok.Lexeme == "encode_json" {
		return newError(
			"TypeError",
			tok.Line,
			tok.Col,
			p.source,
			"'encode_json' was removed from Ease",
			"Use '<value> as json' or 'save <path> <value> as json' instead.",
		)
	}
	if tok.Type == TOK_IDENT && tok.Lexeme == "return" {
		return newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Ease has no 'return' keyword: use '-> <value>' to return a value, or '-> end' to exit a void procedure early",
			"Put the return expression directly after '->', or write '-> end' in a void 'to' procedure.",
		)
	}
	return nil
}

func (p *Parser) parseArrowReturnValueOnly(arrowTok Token) (*ReturnStmt, error) {
	prevArrowLine, err := p.enterArrowLine(arrowTok)
	if err != nil {
		return nil, err
	}
	defer func() { p.arrowLine = prevArrowLine }()
	if err := p.validateArrowExprStart(); err != nil {
		return nil, err
	}
	val, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if err := p.expectStmtEnd("'->' return value"); err != nil {
		return nil, err
	}
	return &ReturnStmt{posInfo: posInfo{Line: arrowTok.Line, Col: arrowTok.Col}, Value: val}, nil
}
