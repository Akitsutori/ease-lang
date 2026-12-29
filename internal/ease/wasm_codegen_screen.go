package ease

func matchTakeLoop(s *LoopStmt) (string, []Stmt, bool) {
	if s.Iterable != nil || len(s.Body) == 0 {
		return "", nil, false
	}
	as, ok := s.Body[0].(*AssignStmt)
	if !ok {
		return "", nil, false
	}
	if _, isTake := as.Value.(*TakeExpr); !isTake {
		return "", nil, false
	}
	return as.Name, s.Body[1:], true
}

func (wc *wasmCompiler) tryCompileScreenApp(initFn, stepFn uint32) (bool, error) {
	// Case A: `08_haunted_hotel.ease`-style: `screen:open` + `spawn renderFn` + `take events`
	// Case B: `06_window.ease`-style: `loop ... screen:present ... end`
	var hasScreen bool
	walkAllExprs(wc.prog, func(e Expr) {
		if ce, ok := e.(*CallExpr); ok && ce.Module == "screen" && (ce.Callee == "present" || ce.Callee == "open" || ce.Callee == "clear" || ce.Callee == "draw" || ce.Callee == "blit" || ce.Callee == "raster" || ce.Callee == "show") {
			hasScreen = true
		}
	})
	if !hasScreen {
		return false, nil
	}

	// Check if there is a `spawn renderFn` + `loop ... ev = take events ... end` inside `prog.Body` or a top-level called function.
	var renderFn *FuncDecl
	var takeLoop *LoopStmt
	var takeVar string
	var takeBody []Stmt
	var preTakeStmts []Stmt
	var openCall *CallExpr
	var preOpenStmts []Stmt
	var postBody []Stmt
	visitedFuncs := make(map[string]bool)

	var collectFromStmts func(stmts []Stmt, topLevel bool)
	visitExprCallee := func(e Expr, stmts []Stmt, idx int, topLevel bool, setPost bool) {
		var name string
		if ce, ok := e.(*CallExpr); ok && ce.Module == "" {
			name = ce.Callee
		} else if id, ok := e.(*IdentExpr); ok && setPost {
			name = id.Name
		}
		if name == "" || visitedFuncs[name] {
			return
		}
		if fi := wc.funcs[name]; fi != nil {
			visitedFuncs[name] = true
			if topLevel && setPost {
				postBody = stmts[idx+1:]
			}
			collectFromStmts(fi.decl.Body, false)
		}
	}
	collectFromStmts = func(stmts []Stmt, topLevel bool) {
		for idx, st := range stmts {
			switch s := st.(type) {
			case *SpawnStmt:
				if s.Call != nil && s.Call.Module == "" {
					if fi := wc.funcs[s.Call.Callee]; fi != nil {
						renderFn = fi.decl
					}
				}
			case *LoopStmt:
				if name, body, ok := matchTakeLoop(s); ok {
					takeLoop, takeVar, takeBody, preTakeStmts = s, name, body, stmts[:idx]
				}
			case *ExprStmt:
				if ce, ok := s.Expression.(*CallExpr); ok && ce.Module == "screen" && ce.Callee == "open" {
					openCall, preOpenStmts = ce, stmts[:idx]
				} else {
					visitExprCallee(s.Expression, stmts, idx, topLevel, true)
				}
			case *ReturnStmt:
				visitExprCallee(s.Value, stmts, idx, topLevel, false)
			case *AssignStmt:
				visitExprCallee(s.Value, stmts, idx, topLevel, true)
			}
		}
	}
	collectFromStmts(wc.prog.Body, true)

	if openCall != nil && renderFn != nil && takeLoop != nil {
		if err := wc.emitSpawnTakeScreenApp(initFn, stepFn, preOpenStmts, preTakeStmts, openCall, renderFn, takeVar, takeBody, postBody); err != nil {
			return false, err
		}
		return true, nil
	}

	// Case B: Direct `loop ... screen:present ... end` inside `prog.Body` or an entry function.
	var loopStmt *LoopStmt
	var preLoop []Stmt
	targetStmts := wc.prog.Body
	for _, st := range wc.prog.Body {
		var fnName string
		switch s := st.(type) {
		case *ExprStmt:
			if ce, ok := s.Expression.(*CallExpr); ok && ce.Module == "" {
				fnName = ce.Callee
			} else if id, ok := s.Expression.(*IdentExpr); ok {
				fnName = id.Name
			}
		case *AssignStmt:
			if ce, ok := s.Value.(*CallExpr); ok && ce.Module == "" {
				fnName = ce.Callee
			} else if id, ok := s.Value.(*IdentExpr); ok {
				fnName = id.Name
			}
		}
		if fnName != "" {
			if fi := wc.funcs[fnName]; fi != nil && len(fi.decl.Body) > 0 {
				targetStmts = fi.decl.Body
				break
			}
		}
	}
	for i, st := range targetStmts {
		if lp, ok := st.(*LoopStmt); ok {
			hasPres := false
			walkStmtsAndExprs(lp.Body, nil, func(e Expr) {
				if ce, ok := e.(*CallExpr); ok && ce.Module == "screen" && (ce.Callee == "present" || ce.Callee == "show") {
					hasPres = true
				}
			})
			if hasPres {
				loopStmt = lp
				preLoop = targetStmts[:i]
				break
			}
		}
	}
	if loopStmt != nil {
		if err := wc.emitDirectLoopScreenApp(initFn, stepFn, preLoop, loopStmt); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (wc *wasmCompiler) emitDirectLoopScreenApp(initFn, stepFn uint32, preLoop []Stmt, lp *LoopStmt) error {
	wc.activeGlobal = wc.mod.addGlobal(wasmI32, opI32Const)
	wc.frameIdxGlob = wc.mod.addGlobal(wasmF64, opF64Const)
	wc.hasScreenLoop = true

	wc.curFn = nil
	wc.locals = nil
	wc.localTypes = nil
	var ic wasmCodeBuf
	if err := wc.emitTopLevelConsts(&ic); err != nil {
		return err
	}
	if err := wc.emitStmts(&ic, preLoop); err != nil {
		return err
	}
	ic.i32Const(1)
	ic.globalSet(wc.activeGlobal)
	ic.f64Const(1)
	ic.globalSet(wc.frameIdxGlob)
	ic.i32Const(1)
	wc.mod.setFuncBody(initFn, wc.localTypes, ic.b)

	// stepFn: runs 1 iteration of lp.Body, increments frameIdxGlob, returns activeGlobal.
	wc.curFn = nil
	wc.locals = nil
	wc.localTypes = nil
	var sc wasmCodeBuf
	sc.globalGet(wc.activeGlobal)
	sc.op(opI32Eqz)
	sc.ifOp(wasmBlockVoid)
	sc.i32Const(0)
	sc.op(opReturn)
	sc.op(opEnd)

	// Bind `it` (and `it.index`) to frameIdxGlob
	itSlot := wc.ensureVar("it", wasmTypeInfo{kind: wkNum})
	idxSlot := wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	sc.globalGet(wc.frameIdxGlob)
	wc.emitSetVar(&sc, itSlot)
	sc.globalGet(wc.frameIdxGlob)
	wc.emitSetVar(&sc, idxSlot)

	sc.block() // break target for `-> end` / `-> "..."` inside step
	wc.loopDepth++
	wc.breakDepth = 0
	wc.reclaimableGrids, _ = computeReclaimableGrids(lp.Body, nil)
	wc.allowGlobalGridReclaim = true
	for _, st := range lp.Body {
		if err := wc.emitStepStmt(&sc, st); err != nil {
			wc.reclaimableGrids = nil
			wc.allowGlobalGridReclaim = false
			return err
		}
	}
	wc.reclaimableGrids = nil
	wc.allowGlobalGridReclaim = false
	wc.loopDepth--
	sc.op(opEnd)

	sc.globalGet(wc.frameIdxGlob)
	sc.f64Const(1)
	sc.op(opF64Add)
	sc.globalSet(wc.frameIdxGlob)

	sc.globalGet(wc.activeGlobal)
	wc.mod.setFuncBody(stepFn, wc.localTypes, sc.b)
	wc.hasScreenLoop = false
	return nil
}

func (wc *wasmCompiler) emitSpawnTakeScreenApp(initFn, stepFn uint32, preOpenStmts, preTakeStmts []Stmt, openCall *CallExpr, renderFn *FuncDecl, takeVar string, takeBody []Stmt, postBody []Stmt) error {
	wc.activeGlobal = wc.mod.addGlobal(wasmI32, opI32Const)
	wc.frameIdxGlob = wc.mod.addGlobal(wasmF64, opF64Const)
	wc.hasScreenLoop = true

	// ease_init: run pre-open and pre-take setup (e.g. win = screen.screen with ..., seen = list as text), open screen, set active = 1
	wc.curFn = nil
	wc.locals = nil
	wc.localTypes = nil
	var ic wasmCodeBuf
	if err := wc.emitTopLevelConsts(&ic); err != nil {
		return err
	}
	if err := wc.emitStmts(&ic, preOpenStmts); err != nil {
		return err
	}
	if err := wc.emitStmts(&ic, preTakeStmts); err != nil {
		return err
	}
	if len(openCall.Args) >= 1 {
		if err := wc.emitCallExpr(&ic, &CallExpr{Module: "screen", Callee: "open", Args: openCall.Args}); err != nil {
			return err
		}
	}
	ic.i32Const(1)
	ic.globalSet(wc.activeGlobal)
	ic.f64Const(1)
	ic.globalSet(wc.frameIdxGlob)
	ic.i32Const(1)
	wc.mod.setFuncBody(initFn, wc.localTypes, ic.b)

	// ease_step: drain poll_event into takeStmt.Body, then run 1 iteration of renderFn's loop
	wc.curFn = nil
	wc.locals = nil
	wc.localTypes = nil
	var sc wasmCodeBuf
	sc.globalGet(wc.activeGlobal)
	sc.op(opI32Eqz)
	sc.ifOp(wasmBlockVoid)
	sc.i32Const(0)
	sc.op(opReturn)
	sc.op(opEnd)

	// Poll queued DOM events
	evRecSlot := wc.ensureVar(takeVar, wasmTypeInfo{kind: wkRec, name: "screen.Event"})
	sc.block()
	sc.loop()
	sc.i32Const(int32(wasmEventBufAddr))
	sc.call(wc.rt.impPollEvent)
	sc.op(opI32Eqz)
	sc.brIf()
	wc.emitBuildEventRecordFromBuf(&sc)
	wc.emitSetVar(&sc, evRecSlot)
	// Execute take loop body (check close/escape -> activeGlobal = 0)
	for _, st := range takeBody {
		if cg, ok := st.(*CheckGuardStmt); ok && len(cg.Rules) == 1 {
			if _, isStop := cg.Rules[0].Action.(*LoopStopStmt); isStop {
				if err := wc.emitExpr(&sc, cg.Rules[0].Cond, wasmTypeInfo{kind: wkCond}); err != nil {
					return err
				}
				sc.ifOp(wasmBlockVoid)
				sc.i32Const(0)
				sc.globalSet(wc.activeGlobal)
				sc.br(2)
				sc.op(opEnd)
				continue
			}
		}
		if err := wc.emitStmt(&sc, st); err != nil {
			return err
		}
	}
	sc.br(0)
	sc.op(opEnd)
	sc.op(opEnd)

	// Run 1 tick of renderFn's loop (or body)
	idxSlot := wc.ensureVar("it.index", wasmTypeInfo{kind: wkNum})
	sc.globalGet(wc.frameIdxGlob)
	wc.emitSetVar(&sc, idxSlot)
	sc.block()
	wc.loopDepth++
	wc.breakDepth = 0
	for _, st := range renderFn.Body {
		if lp, ok := st.(*LoopStmt); ok {
			for _, lst := range lp.Body {
				if err := wc.emitStepStmt(&sc, lst); err != nil {
					return err
				}
			}
		} else {
			if err := wc.emitStmt(&sc, st); err != nil {
				return err
			}
		}
	}
	wc.loopDepth--
	sc.op(opEnd)
	sc.globalGet(wc.frameIdxGlob)
	sc.f64Const(1)
	sc.op(opF64Add)
	sc.globalSet(wc.frameIdxGlob)

	sc.globalGet(wc.activeGlobal)
	sc.op(opI32Eqz)
	sc.ifOp(wasmBlockVoid)
	if err := wc.emitStmts(&sc, postBody); err != nil {
		return err
	}
	sc.op(opEnd)

	sc.globalGet(wc.activeGlobal)
	wc.mod.setFuncBody(stepFn, wc.localTypes, sc.b)
	wc.hasScreenLoop = false
	return nil
}

func (wc *wasmCompiler) emitStepStmt(c *wasmCodeBuf, st Stmt) error {
	if _, isStop := st.(*LoopStopStmt); isStop {
		c.i32Const(0)
		c.globalSet(wc.activeGlobal)
		c.br(0)
		return nil
	}
	if cg, ok := st.(*CheckGuardStmt); ok && len(cg.Rules) == 1 {
		if cg.Rules[0].Action != nil {
			_, isStop := cg.Rules[0].Action.(*LoopStopStmt)
			_, isRet := cg.Rules[0].Action.(*ReturnStmt)
			if isStop || isRet {
				_ = wc.emitExpr(c, cg.Rules[0].Cond, wasmTypeInfo{kind: wkCond})
				c.ifOp(wasmBlockVoid)
				c.i32Const(0)
				c.globalSet(wc.activeGlobal)
				c.br(1)
				c.op(opEnd)
				return nil
			}
		}
	}
	return wc.emitStmt(c, st)
}

func (wc *wasmCompiler) emitBuildEventRecordFromBuf(c *wasmCodeBuf) {
	lay := wc.records["screen.Event"]
	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	recTmp := wc.allocLocal(wasmI32)
	c.localSet(recTmp)

	// kind @0: 1=close, 2=key, 3=click, 4=move
	kindSlot := lay.byName["kind"]
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load8U, 0, 0)
	evKindTmp := wc.allocLocal(wasmI32)
	c.localSet(evKindTmp)

	c.localGet(recTmp)
	c.localGet(evKindTmp)
	c.i32Const(1)
	c.op(opI32Eq)
	c.ifOp(wasmI64)
	c.i64Const(int64(wc.mod.internString("close")))
	c.op(opElse)
	c.localGet(evKindTmp)
	c.i32Const(2)
	c.op(opI32Eq)
	c.ifOp(wasmI64)
	c.i64Const(int64(wc.mod.internString("key")))
	c.op(opElse)
	c.localGet(evKindTmp)
	c.i32Const(3)
	c.op(opI32Eq)
	c.ifOp(wasmI64)
	c.i64Const(int64(wc.mod.internString("click")))
	c.op(opElse)
	c.i64Const(int64(wc.mod.internString("move")))
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)
	c.memOp(opI64Store, 3, kindSlot.offset)

	// x @8, y @16
	c.localGet(recTmp)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opF64Load, 3, 8)
	c.memOp(opF64Store, 3, lay.byName["x"].offset)
	c.localGet(recTmp)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opF64Load, 3, 16)
	c.memOp(opF64Store, 3, lay.byName["y"].offset)

	// key_ptr @24, key_len @28 -> packed i64
	c.localGet(recTmp)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load, 2, 24)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load, 2, 28)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.memOp(opI64Store, 3, lay.byName["key"].offset)

	c.localGet(recTmp)
}

