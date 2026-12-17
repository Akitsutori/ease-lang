package ease

import (
	"fmt"
	"strconv"
)

func (p *Parser) parseLogicTail(left Expr) (Expr, error) {
	for p.check(TOK_AND) || p.check(TOK_OR) {
		opTok := p.advance()
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		line, col := left.Pos()
		left = &BinaryExpr{Line: line, Col: col, Left: left, Op: opTok.Lexeme, Right: right}
	}
	return left, nil
}

func (p *Parser) parseQuantifierExpr() (Expr, error) {
	qTok := p.advance() // consume `any` or `none`
	prevDisallowWhere := p.disallowWhere
	p.disallowWhere = true
	src, err := p.parsePostfix()
	p.disallowWhere = prevDisallowWhere
	if err != nil {
		return nil, err
	}
	if !p.match(TOK_WHERE) {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Expected 'where <condition>' after '%s <list>', got %q", qTok.Lexeme, cur.Lexeme),
			fmt.Sprintf("Write: %s <list> where <condition>", qTok.Lexeme),
		)
	}
	prevDisallowTopIs := p.disallowTopIs
	prevStopChainedIs := p.stopChainedIs
	p.disallowTopIs = false
	p.stopChainedIs = false
	cond, err := p.parseOr()
	p.disallowTopIs = prevDisallowTopIs
	p.stopChainedIs = prevStopChainedIs
	if err != nil {
		return nil, err
	}
	return &QuantifierExpr{
		Line: qTok.Line, Col: qTok.Col,
		Kind:   qTok.Lexeme,
		Source: src,
		Cond:   cond,
	}, nil
}

func (p *Parser) parseInboxExpr() (Expr, error) {
	inboxTok := p.advance() // consume `inbox`
	if p.check(TOK_AS) {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			"Use 'inbox of <type>' instead of 'inbox as <type>'; 'as' is reserved for value conversions",
			"Example: jobs = inbox of text or chat = inbox of ClientEvent",
		)
	}
	if !p.match(TOK_OF) {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Expected 'of <type>' after 'inbox', got %q", cur.Lexeme),
			"Example: jobs = inbox of text or chat = inbox of ClientEvent",
		)
	}
	typeName, typeLine, typeCol, err := p.parseTypeTarget(
		"Expected element type ('text', 'number', a 'def' record, or union) after 'inbox of'",
		"Example: inbox of number or inbox of ClientEvent",
	)
	if err != nil {
		return nil, err
	}
	return &InboxExpr{
		Line: inboxTok.Line, Col: inboxTok.Col,
		ElemType: typeName,
		TypeLine: typeLine,
		TypeCol:  typeCol,
	}, nil
}

func (p *Parser) parseExpr() (Expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	return p.parseOr()
}

func (p *Parser) parseOr() (Expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.match(TOK_OR) {
		line, col := left.Pos()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{Line: line, Col: col, Left: left, Op: "or", Right: right}
	}
	return left, nil
}

func (p *Parser) parseAnd() (Expr, error) {
	left, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for p.match(TOK_AND) {
		line, col := left.Pos()
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{Line: line, Col: col, Left: left, Op: "and", Right: right}
	}
	return left, nil
}

func (p *Parser) parseNot() (Expr, error) {
	if p.check(TOK_NOT) {
		tok := p.advance()
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return &UnaryExpr{Line: tok.Line, Col: tok.Col, Op: "not", Right: right}, nil
	}
	return p.parseComparison()
}

func (p *Parser) isTypeAssertionEnd(t TokenType) bool {
	switch t {
	case TOK_NEWLINE, TOK_EOF, TOK_END, TOK_ARROW, TOK_AND, TOK_OR, TOK_RPAREN:
		return true
	default:
		return false
	}
}

func (p *Parser) parseComparison() (Expr, error) {
	left, err := p.parseTerm()
	if err != nil {
		return nil, err
	}
	hasComparison := false
	for {
		if p.check(TOK_LT) || p.check(TOK_LTE) || p.check(TOK_GT) || p.check(TOK_GTE) {
			opTok := p.advance()
			right, err := p.parseTerm()
			if err != nil {
				return nil, err
			}
			left = &BinaryExpr{Line: opTok.Line, Col: opTok.Col, Left: left, Op: opTok.Lexeme, Right: right}
			hasComparison = true
			continue
		}
		if !p.disallowTopIs && (!hasComparison || !p.stopChainedIs) && p.check(TOK_IS) {
			opTok := p.advance()
			negated := p.match(TOK_NOT)
			isBareContainerType := (p.check(TOK_SEQUENCE_KW) || p.check(TOK_SET_KW) || p.check(TOK_BAG_KW) || p.check(TOK_MAP_KW) || p.check(TOK_GRID_KW)) && p.isTypeAssertionEnd(p.peekNext().Type)
			if p.check(TOK_TEXT) || p.check(TOK_NUMBER_KW) || isBareContainerType {
				typeTok := p.advance()
				left = &TypeCheckExpr{
					Line: opTok.Line, Col: opTok.Col,
					Target:   left,
					TypeName: typeTok.Lexeme,
					Negated:  negated,
				}
				hasComparison = true
				continue
			}
			right, err := p.parseTerm()
			if err != nil {
				return nil, err
			}
			op := "is"
			if negated {
				op = "is-not"
			}
			left = &BinaryExpr{Line: opTok.Line, Col: opTok.Col, Left: left, Op: op, Right: right}
			hasComparison = true
			continue
		}
		break
	}
	return left, nil
}

func (p *Parser) parseTerm() (Expr, error) {
	left, err := p.parseFactor()
	if err != nil {
		return nil, err
	}
	for p.check(TOK_PLUS) || p.check(TOK_MINUS) {
		opTok := p.advance()
		right, err := p.parseFactor()
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{Line: opTok.Line, Col: opTok.Col, Left: left, Op: opTok.Lexeme, Right: right}
	}
	return left, nil
}

func (p *Parser) parseFactor() (Expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.check(TOK_STAR) || p.check(TOK_SLASH) || p.check(TOK_MOD) {
		opTok := p.advance()
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{Line: opTok.Line, Col: opTok.Col, Left: left, Op: opTok.Lexeme, Right: right}
	}
	return left, nil
}

func (p *Parser) parseUnary() (Expr, error) {
	if p.check(TOK_MINUS) {
		tok := p.advance()
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &UnaryExpr{Line: tok.Line, Col: tok.Col, Op: "-", Right: right}, nil
	}
	return p.parsePostfix()
}

func (p *Parser) parsePostfix() (Expr, error) {
	expr, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}

	for {
		if p.match(TOK_DOT) {
			expr, err = p.parseFieldPostfix(expr)
			if err != nil {
				return nil, err
			}
			continue
		}
		if !p.disallowWith && p.match(TOK_WITH) {
			expr, err = p.parseWithPostfix(expr)
			if err != nil {
				return nil, err
			}
			continue
		}
		if !p.disallowWhere && p.check(TOK_WHERE) {
			wTok := p.current()
			return nil, newError(
				"SyntaxError",
				wTok.Line,
				wTok.Col,
				p.source,
				"Bare '<collection> where <cond>' was removed; write 'filter <collection> where <cond>'",
				"Example: paid = filter orders where it.status is \"paid\"",
			)
		}
		if !p.disallowAs && p.match(TOK_AS) {
			expr, err = p.parseCastPostfix(expr)
			if err != nil {
				return nil, err
			}
			continue
		}
		if id, ok := expr.(*IdentExpr); ok {
			nextExpr, matched, err := p.parseIdentPostfix(id)
			if err != nil {
				return nil, err
			}
			if matched {
				expr = nextExpr
				continue
			}
		}
		break
	}

	return expr, nil
}