func (wc *wasmCompiler) emitBuildFrameStateFromBuf(c *wasmCodeBuf) {
	// Polls 1 event from env.poll_event(wasmEventBufAddr) and returns a `screen.frame_state` record ptr.
	lay := wc.records["screen.FrameState"]
	c.i32Const(int32(wasmEventBufAddr))
	c.call(wc.rt.impPollEvent)
	hasEv := wc.allocLocal(wasmI32)
	c.localSet(hasEv)

	c.i32Const(int32(lay.size))
	c.call(wc.rt.fnAlloc)
	recTmp := wc.allocLocal(wasmI32)
	c.localSet(recTmp)

	evKind := wc.allocLocal(wasmI32)
	c.localGet(hasEv)
	c.ifOp(wasmI32)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load8U, 0, 0)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(evKind)

	// status: "closed" if evKind == 1, else "open"
	c.localGet(recTmp)
	c.localGet(evKind)
	c.i32Const(1)
	c.op(opI32Eq)
	c.ifOp(wasmI64)
	c.i64Const(int64(wc.mod.internString("closed")))
	c.op(opElse)
	c.i64Const(int64(wc.mod.internString("open")))
	c.op(opEnd)
	c.memOp(opI64Store, 3, lay.byName["status"].offset)

	// Poll currently held keys into `keys` (list<text>) and fall back to keys[0] for `key`.
	const maxHeldKeys = 16
	keysBuf := wc.allocLocal(wasmI32)
	c.i32Const(maxHeldKeys * 8)
	c.call(wc.rt.fnAlloc)
	c.localTee(keysBuf)
	c.i32Const(maxHeldKeys)
	c.call(wc.rt.impPollKeys)
	keyCount := wc.allocLocal(wasmI32)
	c.localSet(keyCount)

	keysList := wc.allocLocal(wasmI32)
	c.i32Const(maxHeldKeys)
	c.call(wc.rt.fnListNew)
	c.localSet(keysList)

	ki := wc.allocLocal(wasmI32)
	c.i32Const(0)
	c.localSet(ki)
	c.block()
	c.loop()
	c.localGet(ki)
	c.localGet(keyCount)
	c.op(opI32GeS)
	c.brIf()
	c.localGet(keysList)
	c.localGet(keysBuf)
	c.localGet(ki)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(keysBuf)
	c.localGet(ki)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 4)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.call(wc.rt.fnListPush)
	c.localSet(keysList)
	c.localGet(ki)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(ki)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(recTmp)
	c.localGet(keysList)
	c.memOp(opI32Store, 2, lay.byName["keys"].offset)

	// key: event key if present and non-empty, else first held key (if not closed), else ""
	evKeyLen := wc.allocLocal(wasmI32)
	c.localGet(hasEv)
	c.ifOp(wasmI32)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load, 2, 28)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(evKeyLen)

	c.localGet(recTmp)
	c.localGet(evKeyLen)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmI64)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opI32Load, 2, 24)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(evKeyLen)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.op(opElse)
	c.localGet(evKind)
	c.i32Const(1)
	c.op(opI32Ne)
	c.localGet(keyCount)
	c.i32Const(0)
	c.op(opI32GtS)
	c.op(opI32And)
	c.ifOp(wasmI64)
	c.localGet(keysBuf)
	c.memOp(opI32Load, 2, 0)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(keysBuf)
	c.memOp(opI32Load, 2, 4)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
	c.op(opElse)
	c.i64Const(int64(wc.mod.internString("")))
	c.op(opEnd)
	c.op(opEnd)
	c.memOp(opI64Store, 3, lay.byName["key"].offset)

	// mouse_x, mouse_y (persistent pointer coordinates written on every poll_event call)
	c.localGet(recTmp)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opF64Load, 3, 8)
	c.memOp(opF64Store, 3, lay.byName["mouse_x"].offset)

	c.localGet(recTmp)
	c.i32Const(int32(wasmEventBufAddr))
	c.memOp(opF64Load, 3, 16)
	c.memOp(opF64Store, 3, lay.byName["mouse_y"].offset)

	// wheel_x, wheel_y (default 0 on poll_event path)
	if f, ok := lay.byName["wheel_x"]; ok {
		c.localGet(recTmp)
		c.f64Const(0)
		c.memOp(opF64Store, 3, f.offset)
	}
	if f, ok := lay.byName["wheel_y"]; ok {
		c.localGet(recTmp)
		c.f64Const(0)
		c.memOp(opF64Store, 3, f.offset)
	}
	if f, ok := lay.byName["mouse_down"]; ok {
		c.localGet(recTmp)
		c.i32Const(int32(wasmEventBufAddr))
		c.memOp(opI32Load8U, 0, 1)
		c.op(opF64ConvertI32U)
		c.memOp(opF64Store, 3, f.offset)
	}

	c.localGet(recTmp)
}

func (wc *wasmCompiler) emitOpenScreenFromExpr(c *wasmCodeBuf, scrExpr Expr) error {
	scrT := wasmTypeInfo{kind: wkRec, name: "screen.Screen"}
	scrPtr := wc.allocLocal(wasmI32)
	if err := wc.emitExpr(c, scrExpr, scrT); err != nil {
		return err
	}
	c.localSet(scrPtr)
	lay := wc.records["screen.Screen"]
	// Parse win.fps (text like "60" or "unlimited") -> f64 (default 60.0 if <= 0 or non-numeric)
	okPtr := wc.allocLocal(wasmI32)
	fpsVal := wc.allocLocal(wasmF64)
	c.i32Const(8)
	c.call(wc.rt.fnAlloc)
	c.localSet(okPtr)
	c.localGet(scrPtr)
	c.memOp(opI64Load, 3, lay.byName["fps"].offset)
	c.localGet(okPtr)
	c.call(wc.rt.fnTextToF64)
	c.localSet(fpsVal)
	c.localGet(okPtr)
	c.memOp(opI32Load, 2, 0)
	c.op(opI32Eqz)
	c.ifOp(wasmBlockVoid)
	c.f64Const(60)
	c.localSet(fpsVal)
	c.op(opEnd)
	c.localGet(fpsVal)
	c.f64Const(0)
	c.op(opF64Le)
	c.ifOp(wasmBlockVoid)
	c.f64Const(60)
	c.localSet(fpsVal)
	c.op(opEnd)

	c.localGet(scrPtr)
	c.memOp(opF64Load, 3, lay.byName["width"].offset)
	c.localGet(scrPtr)
	c.memOp(opF64Load, 3, lay.byName["height"].offset)
	c.localGet(scrPtr)
	c.memOp(opI64Load, 3, lay.byName["title"].offset)
	titleTmp := wc.allocLocal(wasmI64)
	c.localTee(titleTmp)
	emitUnpackPtr(c)
	c.localGet(titleTmp)
	emitUnpackLen(c)
	c.localGet(fpsVal)
	if curField, ok := lay.byName["cursor"]; ok {
		c.localGet(scrPtr)
		c.memOp(opI64Load, 3, curField.offset)
		c.i64Const(int64(wc.mod.internString("locked")))
		c.call(wc.rt.fnStrEq)
	} else {
		c.i32Const(0)
	}
	c.call(wc.rt.impOpenScreen)
	c.i32Const(1)
	c.globalSet(wc.screenOpenedGlob)
	return nil
}