func (p *Parser) parseFieldPostfix(expr Expr) (Expr, error) {
	if fieldTok, ok := p.matchFieldIdent(); ok {
		if id, ok := expr.(*IdentExpr); ok {
			if modFns, isMod := p.moduleArities[id.Name]; isMod {
				if _, isFn := modFns[fieldTok.Lexeme]; isFn {
					return nil, newError(
						"TypeError",
						fieldTok.Line,
						fieldTok.Col,
						p.source,
						fmt.Sprintf("Cannot access module function %q on '%s' with '.'", fieldTok.Lexeme, id.Name),
						fmt.Sprintf("Use ':' to call module functions, e.g. '%s:%s ...'.", id.Name, fieldTok.Lexeme),
					)
				}
			}
		}
		line, col := expr.Pos()
		return &FieldExpr{Line: line, Col: col, Target: expr, Field: fieldTok.Lexeme}, nil
	}
	if p.check(TOK_NUMBER) || p.check(TOK_LPAREN) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Dot-index access like '.1' or '.(i)' was removed from Ease",
			"Use 'first <seq>', 'last <seq>', or 'get <seq> <pos>' instead.",
		)
	}
	tok := p.current()
	return nil, newError(
		"SyntaxError",
		tok.Line,
		tok.Col,
		p.source,
		fmt.Sprintf("Expected field name after '.', got %q", tok.Lexeme),
		"Use '.' only for named record fields (e.g. player.x) or module types.",
	)
}

func (p *Parser) parseWithUpdateEntry(updates []WithFieldUpdate) ([]WithFieldUpdate, error) {
	if p.check(TOK_NUMBER) || p.check(TOK_LPAREN) || p.check(TOK_DOT) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'<seq> with <pos> = <val>' was replaced by 'update <seq> <pos> <val>'; 'with' is exclusively for 'def' records",
			"Example: nums = update nums 2 99",
		)
	}
	upd, err := p.parseWithFieldUpdate()
	if err != nil {
		return nil, err
	}
	return append(updates, upd), nil
}

func (p *Parser) parseWithPostfix(expr Expr) (Expr, error) {
	var updates []WithFieldUpdate
	line, col := expr.Pos()
	if p.match(TOK_NEWLINE) {
		p.skipNewlines()
		for !p.check(TOK_END) {
			if p.check(TOK_EOF) {
				return nil, newError(
					"SyntaxError",
					line,
					col,
					p.source,
					"Multiline 'with' block is missing 'end'",
					"Close every multiline 'with' block with 'end'.",
				)
			}
			var err error
			updates, err = p.parseWithUpdateEntry(updates)
			if err != nil {
				return nil, err
			}
			hadComma := p.match(TOK_COMMA)
			if err := p.expectStmtEnd("'with' entry"); err != nil {
				return nil, err
			}
			p.skipNewlines()
			if hadComma && p.check(TOK_END) {
				tok := p.current()
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					"Trailing comma before 'end' in multiline 'with' block",
					"Omit the comma on the last field line before 'end'.",
				)
			}
		}
		p.advance() // consume `end`
		return &WithExpr{Line: line, Col: col, Base: expr, Updates: updates}, nil
	}

	prevSingleWith := p.inSingleLineWith
	p.inSingleLineWith = true
	defer func() { p.inSingleLineWith = prevSingleWith }()
	for {
		var err error
		updates, err = p.parseWithUpdateEntry(updates)
		if err != nil {
			return nil, err
		}
		if !p.match(TOK_COMMA) {
			break
		}
		p.skipNewlines()
	}
	p.inSingleLineWith = prevSingleWith
	if err := p.checkMissingWithComma(); err != nil {
		return nil, err
	}
	return &WithExpr{Line: line, Col: col, Base: expr, Updates: updates}, nil
}

func (p *Parser) parseCastPostfix(expr Expr) (Expr, error) {
	typeName, mapValType, mapKeyType, gridX, gridY, typeLine, typeCol, err := p.parseCastTargetType()
	if err != nil {
		return nil, err
	}
	var fallback Expr
	var orLine, orCol int
	if p.match(TOK_OR) {
		orTok := p.tokens[p.pos-1]
		orLine, orCol = orTok.Line, orTok.Col
		prevDisallowWhere := p.disallowWhere
		p.disallowWhere = true
		fallback, err = p.parseUnary()
		p.disallowWhere = prevDisallowWhere
		if err != nil {
			return nil, err
		}
	}
	line, col := expr.Pos()
	return &CastExpr{
		Line: line, Col: col,
		Target:     expr,
		TypeName:   typeName,
		MapValType: mapValType,
		MapKeyType: mapKeyType,
		GridXExpr:  gridX,
		GridYExpr:  gridY,
		TypeLine:   typeLine,
		TypeCol:    typeCol,
		Fallback:   fallback,
		OrLine:     orLine,
		OrCol:      orCol,
	}, nil
}

func (p *Parser) parseCastTargetType() (typeName, mapValType, mapKeyType string, gridX, gridY Expr, typeLine, typeCol int, err error) {
	if p.check(TOK_GRID_KW) {
		gTok := p.advance()
		if p.isCallArgBoundary() || p.check(TOK_MINUS) || p.check(TOK_OR) {
			return "", "", "", nil, nil, 0, 0, newError(
				"SyntaxError",
				gTok.Line,
				gTok.Col,
				p.source,
				"'as grid' requires explicit '<x> <y>' dimensions",
				"Use '<seq> as grid <x> <y>' (e.g. 'xs as grid 4 3').",
			)
		}
		prevWhere, prevWith, prevAs, prevCall := p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg
		p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg = true, true, true, true
		gx, xErr := p.parseUnary()
		if xErr != nil {
			p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg = prevWhere, prevWith, prevAs, prevCall
			return "", "", "", nil, nil, 0, 0, xErr
		}
		if p.isCallArgBoundary() || p.check(TOK_MINUS) || p.check(TOK_OR) {
			p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg = prevWhere, prevWith, prevAs, prevCall
			tok := p.current()
			return "", "", "", nil, nil, 0, 0, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"'as grid' requires both '<x>' and '<y>' dimensions",
				"Use '<seq> as grid <x> <y>' (e.g. 'xs as grid 4 3').",
			)
		}
		gy, yErr := p.parseUnary()
		p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg = prevWhere, prevWith, prevAs, prevCall
		if yErr != nil {
			return "", "", "", nil, nil, 0, 0, yErr
		}
		return "grid", "", "", gx, gy, gTok.Line, gTok.Col, nil
	}
	if p.check(TOK_SEQUENCE_KW) || p.check(TOK_SET_KW) || p.check(TOK_BAG_KW) {
		tTok := p.advance()
		if (tTok.Type == TOK_SET_KW || tTok.Type == TOK_BAG_KW) && p.match(TOK_OF) {
			elemName, _, _, elemErr := p.parseNestedTypeTarget(
				fmt.Sprintf("Expected element type ('number', 'text', or a 'def' type) after 'as %s of'", tTok.Lexeme),
				fmt.Sprintf("Example: xs as %s of number", tTok.Lexeme),
			)
			if elemErr != nil {
				return "", "", "", nil, nil, 0, 0, elemErr
			}
			return tTok.Lexeme + "<" + elemName + ">", "", "", nil, nil, tTok.Line, tTok.Col, nil
		}
		return tTok.Lexeme, "", "", nil, nil, tTok.Line, tTok.Col, nil
	}
	if p.check(TOK_MAP_KW) {
		mTok := p.advance()
		valName, keyName, _, _, _, _, mErr := p.parseMapTypeSpec("as map")
		if mErr != nil {
			return "", "", "", nil, nil, 0, 0, mErr
		}
		return "map<" + keyName + "," + valName + ">", valName, keyName, nil, nil, mTok.Line, mTok.Col, nil
	}
	typeName, typeLine, typeCol, err = p.parseTypeTarget(
		"Expected target type ('number', 'text', 'set', 'bag', 'map of <Val> by <Key>', or a 'def' type) after 'as'",
		"Example: ask \"Age?\" as number or data as map of number by text",
	)
	if err != nil {
		return "", "", "", nil, nil, 0, 0, err
	}
	return typeName, "", "", nil, nil, typeLine, typeCol, nil
}

func (p *Parser) parseIdentPostfix(id *IdentExpr) (Expr, bool, error) {
	if p.match(TOK_COLON) {
		ex, err := p.parseModuleCallPostfix(id)
		return ex, true, err
	}
	arity, isFunc := p.funcArities[id.Name]
	if !isFunc {
		return nil, false, nil
	}
	args, err := p.parseCallArgs(id.Name, arity)
	if err != nil {
		return nil, false, err
	}
	line, col := id.Pos()
	if id.Name == "sort" && p.check(TOK_IDENT) && p.current().Lexeme == "by" {
		ex, err := p.parseSortByPostfix(line, col, args[0])
		return ex, true, err
	}
	expr := Expr(&CallExpr{Line: line, Col: col, Callee: id.Name, Args: args})
	if id.Name == "load" && !p.check(TOK_AS) && !p.inCallArg && p.match(TOK_OR) {
		ex, err := p.parseLoadFallbackPostfix(line, col, expr)
		return ex, true, err
	}
	return expr, true, nil
}