type shapeWireField struct {
	name string
	kind byte // 0 = f64, 1 = style, 2 = text, 3 = Point2D (nested x, y f64), 4 = alpha (f32), 5 = blend (u8: 1="add")
}

type shapeWireSpec struct {
	opcode  byte
	recName string
	fields  []shapeWireField
}

var screenShapeWireSpecs = []shapeWireSpec{
	{1, "screen.Circle", []shapeWireField{{"x", 0}, {"y", 0}, {"size", 0}, {"stroke", 0}, {"style", 1}, {"color", 2}, {"alpha", 4}, {"blend", 5}}},
	{2, "screen.Box", []shapeWireField{{"x", 0}, {"y", 0}, {"width", 0}, {"height", 0}, {"stroke", 0}, {"style", 1}, {"color", 2}, {"alpha", 4}, {"blend", 5}}},
	{3, "screen.Line", []shapeWireField{{"start", 3}, {"finish", 3}, {"width", 0}, {"color", 2}, {"alpha", 4}, {"blend", 5}}},
	{4, "screen.Triangle", []shapeWireField{{"start", 3}, {"middle", 3}, {"finish", 3}, {"stroke", 0}, {"style", 1}, {"color", 2}, {"alpha", 4}, {"blend", 5}}},
	{5, "screen.Label", []shapeWireField{{"x", 0}, {"y", 0}, {"size", 0}, {"content", 2}, {"color", 2}}},
}