func (p *Parser) parseModuleCallPostfix(id *IdentExpr) (Expr, error) {
	modFns, isMod := p.moduleArities[id.Name]
	if !isMod {
		return nil, newError(
			"SyntaxError",
			id.Line,
			id.Col,
			p.source,
			fmt.Sprintf("Unknown module %q", id.Name),
			fmt.Sprintf("Import the module first, e.g.: import \"./%s.ease\" as %s", id.Name, id.Name),
		)
	}
	if !p.check(TOK_IDENT) {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Expected function name after '%s:', got %q", id.Name, cur.Lexeme),
			fmt.Sprintf("Example: %s:fn arg1", id.Name),
		)
	}
	fnTok := p.advance()
	arity, exists := modFns[fnTok.Lexeme]
	if !exists {
		return nil, newError(
			"SyntaxError",
			fnTok.Line,
			fnTok.Col,
			p.source,
			fmt.Sprintf("Module %q has no function %q", id.Name, fnTok.Lexeme),
			fmt.Sprintf("Check the 'to' functions exported by module %q.", id.Name),
		)
	}
	args, err := p.parseCallArgs(fmt.Sprintf("%s:%s", id.Name, fnTok.Lexeme), arity)
	if err != nil {
		return nil, err
	}
	line, col := id.Pos()
	return &CallExpr{Line: line, Col: col, Module: id.Name, Callee: fnTok.Lexeme, Args: args}, nil
}

func (p *Parser) parseSortByPostfix(line, col int, target Expr) (Expr, error) {
	p.advance() // consume `by`
	prevAs := p.disallowAs
	prevWhere := p.disallowWhere
	prevInCallArg := p.inCallArg
	p.disallowAs = false
	p.disallowWhere = true
	p.inCallArg = false
	defer func() {
		p.disallowAs = prevAs
		p.disallowWhere = prevWhere
		p.inCallArg = prevInCallArg
	}()

	var keys []Expr
	for {
		if p.isCallArgBoundary() {
			cur := p.current()
			return nil, newError(
				"SyntaxError",
				cur.Line,
				cur.Col,
				p.source,
				"Expected sort key expression after 'by'",
				"Write: sort <list> by <key1> [, <key2> ...]",
			)
		}
		keyExpr, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		keys = append(keys, keyExpr)
		if !p.match(TOK_COMMA) {
			break
		}
		p.skipNewlines()
	}
	return &SortByExpr{Line: line, Col: col, Target: target, Keys: keys}, nil
}

func (p *Parser) parseLoadFallbackPostfix(line, col int, target Expr) (Expr, error) {
	orTok := p.tokens[p.pos-1]
	prevDisallowWhere := p.disallowWhere
	p.disallowWhere = true
	defer func() { p.disallowWhere = prevDisallowWhere }()
	fallback, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	return &CastExpr{
		Line: line, Col: col,
		Target:   target,
		TypeName: "text",
		TypeLine: orTok.Line,
		TypeCol:  orTok.Col,
		Fallback: fallback,
		OrLine:   orTok.Line,
		OrCol:    orTok.Col,
	}, nil
}

func (p *Parser) isCallArgBoundary() bool {
	switch p.current().Type {
	case TOK_NEWLINE, TOK_EOF, TOK_END, TOK_ELSE, TOK_ARROW, TOK_RPAREN, TOK_COMMA,
		TOK_IS, TOK_AND, TOK_OR, TOK_LT, TOK_LTE, TOK_GT, TOK_GTE,
		TOK_PLUS, TOK_STAR, TOK_SLASH, TOK_MOD, TOK_ASSIGN, TOK_AS, TOK_WITH, TOK_WHERE, TOK_OVER:
		return true
	default:
		return false
	}
}

func (p *Parser) checkMissingWithComma() error {
	cur := p.current()
	if isFieldIdentToken(cur.Type) && p.peekNext().Type == TOK_ASSIGN {
		return newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Missing ',' before '%s =' in single-line 'with'", cur.Lexeme),
			"Separate multiple fields on one line with commas (e.g. 'with a = 1, b = 2'), or use a multi-line 'with\\n  ...\\nend' block.",
		)
	}
	return nil
}

func (p *Parser) parseWithFieldUpdate() (WithFieldUpdate, error) {
	fieldTok, ok := p.matchFieldIdent()
	if !ok {
		tok := p.current()
		return WithFieldUpdate{}, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Expected field name after 'with', got %q", tok.Lexeme),
			"Example: player with x = 10",
		)
	}
	if !p.match(TOK_ASSIGN) {
		tok := p.current()
		if fieldTok.Lexeme == "append" {
			return WithFieldUpdate{}, newError(
				"SyntaxError",
				fieldTok.Line,
				fieldTok.Col,
				p.source,
				"'append' cannot be used after 'with'",
				"Use 'xs = append xs <item>' to append to a sequence ('with' only updates named record fields).",
			)
		}
		return WithFieldUpdate{}, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Expected '=' after field '%s' in 'with'", fieldTok.Lexeme),
			fmt.Sprintf("Write: with %s = <value>", fieldTok.Lexeme),
		)
	}
	valExpr, err := p.parseExpr()
	if err != nil {
		return WithFieldUpdate{}, err
	}
	return WithFieldUpdate{Line: fieldTok.Line, Col: fieldTok.Col, Name: fieldTok.Lexeme, Value: valExpr}, nil
}

func (p *Parser) parseFilterExpr() (Expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	fltTok := p.advance() // consume `filter`
	prevWhere := p.disallowWhere
	prevWith := p.disallowWith
	prevAs := p.disallowAs
	p.disallowWhere = true
	p.disallowWith = true
	p.disallowAs = true
	target, err := p.parsePostfix()
	p.disallowWhere = prevWhere
	p.disallowWith = prevWith
	p.disallowAs = prevAs
	if err != nil {
		return nil, err
	}

	if !p.match(TOK_WHERE) {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Expected 'where' after 'filter' target, got %q", cur.Lexeme),
			"Write: filter <collection> where <condition>",
		)
	}

	prevDisallowTopIs := p.disallowTopIs
	prevStopChainedIs := p.stopChainedIs
	p.disallowTopIs = false

	var conditions []Expr
	isBlock := false
	if p.match(TOK_NEWLINE) {
		isBlock = true
		p.stopChainedIs = false
		p.skipNewlines()
		for !p.check(TOK_END) {
			if p.check(TOK_EOF) {
				p.disallowTopIs = prevDisallowTopIs
				p.stopChainedIs = prevStopChainedIs
				return nil, newError(
					"SyntaxError",
					fltTok.Line,
					fltTok.Col,
					p.source,
					"Multiline 'filter ... where' block is missing 'end'",
					"Close every multiline 'filter ... where' block with 'end'.",
				)
			}
			cond, err := p.parseExpr()
			if err != nil {
				p.disallowTopIs = prevDisallowTopIs
				p.stopChainedIs = prevStopChainedIs
				return nil, err
			}
			conditions = append(conditions, cond)
			if err := p.expectStmtEnd("'where' condition"); err != nil {
				p.disallowTopIs = prevDisallowTopIs
				p.stopChainedIs = prevStopChainedIs
				return nil, err
			}
			p.skipNewlines()
		}
		p.advance() // consume `end`
		if len(conditions) == 0 {
			p.disallowTopIs = prevDisallowTopIs
			p.stopChainedIs = prevStopChainedIs
			return nil, newError(
				"SyntaxError",
				fltTok.Line,
				fltTok.Col,
				p.source,
				"'filter ... where' block requires at least one condition",
				"Write one condition per line inside 'filter <c> where ... end'.",
			)
		}
	} else {
		p.stopChainedIs = prevDisallowTopIs
		cond, err := p.parseExpr()
		if err != nil {
			p.disallowTopIs = prevDisallowTopIs
			p.stopChainedIs = prevStopChainedIs
			return nil, err
		}
		conditions = []Expr{cond}
	}

	p.disallowTopIs = prevDisallowTopIs
	p.stopChainedIs = prevStopChainedIs
	return &WhereExpr{Line: fltTok.Line, Col: fltTok.Col, Target: target, Conditions: conditions, IsBlock: isBlock}, nil
}