func emitAdvancePos(c *wasmCodeBuf, posLocal uint32, delta int32) {
	c.localGet(posLocal)
	c.i32Const(delta)
	c.op(opI32Add)
	c.localSet(posLocal)
}

func (wc *wasmCompiler) emitSerializeShape(c *wasmCodeBuf, posLocal, recLocal uint32, spec shapeWireSpec) {
	lay := wc.records[spec.recName]
	if lay == nil {
		return
	}
	c.localGet(posLocal)
	c.i32Const(int32(spec.opcode))
	c.memOp(opI32Store8, 0, 0)
	emitAdvancePos(c, posLocal, 1)

	for _, f := range spec.fields {
		rf := lay.byName[f.name]
		switch f.kind {
		case 0: // f64
			c.localGet(posLocal)
			c.localGet(recLocal)
			c.memOp(opF64Load, 3, rf.offset)
			c.memOp(opF64Store, 3, 0)
			emitAdvancePos(c, posLocal, 8)
		case 1: // style
			solidStr := wc.mod.internString("solid")
			c.localGet(posLocal)
			c.localGet(recLocal)
			c.memOp(opI64Load, 3, rf.offset)
			c.i64Const(int64(solidStr))
			c.call(wc.rt.fnStrEq)
			c.memOp(opI32Store8, 0, 0)
			emitAdvancePos(c, posLocal, 1)
		case 2: // text (ptr@0, len@4)
			c.localGet(posLocal)
			c.localGet(recLocal)
			c.memOp(opI64Load, 3, rf.offset)
			emitUnpackPtr(c)
			c.memOp(opI32Store, 2, 0)
			c.localGet(posLocal)
			c.localGet(recLocal)
			c.memOp(opI64Load, 3, rf.offset)
			emitUnpackLen(c)
			c.memOp(opI32Store, 2, 4)
			emitAdvancePos(c, posLocal, 8)
		case 3: // nested Point2D (x: f64, y: f64) — zero extra locals so fnPresentScene indices stay intact
			ptLay := wc.records["screen.Point2D"]
			if ptLay != nil {
				c.localGet(posLocal)
				c.localGet(recLocal)
				c.memOp(opI32Load, 2, rf.offset)
				c.memOp(opF64Load, 3, ptLay.byName["x"].offset)
				c.memOp(opF64Store, 3, 0)
				emitAdvancePos(c, posLocal, 8)

				c.localGet(posLocal)
				c.localGet(recLocal)
				c.memOp(opI32Load, 2, rf.offset)
				c.memOp(opF64Load, 3, ptLay.byName["y"].offset)
				c.memOp(opF64Store, 3, 0)
				emitAdvancePos(c, posLocal, 8)
			}
		case 4: // alpha (f64 -> f32)
			c.localGet(posLocal)
			c.localGet(recLocal)
			c.memOp(opF64Load, 3, rf.offset)
			c.op(opF32DemoteF64)
			c.memOp(opF32Store, 2, 0)
			emitAdvancePos(c, posLocal, 4)
		case 5: // blend (1="add", 0="normal")
			addStr := wc.mod.internString("add")
			c.localGet(posLocal)
			c.localGet(recLocal)
			c.memOp(opI64Load, 3, rf.offset)
			c.i64Const(int64(addStr))
			c.call(wc.rt.fnStrEq)
			c.memOp(opI32Store8, 0, 0)
			emitAdvancePos(c, posLocal, 1)
		}
	}
}