func (p *Parser) parseUpdateExpr() (Expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	updTok := p.advance() // consume `update`
	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		return nil, newError(
			"SyntaxError",
			updTok.Line,
			updTok.Col,
			p.source,
			"Expected sequence or record collection after 'update'",
			"Write: update <sequence> <pos> <val>  or  update <records> [where <cond>] with <field> = <val>",
		)
	}

	prevWhere := p.disallowWhere
	prevWith := p.disallowWith
	prevAs := p.disallowAs
	prevInCallArg := p.inCallArg
	p.disallowWhere = true
	p.disallowWith = true
	p.disallowAs = true
	p.inCallArg = true
	target, err := p.parseUnary()
	p.disallowWhere = prevWhere
	p.disallowWith = prevWith
	p.disallowAs = prevAs
	p.inCallArg = prevInCallArg
	if err != nil {
		return nil, err
	}

	if !p.check(TOK_WHERE) && !p.check(TOK_WITH) {
		// Positional sequence update: `update <seq> <pos> <val>`
		if p.isCallArgBoundary() {
			cur := p.current()
			return nil, newError(
				"SyntaxError",
				cur.Line,
				cur.Col,
				p.source,
				"Expected position and new value (or 'with'/'where') after 'update <target>'",
				"Write: update <sequence> <pos> <val>  or  update <records> [where <cond>] with <field> = <val>",
			)
		}
		p.disallowWhere = true
		p.disallowWith = true
		p.disallowAs = true
		p.inCallArg = true
		posExpr, posErr := p.parseUnary()
		p.disallowWhere = prevWhere
		p.disallowWith = prevWith
		p.disallowAs = prevAs
		p.inCallArg = prevInCallArg
		if posErr != nil {
			return nil, posErr
		}
		if p.isCallArgBoundary() {
			cur := p.current()
			return nil, newError(
				"SyntaxError",
				cur.Line,
				cur.Col,
				p.source,
				"Expected new value after 'update <sequence> <pos>'",
				"Write: update <sequence> <pos> <val>",
			)
		}
		var idx2Expr Expr
		savedPos := p.pos
		if !p.isCallArgBoundary() && !p.check(TOK_MINUS) {
			p.disallowWhere = true
			p.disallowWith = true
			p.disallowAs = true
			p.inCallArg = true
			arg2, err2 := p.parseUnary()
			p.disallowWhere = prevWhere
			p.disallowWith = prevWith
			p.disallowAs = prevAs
			p.inCallArg = prevInCallArg
			if err2 == nil && !p.isCallArgBoundary() && !p.check(TOK_MINUS) {
				idx2Expr = arg2
			} else {
				p.pos = savedPos
			}
		}
		p.disallowWhere = true
		p.disallowWith = true
		p.inCallArg = false
		valExpr, valErr := p.parseTerm()
		p.disallowWhere = prevWhere
		p.disallowWith = prevWith
		p.inCallArg = prevInCallArg
		if valErr != nil {
			return nil, valErr
		}
		return &UpdateExpr{
			Line: updTok.Line, Col: updTok.Col,
			Target: target,
			Index:  posExpr,
			Index2: idx2Expr,
			Val:    valExpr,
		}, nil
	}

	var whereCond Expr
	if p.match(TOK_WHERE) {
		if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
			cur := p.current()
			return nil, newError(
				"SyntaxError",
				cur.Line,
				cur.Col,
				p.source,
				"Expected condition expression after 'where' in 'update'",
				"Write: update <list> where <cond> with <field> = <val>",
			)
		}
		prevW := p.disallowWith
		prevTopIs := p.disallowTopIs
		prevStopIs := p.stopChainedIs
		p.disallowWith = true
		p.disallowTopIs = false
		p.stopChainedIs = false
		whereCond, err = p.parseExpr()
		p.disallowWith = prevW
		p.disallowTopIs = prevTopIs
		p.stopChainedIs = prevStopIs
		if err != nil {
			return nil, err
		}
	}

	if !p.match(TOK_WITH) {
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			"Expected 'with' after 'update' target/condition",
			"Write: update <list> [where <cond>] with <field> = <val>",
		)
	}

	var updates []WithFieldUpdate
	parseFieldInto := func() error {
		if p.check(TOK_DOT) {
			dotTok := p.current()
			return newError(
				"SyntaxError",
				dotTok.Line,
				dotTok.Col,
				p.source,
				"'update' only updates named record fields; use '<list> with .1 = <val>' for positional list updates",
				"Write: update <list> with <field> = <val>",
			)
		}
		prevW := p.disallowWith
		p.disallowWith = false
		upd, err := p.parseWithFieldUpdate()
		p.disallowWith = prevW
		if err != nil {
			return err
		}
		updates = append(updates, upd)
		return nil
	}

	if p.match(TOK_NEWLINE) {
		p.skipNewlines()
		for !p.check(TOK_END) {
			if p.check(TOK_EOF) {
				return nil, newError(
					"SyntaxError",
					updTok.Line,
					updTok.Col,
					p.source,
					"Multiline 'update ... with' block is missing 'end'",
					"Close every multiline 'update ... with' block with 'end'.",
				)
			}
			if err := parseFieldInto(); err != nil {
				return nil, err
			}
			hadComma := p.match(TOK_COMMA)
			if err := p.expectStmtEnd("'update' field"); err != nil {
				return nil, err
			}
			p.skipNewlines()
			if hadComma && p.check(TOK_END) {
				tok := p.current()
				return nil, newError(
					"SyntaxError",
					tok.Line,
					tok.Col,
					p.source,
					"Trailing comma before 'end' in multiline 'update ... with' block",
					"Omit the comma on the last field line before 'end'.",
				)
			}
		}
		p.advance() // consume `end`
	} else {
		prevSingleWith := p.inSingleLineWith
		p.inSingleLineWith = true
		for {
			if err := parseFieldInto(); err != nil {
				p.inSingleLineWith = prevSingleWith
				return nil, err
			}
			if !p.match(TOK_COMMA) {
				break
			}
			p.skipNewlines()
		}
		p.inSingleLineWith = prevSingleWith
		if err := p.checkMissingWithComma(); err != nil {
			return nil, err
		}
	}

	if len(updates) == 0 {
		return nil, newError(
			"SyntaxError",
			updTok.Line,
			updTok.Col,
			p.source,
			"'update ... with' requires at least one field update",
			"Write: update <list> [where <cond>] with <field> = <val>",
		)
	}

	return &UpdateExpr{
		Line: updTok.Line, Col: updTok.Col,
		Target:  target,
		Where:   whereCond,
		Updates: updates,
	}, nil
}