func (wc *wasmCompiler) emitDispatchShapeUnion(c *wasmCodeBuf, tagLocal uint32, onMatch func(shapeWireSpec)) {
	for _, spec := range screenShapeWireSpecs {
		c.localGet(tagLocal)
		c.i32Const(int32(spec.opcode))
		c.op(opI32Eq)
		c.ifOp(wasmBlockVoid)
		onMatch(spec)
		c.op(opEnd)
	}
}

func (wc *wasmCompiler) emitDrawShapeItem(c *wasmCodeBuf, itemLocal uint32, itemType wasmTypeInfo) {
	mark := wc.allocLocal(wasmI32)
	buf := wc.allocLocal(wasmI32)
	pos := wc.allocLocal(wasmI32)
	c.globalGet(wc.rt.heapPtrGlobal)
	c.localSet(mark)
	c.i32Const(80)
	c.call(wc.rt.fnAlloc)
	c.localSet(buf)

	emitRecordOp := func(recLocal uint32, spec shapeWireSpec) {
		if wc.records[spec.recName] == nil {
			return
		}
		c.localGet(buf)
		c.localSet(pos)
		wc.emitSerializeShape(c, pos, recLocal, spec)
		c.localGet(buf)
		c.localGet(pos)
		c.localGet(buf)
		c.op(opI32Sub)
		c.call(wc.rt.impDrawShape)
	}

	if itemType.kind == wkUnion {
		tagL := wc.allocLocal(wasmI32)
		payL := wc.allocLocal(wasmI32)
		c.localGet(itemLocal)
		c.memOp(opI32Load, 2, 0)
		c.localSet(tagL)
		c.localGet(itemLocal)
		c.memOp(opI32Load, 2, 8)
		c.localSet(payL)
		wc.emitDispatchShapeUnion(c, tagL, func(spec shapeWireSpec) {
			emitRecordOp(payL, spec)
		})
		c.localGet(mark)
		c.globalSet(wc.rt.heapPtrGlobal)
		return
	}

	for _, spec := range screenShapeWireSpecs {
		if itemType.name == spec.recName {
			emitRecordOp(itemLocal, spec)
			break
		}
	}
	c.localGet(mark)
	c.globalSet(wc.rt.heapPtrGlobal)
}

func emitStorePoint3DF32(c *wasmCodeBuf, dstBuf uint32, dstOff uint32, ptLay *wasmRecordLayout) {
	// Reads Point3D* from local 11 (shared across emitRasterMeshHelper and emitRenderWorldHelper).
	const ptPtrLocal uint32 = 11
	if ptLay == nil {
		return
	}
	for i, field := range []string{"x", "y", "z"} {
		c.localGet(dstBuf)
		c.localGet(ptPtrLocal)
		c.ifOp(wasmF64)
		c.localGet(ptPtrLocal)
		c.memOp(opF64Load, 3, ptLay.byName[field].offset)
		c.op(opElse)
		c.f64Const(0)
		c.op(opEnd)
		c.op(opF32DemoteF64)
		c.memOp(opF32Store, 2, dstOff+uint32(i*4))
	}
}

func emitStoreRecF64AsF32(c *wasmCodeBuf, dstBuf uint32, dstOff uint32, recLocal uint32, recOff uint32) {
	c.localGet(dstBuf)
	c.localGet(recLocal)
	c.memOp(opF64Load, 3, recOff)
	c.op(opF32DemoteF64)
	c.memOp(opF32Store, 2, dstOff)
}

func emitStorePackedTextRef(c *wasmCodeBuf, dstBuf uint32, dstOff uint32, recLocal uint32, recOff uint32) {
	c.localGet(dstBuf)
	c.localGet(recLocal)
	c.memOp(opI64Load, 3, recOff)
	emitUnpackPtr(c)
	c.memOp(opI32Store, 2, dstOff)
	c.localGet(dstBuf)
	c.localGet(recLocal)
	c.memOp(opI64Load, 3, recOff)
	emitUnpackLen(c)
	c.memOp(opI32Store, 2, dstOff+4)
}