func (p *Parser) parsePrimary() (Expr, error) {
	tok := p.current()
	switch tok.Type {
	case TOK_NUMBER:
		p.advance()
		val, err := strconv.ParseFloat(tok.Lexeme, 64)
		if err != nil {
			return nil, newError("SyntaxError", tok.Line, tok.Col, p.source, "Invalid number "+tok.Lexeme, "Use standard digits like 42 or 3.14.")
		}
		return &NumberExpr{Line: tok.Line, Col: tok.Col, Value: val, Raw: tok.Lexeme}, nil
	case TOK_STRING:
		p.advance()
		return &StringExpr{Line: tok.Line, Col: tok.Col, Value: tok.Lexeme}, nil
	case TOK_INTERP_STRING:
		p.advance()
		return p.parseInterpString(tok)
	case TOK_IDENT:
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
		if tok.Lexeme == "for" && (p.peekNext().Lexeme == "each" || (p.peekNext().Type == TOK_IDENT && p.pos+2 < len(p.tokens) && p.tokens[p.pos+2].Lexeme == "in")) {
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"'for' loops were removed; use 'loop over' instead",
				"Write: loop over <iterable> -> <expr> for inline projections.",
			)
		}
		if tok.Lexeme == "at" {
			parenDepth := 0
			for k := p.pos + 1; k < len(p.tokens); k++ {
				t := p.tokens[k]
				if t.Type == TOK_NEWLINE || t.Type == TOK_EOF {
					break
				}
				if t.Type == TOK_LPAREN {
					parenDepth++
				} else if t.Type == TOK_RPAREN {
					if parenDepth == 0 {
						break
					}
					parenDepth--
				} else if parenDepth == 0 && t.Type == TOK_IDENT && t.Lexeme == "in" {
					return nil, newError(
						"SyntaxError",
						tok.Line,
						tok.Col,
						p.source,
						"'at <pos> in <target>' was replaced by 'get <target> <pos>'",
						"Example: get nums 2 or get row \"Name\" or \"\"",
					)
				}
			}
		}
		p.advance()
		return &IdentExpr{Line: tok.Line, Col: tok.Col, Name: tok.Lexeme}, nil
	case TOK_FIRST, TOK_LAST, TOK_GET:
		return p.parseLookupExpr()
	case TOK_LPAREN:
		p.advance()
		prevDisallowAs := p.disallowAs
		prevDisallowWhere := p.disallowWhere
		prevDisallowWith := p.disallowWith
		prevDisallowTopIs := p.disallowTopIs
		prevInCallArg := p.inCallArg
		p.disallowAs = false
		p.disallowWhere = false
		p.disallowWith = false
		p.disallowTopIs = false
		p.inCallArg = false
		inner, err := p.parseExpr()
		p.disallowAs = prevDisallowAs
		p.disallowWhere = prevDisallowWhere
		p.disallowWith = prevDisallowWith
		p.disallowTopIs = prevDisallowTopIs
		p.inCallArg = prevInCallArg
		if err != nil {
			return nil, err
		}
		if !p.match(TOK_RPAREN) {
			cur := p.current()
			return nil, newError("SyntaxError", cur.Line, cur.Col, p.source, "Missing closing ')'", minusSpaceHint(cur, "Match every '(' with a closing ')'."))
		}
		return inner, nil
	case TOK_SEQUENCE_KW, TOK_SET_KW, TOK_BAG_KW:
		return p.parseTypedOrInlineSequence()
	case TOK_MAP_KW:
		return p.parseMapExpr()
	case TOK_GRID_KW:
		return p.parseGridExpr()
	case TOK_FILTER:
		if p.inCallArg {
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Wrap 'filter <collection> where ...' in parentheses or assign it to a variable first",
				"Write e.g. 'size (filter orders where it.paid is \"yes\")' or 'kept = filter orders where ...'.",
			)
		}
		return p.parseFilterExpr()
	case TOK_UPDATE:
		if p.inCallArg {
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Wrap 'update ...' in parentheses or assign it to a variable first",
				"Write e.g. 'say (update nums 2 99)' or 'nums = update nums 2 99'.",
			)
		}
		return p.parseUpdateExpr()
	case TOK_ANY, TOK_NONE:
		return p.parseQuantifierExpr()
	case TOK_INBOX:
		return p.parseInboxExpr()
	case TOK_SPAWN:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'spawn' is a statement, not an expression",
			"Launch background workers on their own line: spawn fn arg1 arg2",
		)
	case TOK_TAKE:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'take' is a statement, not an expression",
			"Read messages with: take <inbox> ... end",
		)
	case TOK_MATCH:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'match' can only appear directly on the right-hand side of a variable assignment",
			"Bind the match result to a variable first: result = match <target> ... end (no parentheses, call arguments, or nested 'match' arms).",
		)
	case TOK_LOOP:
		if p.inCallArg {
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Wrap 'loop over <seq> -> <expr>' in parentheses or assign it to a variable first",
				"Write e.g. 'sum (loop over xs -> it * 2)' or 'ys = loop over xs -> it * 2'.",
			)
		}
		return p.parseLoopProjectExpr()
	case TOK_SWARM:
		if p.inCallArg {
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Wrap 'swarm over <seq> -> <expr>' in parentheses or assign it to a variable first",
				"Write e.g. 'sum (swarm over xs -> <expr>)' or 'items = swarm over xs -> <expr>'.",
			)
		}
		return p.parseSwarmLoopExpr()
	default:
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Expected an expression, got %q", tok.Lexeme),
			"Provide a value, variable name, function call, or parenthesized expression.",
		)
	}
}

func offsetSourcePos(line, col, baseLine, baseCol int) (int, int) {
	if line <= 0 {
		line = 1
	}
	if col <= 0 {
		col = 1
	}
	if line == 1 {
		col += baseCol - 1
	}
	line += baseLine - 1
	return line, col
}

func offsetTokenPositions(tokens []Token, baseLine, baseCol int) {
	for i := range tokens {
		tokens[i].Line, tokens[i].Col = offsetSourcePos(tokens[i].Line, tokens[i].Col, baseLine, baseCol)
		for j := range tokens[i].Segments {
			tokens[i].Segments[j].Line, tokens[i].Segments[j].Col = offsetSourcePos(
				tokens[i].Segments[j].Line,
				tokens[i].Segments[j].Col,
				baseLine,
				baseCol,
			)
		}
	}
}

func (p *Parser) parseInterpString(tok Token) (Expr, error) {
	parts := make([]InterpPart, 0, len(tok.Segments))
	for _, seg := range tok.Segments {
		if !seg.IsExpr {
			parts = append(parts, InterpPart{IsExpr: false, Text: seg.Text})
			continue
		}
		subTokens, err := NewLexer(seg.Text).Tokenize()
		if err != nil {
			if eErr, ok := err.(*EaseError); ok {
				errLine, errCol := offsetSourcePos(eErr.Line, eErr.Col, seg.Line, seg.Col)
				return nil, newError("SyntaxError", errLine, errCol, p.source, eErr.Message, eErr.Hint)
			}
			return nil, err
		}
		offsetTokenPositions(subTokens, seg.Line, seg.Col)
		subParser := &Parser{tokens: subTokens, source: p.source, depth: p.depth, funcArities: p.funcArities, moduleArities: p.moduleArities}
		expr, err := subParser.parseExpr()
		if err != nil {
			return nil, err
		}
		if !subParser.check(TOK_EOF) {
			extra := subParser.current()
			return nil, newError(
				"SyntaxError",
				extra.Line,
				extra.Col,
				p.source,
				fmt.Sprintf("Unexpected %q inside string interpolation", extra.Lexeme),
				minusSpaceHint(extra, "Use a single expression inside '{...}', e.g. \"Sum is {x + y}\"."),
			)
		}
		parts = append(parts, InterpPart{IsExpr: true, Expr: expr})
	}
	return &InterpStringExpr{Line: tok.Line, Col: tok.Col, Parts: parts}, nil
}

func (p *Parser) parseLookupExpr() (Expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	startTok := p.advance() // consume `first`, `last`, or `get`
	kind := startTok.Lexeme
	if (kind == "first" || kind == "last") && p.check(TOK_IDENT) && p.current().Lexeme == "in" &&
		p.peekNext().Type != TOK_NEWLINE && p.peekNext().Type != TOK_EOF && p.peekNext().Type != TOK_RPAREN {
		inTok := p.current()
		return nil, newError(
			"SyntaxError",
			inTok.Line,
			inTok.Col,
			p.source,
			fmt.Sprintf("Use '%s <target>' instead of '%s in <target>'", kind, kind),
			fmt.Sprintf("Example: %s xs", kind),
		)
	}

	prevWhere := p.disallowWhere
	prevWith := p.disallowWith
	prevAs := p.disallowAs
	prevInCallArg := p.inCallArg
	p.disallowWhere = true
	p.disallowWith = true
	p.disallowAs = true
	p.inCallArg = true
	if p.isCallArgBoundary() {
		p.disallowWhere = prevWhere
		p.disallowWith = prevWith
		p.disallowAs = prevAs
		p.inCallArg = prevInCallArg
		cur := p.current()
		return nil, newError(
			"SyntaxError",
			cur.Line,
			cur.Col,
			p.source,
			fmt.Sprintf("Expected target expression after '%s', got %q", kind, cur.Lexeme),
			fmt.Sprintf("Write: %s", map[string]string{"first": "first <sequence>", "last": "last <sequence>", "get": "get <target> <pos_or_key>"}[kind]),
		)
	}
	target, err := p.parseUnary()
	p.disallowWhere = prevWhere
	p.disallowWith = prevWith
	p.disallowAs = prevAs
	p.inCallArg = prevInCallArg
	if err != nil {
		return nil, err
	}

	var idxExpr, idx2Expr Expr
	if kind == "get" {
		if p.isCallArgBoundary() {
			cur := p.current()
			return nil, newError(
				"SyntaxError",
				cur.Line,
				cur.Col,
				p.source,
				fmt.Sprintf("Expected position or key after 'get <target>', got %q", cur.Lexeme),
				"Write: get <target> <pos_or_key> [or <fallback>]",
			)
		}
		p.disallowWhere = true
		p.disallowWith = true
		p.disallowAs = true
		p.inCallArg = true
		idxExpr, err = p.parseUnary()
		p.disallowWhere = prevWhere
		p.disallowWith = prevWith
		p.disallowAs = prevAs
		p.inCallArg = prevInCallArg
		if err != nil {
			return nil, err
		}
		if !p.isCallArgBoundary() && !p.check(TOK_MINUS) && !p.check(TOK_OR) {
			p.disallowWhere = true
			p.disallowWith = true
			p.disallowAs = true
			p.inCallArg = true
			idx2Expr, err = p.parseUnary()
			p.disallowWhere = prevWhere
			p.disallowWith = prevWith
			p.disallowAs = prevAs
			p.inCallArg = prevInCallArg
			if err != nil {
				return nil, err
			}
		}
	}

	var fallback Expr
	var orLine, orCol int
	if !p.inCallArg && p.match(TOK_OR) {
		orTok := p.tokens[p.pos-1]
		orLine, orCol = orTok.Line, orTok.Col
		p.disallowWhere = true
		fallback, err = p.parseUnary()
		p.disallowWhere = prevWhere
		if err != nil {
			return nil, err
		}
	}

	return &LookupExpr{
		Line: startTok.Line, Col: startTok.Col,
		Kind:     kind,
		Index:    idxExpr,
		Index2:   idx2Expr,
		Target:   target,
		Fallback: fallback,
		OrLine:   orLine,
		OrCol:    orCol,
	}, nil
}

func (p *Parser) parseTypedOrInlineSequence() (Expr, error) {
	cTok := p.advance() // consume `sequence`, `set`, or `bag`
	cKind := cTok.Lexeme
	if p.check(TOK_AS) {
		asTok := p.current()
		return nil, newError(
			"SyntaxError",
			asTok.Line,
			asTok.Col,
			p.source,
			fmt.Sprintf("Use '%s of <type>' instead of '%s as <type>'; 'as' is reserved for value conversions", cKind, cKind),
			fmt.Sprintf("Example: %s of number or %s of User with ... end", cKind, cKind),
		)
	}
	if p.match(TOK_OF) {
		typeName, typeLine, typeCol, err := p.parseTypeTarget(
			fmt.Sprintf("Expected element type ('number', 'text', or a 'def' record) after '%s of'", cKind),
			fmt.Sprintf("Example: %s of number, or %s of billing.invoice", cKind, cKind),
		)
		if err != nil {
			return nil, err
		}
		if !p.match(TOK_WITH) {
			return &TypedSequenceExpr{
				Line: cTok.Line, Col: cTok.Col,
				Kind:     cKind,
				ElemType: typeName,
				TypeLine: typeLine,
				TypeCol:  typeCol,
			}, nil
		}
		if typeName == "number" || typeName == "text" {
			return nil, newError(
				"TypeError",
				typeLine,
				typeCol,
				p.source,
				fmt.Sprintf("Built-in type %q cannot be used with '%s of ... with'", typeName, cKind),
				fmt.Sprintf("Only a 'def <name> ... end' record blueprint can be used with '%s of <name> with'. To create a populated %s of numbers/text, use '%s 1, 2, 3' or '%s of number'.", cKind, cKind, cKind, cKind),
			)
		}
		if !p.match(TOK_NEWLINE) {
			tok := p.current()
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				fmt.Sprintf("Expected newline after '%s of ... with'", cKind),
				"Put each record item on its own line and close with 'end'.",
			)
		}
		p.skipNewlines()
		var rows [][]WithFieldUpdate
		for !p.check(TOK_END) {
			if p.check(TOK_EOF) {
				return nil, newError(
					"SyntaxError",
					cTok.Line,
					cTok.Col,
					p.source,
					fmt.Sprintf("Record %s '%s of ... with' is missing 'end'", cKind, cKind),
					fmt.Sprintf("Close the %s block with 'end'.", cKind),
				)
			}
			var row []WithFieldUpdate
			for {
				upd, err := p.parseWithFieldUpdate()
				if err != nil {
					return nil, err
				}
				row = append(row, upd)
				if !p.match(TOK_COMMA) {
					break
				}
				p.skipNewlines()
			}
			if err := p.checkMissingWithComma(); err != nil {
				return nil, err
			}
			if err := p.expectStmtEnd(cKind + " record row"); err != nil {
				return nil, err
			}
			rows = append(rows, row)
			p.skipNewlines()
		}
		p.advance() // consume `end`
		return &TypedSequenceExpr{
			Line: cTok.Line, Col: cTok.Col,
			Kind:     cKind,
			ElemType: typeName,
			TypeLine: typeLine,
			TypeCol:  typeCol,
			Rows:     rows,
		}, nil
	}

	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Scalar '%s' cannot start on a new line", cKind),
			fmt.Sprintf("Scalar '%s' starts on the same line and never uses 'end' (wrap long lists after a trailing comma: '%s 1, 2,\\n    3, 4').", cKind, cKind),
		)
	}

	var elems []Expr
	for {
		el, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		elems = append(elems, el)
		if !p.match(TOK_COMMA) {
			break
		}
		p.skipNewlines()
	}
	return &SequenceExpr{
		Line: cTok.Line, Col: cTok.Col,
		Kind:        cKind,
		Elements:    elems,
		Homogeneous: true,
	}, nil
}

func (p *Parser) parseTypeTarget(errMsg, hint string) (string, int, int, error) {
	if !p.check(TOK_TEXT) && !p.check(TOK_NUMBER_KW) && !p.check(TOK_IDENT) {
		tok := p.current()
		return "", 0, 0, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("%s, got %q", errMsg, tok.Lexeme),
			hint,
		)
	}
	typeTok := p.advance()
	name := typeTok.Lexeme
	if typeTok.Type == TOK_IDENT && p.match(TOK_DOT) {
		if !p.check(TOK_IDENT) {
			cur := p.current()
			return "", 0, 0, newError(
				"SyntaxError",
				cur.Line,
				cur.Col,
				p.source,
				fmt.Sprintf("Expected type name after '%s.', got %q", name, cur.Lexeme),
				hint,
			)
		}
		subTok := p.advance()
		name = name + "." + subTok.Lexeme
	}
	return name, typeTok.Line, typeTok.Col, nil
}

func (p *Parser) parseNestedTypeTarget(errMsg, hint string) (string, int, int, error) {
	if p.check(TOK_SEQUENCE_KW) || p.check(TOK_SET_KW) || p.check(TOK_BAG_KW) || p.check(TOK_GRID_KW) {
		cTok := p.advance()
		cKind := cTok.Lexeme
		if !p.match(TOK_OF) {
			tok := p.current()
			return "", 0, 0, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				fmt.Sprintf("Expected 'of <type>' after '%s'", cKind),
				fmt.Sprintf("Example: %s of number", cKind),
			)
		}
		elem, _, _, err := p.parseNestedTypeTarget(
			fmt.Sprintf("Expected element type after '%s of'", cKind),
			fmt.Sprintf("Example: %s of number", cKind),
		)
		if err != nil {
			return "", 0, 0, err
		}
		return cKind + "<" + elem + ">", cTok.Line, cTok.Col, nil
	}
	if p.check(TOK_MAP_KW) {
		mTok := p.advance()
		valType, keyType, _, _, _, _, err := p.parseMapTypeSpec("nested map")
		if err != nil {
			return "", 0, 0, err
		}
		return "map<" + keyType + "," + valType + ">", mTok.Line, mTok.Col, nil
	}
	return p.parseTypeTarget(errMsg, hint)
}