func (wc *wasmCompiler) emitRasterMeshHelper() {
	// Packs `screen.Mesh3D` (param 0: i32) and `screen.Camera3D` (param 1: i32) into a
	// compact binary buffer, preserving heapPtr via frameMarkGlobal around env.raster_mesh:
	//   Header (36 B): camPos(3×f32), yaw, pitch, roll, fov(4×f32), triCount(u32), lightCount(u32)
	//   Triangles (triCount × 44 B): start(3×f32), middle(3×f32), finish(3×f32), colorPtr(u32), colorLen(u32)
	//   Lights (lightCount × 24 B): pos(3×f32), intensity(f32), colorPtr(u32), colorLen(u32)
	meshLay := wc.records["screen.Mesh3D"]
	camLay := wc.records["screen.Camera3D"]
	triLay := wc.records["screen.Triangle3D"]
	lightLay := wc.records["screen.Light3D"]
	ptLay := wc.records["screen.Point3D"]
	if meshLay == nil || camLay == nil || triLay == nil || lightLay == nil || ptLay == nil {
		wc.mod.setFuncBody(wc.rt.fnRasterMesh, nil, nil)
		return
	}

	var c wasmCodeBuf
	// locals: 2=trisList, 3=lightsList, 4=triCount, 5=lightCount, 6=buf, 7=pos,
	//         8=i, 9=data, 10=item, 11=ptPtr
	locals := []byte{
		wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32,
		wasmI32, wasmI32, wasmI32, wasmI32,
	}

	c.globalGet(wc.rt.heapPtrGlobal)
	c.globalSet(wc.rt.frameMarkGlobal)

	// Load trisList (2) and triCount (4)
	c.localGet(0)
	c.memOp(opI32Load, 2, meshLay.byName["triangles"].offset)
	c.localTee(2)
	c.ifOp(wasmI32)
	c.localGet(2)
	c.memOp(opI32Load, 2, 4)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(4)

	// Load lightsList (3) and lightCount (5)
	c.localGet(0)
	c.memOp(opI32Load, 2, meshLay.byName["lights"].offset)
	c.localTee(3)
	c.ifOp(wasmI32)
	c.localGet(3)
	c.memOp(opI32Load, 2, 4)
	c.op(opElse)
	c.i32Const(0)
	c.op(opEnd)
	c.localSet(5)

	// buf = alloc(36 + triCount*44 + lightCount*24)
	c.i32Const(36)
	c.localGet(4)
	c.i32Const(44)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.localGet(5)
	c.i32Const(24)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.call(wc.rt.fnAlloc)
	c.localSet(6)

	// Camera header
	c.localGet(1)
	c.memOp(opI32Load, 2, camLay.byName["position"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 6, 0, ptLay)
	emitStoreRecF64AsF32(&c, 6, 12, 1, camLay.byName["yaw"].offset)
	emitStoreRecF64AsF32(&c, 6, 16, 1, camLay.byName["pitch"].offset)
	emitStoreRecF64AsF32(&c, 6, 20, 1, camLay.byName["roll"].offset)
	emitStoreRecF64AsF32(&c, 6, 24, 1, camLay.byName["fov"].offset)
	c.localGet(6)
	c.localGet(4)
	c.memOp(opI32Store, 2, 28)
	c.localGet(6)
	c.localGet(5)
	c.memOp(opI32Store, 2, 32)

	c.localGet(6)
	c.i32Const(36)
	c.op(opI32Add)
	c.localSet(7) // pos

	// Serialize triangles
	c.localGet(4)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	c.localGet(2)
	c.memOp(opI32Load, 2, 0)
	c.localSet(9)
	c.i32Const(0)
	c.localSet(8)
	c.block()
	c.loop()
	c.localGet(8)
	c.localGet(4)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(9)
	c.localGet(8)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localSet(10)

	for vi, field := range []string{"start", "middle", "finish"} {
		c.localGet(10)
		c.memOp(opI32Load, 2, triLay.byName[field].offset)
		c.localSet(11)
		emitStorePoint3DF32(&c, 7, uint32(vi*12), ptLay)
	}
	emitStorePackedTextRef(&c, 7, 36, 10, triLay.byName["color"].offset)
	emitAdvancePos(&c, 7, 44)

	c.localGet(8)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(8)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)

	// Serialize lights
	c.localGet(5)
	c.i32Const(0)
	c.op(opI32GtS)
	c.ifOp(wasmBlockVoid)
	c.localGet(3)
	c.memOp(opI32Load, 2, 0)
	c.localSet(9)
	c.i32Const(0)
	c.localSet(8)
	c.block()
	c.loop()
	c.localGet(8)
	c.localGet(5)
	c.op(opI32GeS)
	c.brIf()

	c.localGet(9)
	c.localGet(8)
	c.i32Const(8)
	c.op(opI32Mul)
	c.op(opI32Add)
	c.memOp(opI32Load, 2, 0)
	c.localSet(10)

	c.localGet(10)
	c.memOp(opI32Load, 2, lightLay.byName["position"].offset)
	c.localSet(11)
	emitStorePoint3DF32(&c, 7, 0, ptLay)
	emitStoreRecF64AsF32(&c, 7, 12, 10, lightLay.byName["intensity"].offset)
	emitStorePackedTextRef(&c, 7, 16, 10, lightLay.byName["color"].offset)
	emitAdvancePos(&c, 7, 24)

	c.localGet(8)
	c.i32Const(1)
	c.op(opI32Add)
	c.localSet(8)
	c.br(0)
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)

	// Call env.raster_mesh(buf, pos - buf)
	c.localGet(6)
	c.localGet(7)
	c.localGet(6)
	c.op(opI32Sub)
	c.call(wc.rt.impRasterMesh)

	// Reclaim temporary buffer immediately
	c.globalGet(wc.rt.frameMarkGlobal)
	c.globalSet(wc.rt.heapPtrGlobal)

	wc.mod.setFuncBody(wc.rt.fnRasterMesh, locals, c.b)
}