func (p *Parser) parseMapTypeSpec(ctx string) (valType, keyType string, valLine, valCol, keyLine, keyCol int, err error) {
	if p.check(TOK_AS) {
		asTok := p.current()
		return "", "", 0, 0, 0, 0, newError(
			"SyntaxError",
			asTok.Line,
			asTok.Col,
			p.source,
			"Use 'map of <Val> by <Key>' instead of 'map as ...'; 'as' is reserved for value conversions",
			"Example: map of number by text",
		)
	}
	if !p.match(TOK_OF) {
		tok := p.current()
		msg := fmt.Sprintf("Expected 'of <Val> by <Key>' after 'map', got %q", tok.Lexeme)
		hint := "Empty map: map of number by text\nPopulated map:\n  map of number by text with\n      \"Ada\" -> 10\n  end"
		if ctx == "as map" {
			hint = "Write: <expr> as map of <Val> by text (e.g. data as map of number by text)"
		}
		return "", "", 0, 0, 0, 0, newError("SyntaxError", tok.Line, tok.Col, p.source, msg, hint)
	}
	valType, valLine, valCol, err = p.parseNestedTypeTarget(
		"Expected value type ('number', 'text', a 'def' record, or union) after 'map of'",
		"Example: map of number by text",
	)
	if err != nil {
		return "", "", 0, 0, 0, 0, err
	}
	if !p.check(TOK_IDENT) || p.current().Lexeme != "by" {
		tok := p.current()
		return "", "", 0, 0, 0, 0, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Expected 'by <Key>' after 'map of %s', got %q", valType, tok.Lexeme),
			fmt.Sprintf("Example: map of %s by text", valType),
		)
	}
	p.advance() // consume contextual `by`
	keyType, keyLine, keyCol, err = p.parseNestedTypeTarget(
		"Expected key type ('text', 'number', or a hashable 'def'/union) after 'by'",
		fmt.Sprintf("Example: map of %s by text", valType),
	)
	if err != nil {
		return "", "", 0, 0, 0, 0, err
	}
	return valType, keyType, valLine, valCol, keyLine, keyCol, nil
}

func isMapBlockEntryStart(tokens []Token, idx int) bool {
	for idx < len(tokens) && tokens[idx].Type == TOK_NEWLINE {
		idx++
	}
	if idx >= len(tokens) {
		return false
	}
	first := tokens[idx]
	switch first.Type {
	case TOK_EOF, TOK_END, TOK_ELSE, TOK_ARROW,
		TOK_TO, TOK_DEF, TOK_TEST, TOK_STEP, TOK_IMPORT,
		TOK_SAY, TOK_LOOP, TOK_SWARM,
		TOK_IF, TOK_EXPECT, TOK_MATCH, TOK_SPAWN, TOK_TAKE:
		return false
	}
	if first.Type == TOK_IDENT && idx+1 < len(tokens) && tokens[idx+1].Type == TOK_ASSIGN {
		return false
	}
	parenDepth := 0
	for k := idx; k < len(tokens); k++ {
		t := tokens[k].Type
		if t == TOK_NEWLINE || t == TOK_EOF {
			break
		}
		if t == TOK_LPAREN {
			parenDepth++
		} else if t == TOK_RPAREN {
			if parenDepth > 0 {
				parenDepth--
			}
		} else if parenDepth == 0 && t == TOK_ARROW {
			return true
		}
	}
	return false
}

func (p *Parser) hasArrowBeforeOnLine(tok Token) bool {
	for k := p.pos - 1; k >= 0; k-- {
		t := p.tokens[k]
		if t.Line < tok.Line || t.Type == TOK_NEWLINE {
			break
		}
		if t.Type == TOK_ARROW {
			return true
		}
	}
	return false
}

func (p *Parser) parseMapExpr() (Expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	mapTok := p.advance() // consume `map`
	valType, keyType, valLine, valCol, keyLine, keyCol, err := p.parseMapTypeSpec("map")
	if err != nil {
		return nil, err
	}

	out := &MapExpr{
		Line: mapTok.Line, Col: mapTok.Col,
		ValType:     valType,
		ValTypeLine: valLine,
		ValTypeCol:  valCol,
		KeyType:     keyType,
		KeyTypeLine: keyLine,
		KeyTypeCol:  keyCol,
	}

	if p.match(TOK_WITH) {
		if !p.match(TOK_NEWLINE) {
			tok := p.current()
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				fmt.Sprintf("Unexpected %q after 'map of %s by %s with'; single-line populated map literals are not allowed", tok.Lexeme, valType, keyType),
				fmt.Sprintf("Use the multi-line block form:\n  map of %s by %s with\n      key -> value\n  end", valType, keyType),
			)
		}
		if err := p.parseMapEntries(out, mapTok, valType, keyType); err != nil {
			return nil, err
		}
		return out, nil
	}

	// Single-line populated map literals are strictly forbidden.
	if !p.check(TOK_NEWLINE) && !p.check(TOK_EOF) && !p.check(TOK_END) && !p.check(TOK_ELSE) && !p.check(TOK_RPAREN) &&
		!p.check(TOK_PIPE) && !p.check(TOK_COMMA) && !p.check(TOK_IS) && !p.check(TOK_AND) && !p.check(TOK_OR) &&
		!p.check(TOK_AS) && !p.check(TOK_WHERE) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Unexpected %q after 'map of %s by %s'; single-line populated map literals are not allowed", tok.Lexeme, valType, keyType),
			fmt.Sprintf("Use the multi-line block form:\n  map of %s by %s with\n      key -> value\n  end", valType, keyType),
		)
	}

	// Reject deprecated populated map literal without `with` (while keeping empty maps in match arms, def fields, call args, and single-line `with`).
	if !p.hasArrowBeforeOnLine(mapTok) && !p.inCallArg && !p.inSingleLineWith &&
		p.check(TOK_NEWLINE) && isMapBlockEntryStart(p.tokens, p.pos) {
		tok := p.tokens[p.pos]
		for idx := p.pos; idx < len(p.tokens) && p.tokens[idx].Type == TOK_NEWLINE; idx++ {
			if idx+1 < len(p.tokens) {
				tok = p.tokens[idx+1]
			}
		}
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Populated map literal 'map of %s by %s' requires 'with' before entries", valType, keyType),
			fmt.Sprintf("Write:\n  map of %s by %s with\n      key -> value\n  end", valType, keyType),
		)
	}
	return out, nil
}

func (p *Parser) parseMapEntries(out *MapExpr, mapTok Token, valType, keyType string) error {
	p.skipNewlines()
	p.pushBlock("map", "", mapTok.Line)
	defer p.popBlock()

	prevDisallowAs := p.disallowAs
	prevDisallowWhere := p.disallowWhere
	prevDisallowWith := p.disallowWith
	prevInCallArg := p.inCallArg
	prevInSingleLineWith := p.inSingleLineWith

	for !p.check(TOK_END) {
		if p.check(TOK_EOF) {
			return newError(
				"SyntaxError",
				mapTok.Line,
				mapTok.Col,
				p.source,
				fmt.Sprintf("Map literal 'map of %s by %s with' is missing 'end'", valType, keyType),
				p.eofBlockHint("Close every multi-line map literal with 'end'."),
			)
		}
		p.disallowAs = false
		p.disallowWhere = true
		p.disallowWith = false
		p.inCallArg = false
		p.inSingleLineWith = false
		keyExpr, err := p.parseExpr()
		p.disallowAs = prevDisallowAs
		p.disallowWhere = prevDisallowWhere
		p.disallowWith = prevDisallowWith
		p.inCallArg = prevInCallArg
		p.inSingleLineWith = prevInSingleLineWith
		if err != nil {
			return err
		}
		if !p.check(TOK_ARROW) {
			tok := p.current()
			return newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				fmt.Sprintf("Expected '->' after map key, got %q", tok.Lexeme),
				"Write one 'key -> value' entry per line inside 'map of ... by ... with ... end'.",
			)
		}
		arrowTok := p.advance() // consume `->`
		prevArrowLine, err := p.enterArrowLine(arrowTok)
		if err != nil {
			return err
		}
		if p.check(TOK_NEWLINE) || p.check(TOK_EOF) || p.check(TOK_END) {
			p.arrowLine = prevArrowLine
			tok := p.current()
			return newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				"Expected value expression after '->' in map entry",
				"Write: key -> value",
			)
		}
		p.disallowAs = false
		p.disallowWhere = false
		p.disallowWith = false
		p.inCallArg = false
		p.inSingleLineWith = false
		valExpr, err := p.parseExpr()
		p.disallowAs = prevDisallowAs
		p.disallowWhere = prevDisallowWhere
		p.disallowWith = prevDisallowWith
		p.inCallArg = prevInCallArg
		p.inSingleLineWith = prevInSingleLineWith
		p.arrowLine = prevArrowLine
		if err != nil {
			return err
		}
		if err := p.expectStmtEnd("map entry"); err != nil {
			return err
		}
		kLine, kCol := keyExpr.Pos()
		out.Entries = append(out.Entries, MapEntryExpr{
			Line:  kLine,
			Col:   kCol,
			Key:   keyExpr,
			Value: valExpr,
		})
		p.skipNewlines()
	}
	p.advance() // consume `end`
	return nil
}

func (p *Parser) parseCallArgs(callee string, arity int) ([]Expr, error) {
	args := make([]Expr, 0, arity)
	if arity == 0 {
		return args, nil
	}
	prevDisallowAs := p.disallowAs
	prevInCallArg := p.inCallArg
	p.disallowAs = true
	p.inCallArg = true
	defer func() {
		p.disallowAs = prevDisallowAs
		p.inCallArg = prevInCallArg
	}()

	for i := range arity {
		if p.isCallArgBoundary() {
			cur := p.current()
			hint := fmt.Sprintf("Provide %d argument(s) for '%s', or wrap compound arguments in (...).", arity, callee)
			if callee == "ask" {
				hint = "Write: ask \"Prompt?\" or ask \"\""
			}
			return nil, newError(
				"SyntaxError",
				cur.Line,
				cur.Col,
				p.source,
				fmt.Sprintf("Function '%s' expects %d argument(s), got %d", callee, arity, i),
				hint,
			)
		}
		arg, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
	}
	return args, nil
}

func (p *Parser) parseLoopProjectExpr() (Expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	loopTok := p.advance() // consume `loop`
	if p.check(TOK_NEWLINE) || p.check(TOK_EOF) {
		return nil, newError(
			"SyntaxError",
			loopTok.Line,
			loopTok.Col,
			p.source,
			"'loop ... end' is a loop statement, not an expression",
			"Use 'loop over <iterable> -> <expr>' for inline projections.",
		)
	}
	iterExpr, err := p.parseOverIterable("loop", loopTok)
	if err != nil {
		return nil, err
	}

	arrowTok := p.current()
	if !p.match(TOK_ARROW) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Expected '-> <expr>' after 'loop over' iterable in expression",
			"Inline projection syntax: loop over <seq_or_range> -> <expr> (no 'end'). Use 'loop over <seq> ... end' on its own line for multi-line iterations.",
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
			"Single-line projection 'loop over ... -> <expr>' cannot span multiple lines or end with 'end'",
			"Put the expression on the same line right after '->' (with no 'end'), or extract multi-line element logic into a 'to' function.",
		)
	}
	if startErr := p.validateArrowExprStart(); startErr != nil {
		return nil, startErr
	}
	body, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	return &ProjectExpr{
		Line: arrowTok.Line, Col: arrowTok.Col,
		Source: iterExpr,
		Body:   body,
	}, nil
}

func (p *Parser) parseGridExpr() (Expr, error) {
	if err := p.enterDepth(); err != nil {
		return nil, err
	}
	defer p.exitDepth()

	gridTok := p.advance() // consume `grid`
	if p.check(TOK_IDENT) && p.current().Lexeme == "width" {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'grid width ... height ... of ...' was replaced by 'grid <x> <y> of <Type> [with <val>]'",
			"Use 'grid 10 20 of number' (default fill) or 'grid w h of number with init_val'.",
		)
	}
	if p.check(TOK_OF) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'grid' requires explicit '<x> <y>' dimensions before 'of <Type>'",
			"Use 'grid <x> <y> of <Type>' or 'grid <x> <y> of <Type> with\n  ...\nend'.",
		)
	}

	prevWhere, prevWith, prevAs, prevCall := p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg
	p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg = true, true, true, true
	xExpr, err := p.parseUnary()
	if err != nil {
		p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg = prevWhere, prevWith, prevAs, prevCall
		return nil, err
	}
	if p.check(TOK_OF) || p.isCallArgBoundary() || p.check(TOK_MINUS) {
		p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg = prevWhere, prevWith, prevAs, prevCall
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"'grid' requires both '<x>' and '<y>' dimensions before 'of <Type>'",
			"Write: grid 10 20 of number",
		)
	}
	yExpr, err := p.parseUnary()
	p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg = prevWhere, prevWith, prevAs, prevCall
	if err != nil {
		return nil, err
	}

	if !p.match(TOK_OF) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			fmt.Sprintf("Expected 'of <Type>' after 'grid <x> <y>', got %q", tok.Lexeme),
			"Write: grid 10 20 of number",
		)
	}

	elemType, elemLine, elemCol, err := p.parseNestedTypeTarget(
		"Expected element type ('number', 'text', or a 'def' type) after 'grid <x> <y> of'",
		"Example: grid 10 20 of number",
	)
	if err != nil {
		return nil, err
	}

	if !p.match(TOK_WITH) {
		return &GridExpr{
			Line: gridTok.Line, Col: gridTok.Col,
			XExpr:        xExpr,
			YExpr:        yExpr,
			ElemType:     elemType,
			ElemTypeLine: elemLine,
			ElemTypeCol:  elemCol,
		}, nil
	}

	if p.check(TOK_NEWLINE) {
		return p.parseGridRowsLiteral(gridTok, xExpr, yExpr, elemType, elemLine, elemCol)
	}

	p.disallowWhere, p.disallowWith = true, true
	fillExpr, err := p.parseUnary()
	p.disallowWhere, p.disallowWith = prevWhere, prevWith
	if err != nil {
		return nil, err
	}
	return &GridExpr{
		Line: gridTok.Line, Col: gridTok.Col,
		XExpr:        xExpr,
		YExpr:        yExpr,
		FillExpr:     fillExpr,
		ElemType:     elemType,
		ElemTypeLine: elemLine,
		ElemTypeCol:  elemCol,
	}, nil
}

func (p *Parser) parseGridRowsLiteral(gridTok Token, xExpr, yExpr Expr, elemType string, elemLine, elemCol int) (Expr, error) {
	if p.hasArrowBeforeOnLine(gridTok) || p.inCallArg || p.inSingleLineWith {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Multi-line 'grid ... with' literal must be bound to a variable on its own line",
			"Assign it first: 'g = grid <x> <y> of <Type> with\n  ...\nend'.",
		)
	}
	p.pushBlock("grid", "", gridTok.Line)
	defer p.popBlock()

	prevWhere, prevWith, prevAs, prevCall, prevSingleWith := p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg, p.inSingleLineWith
	p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg, p.inSingleLineWith = false, false, false, false, false
	defer func() {
		p.disallowWhere, p.disallowWith, p.disallowAs, p.inCallArg, p.inSingleLineWith = prevWhere, prevWith, prevAs, prevCall, prevSingleWith
	}()

	var rows [][]Expr
	p.skipNewlines()
	for !p.check(TOK_END) && !p.check(TOK_EOF) {
		rowStart := p.current()
		var row []Expr
		for {
			el, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			row = append(row, el)
			if !p.match(TOK_COMMA) {
				break
			}
			p.skipNewlines()
		}
		if len(rows) > 0 && len(row) != len(rows[0]) {
			return nil, newError(
				"SyntaxError",
				rowStart.Line,
				rowStart.Col,
				p.source,
				fmt.Sprintf("Grid row %d has %d column(s), expected %d to match row 1", len(rows)+1, len(row), len(rows[0])),
				"Every row in a 'grid ... with ... end' literal must have the exact same number of comma-separated columns.",
			)
		}
		rows = append(rows, row)
		if !p.check(TOK_NEWLINE) && !p.check(TOK_END) {
			tok := p.current()
			return nil, newError(
				"SyntaxError",
				tok.Line,
				tok.Col,
				p.source,
				fmt.Sprintf("Unexpected %q in grid row; separate columns with ',' and end each row with a newline", tok.Lexeme),
				"Example:\n  1, 2, 3\n  4, 5, 6",
			)
		}
		p.skipNewlines()
	}
	if !p.match(TOK_END) {
		tok := p.current()
		return nil, newError(
			"SyntaxError",
			tok.Line,
			tok.Col,
			p.source,
			"Multi-line 'grid' literal is missing 'end'",
			"Close the grid block with 'end'.",
		)
	}
	if len(rows) == 0 {
		return nil, newError(
			"SyntaxError",
			gridTok.Line,
			gridTok.Col,
			p.source,
			"Empty 'grid ... with ... end' block is not allowed; a grid must have at least 1 row and 1 column",
			fmt.Sprintf("Add at least one row or omit 'with' for default fill: 'grid <x> <y> of %s'.", elemType),
		)
	}
	return &GridExpr{
		Line: gridTok.Line, Col: gridTok.Col,
		XExpr:        xExpr,
		YExpr:        yExpr,
		ElemType:     elemType,
		ElemTypeLine: elemLine,
		ElemTypeCol:  elemCol,
		Rows:         rows,
	}, nil
}
