package ease

const wasmEventBufAddr uint32 = 0x0100 // 32-byte static event buffer below staticBase (0x0140)
const wasmStaticBase uint32 = 0x0140

type wasmRuntime struct {
	mod *wasmModule

	// Globals
	heapPtrGlobal      uint32
	frameMarkGlobal    uint32
	gridFreeHeadGlobal uint32

	// Host imports (env.*)
	impLog            uint32
	impPanic          uint32
	impOpenScreen     uint32
	impClearScreen    uint32
	impDrawShape      uint32
	impBlitGrid       uint32
	impUploadTex      uint32
	impUploadRGBA     uint32
	impUploadImgBytes uint32
	impRenderWorld    uint32
	impExportGlb      uint32
	impExportPng      uint32
	impPollEvent      uint32
	impPollKeys       uint32
	impRandomInt      uint32
	impPlayMelody     uint32
	impStopMelody     uint32
	impF64ToText      uint32

	// CLI / Native host imports (only registered when allowHostCLI is true)
	impAsk              uint32
	impLoadFile         uint32
	impSaveFile         uint32
	impSysArgs          uint32
	impSysEnv           uint32
	impSysRun           uint32
	impSysRemove        uint32
	impSysStat          uint32
	impSysList          uint32
	impSysMkdir         uint32
	impSysMove          uint32
	impSysCopy          uint32
	impSysAppend        uint32
	impSysCwd           uint32
	impSysSleep         uint32
	impSysExitCode      uint32
	impSysExitMsg       uint32
	impSysNow           uint32
	impSysClock         uint32
	impStepBegin        uint32
	impStepEnd          uint32
	impStepFail         uint32
	impGridProjDispatch uint32
	fnHeapPtr           uint32

	// Runtime functions
	fnAlloc              uint32
	fnMemcpy             uint32
	fnStrEq              uint32
	fnStrCmp             uint32
	fnStrConcat          uint32
	fnF64ToText          uint32
	fnTextToF64          uint32
	fnStrContains        uint32
	fnStrTrim            uint32
	fnStrUpper           uint32
	fnStrLower           uint32
	fnUtf8RuneLen        uint32
	fnUtf8ByteOffset     uint32
	fnStrSlice           uint32
	fnStrSplit           uint32
	fnStrJoin            uint32
	fnStrReplace         uint32
	fnBytesValidUtf8     uint32
	fnExtractBytes       uint32
	fnTextDetect         uint32
	fnResolveEncoding    uint32
	fnAppendRune         uint32
	fnDecodeUTF8         uint32
	fnDecodeUTF16        uint32
	fnDecodeSingleByte   uint32
	fnTextDecodeRecover  uint32
	fnIndexOfFrom        uint32
	fnUtf8RuneStep       uint32
	fnTextExtractLit     uint32
	fnTextExtractPat     uint32
	matchPrefixGlob      uint32
	matchEndGlob         uint32
	fnListNew            uint32
	fnListPush           uint32
	fnListGet            uint32
	fnListSet            uint32
	fnListLen            uint32
	fnListRange          uint32
	fnListSum            uint32
	fnListAvg            uint32
	fnListSlice          uint32
	fnListSortNum        uint32
	fnListSortText       uint32
	fnListContainsNum    uint32
	fnListContainsText   uint32
	fnGridAlloc          uint32
	fnGridFree           uint32
	fnGridNew            uint32
	fnGridGet            uint32
	fnGridSet            uint32
	fnGridSetInPlace     uint32
	fnGridSize           uint32
	fnGridSum            uint32
	fnGridAvg            uint32
	fnGridCountNum       uint32
	fnGridCountText      uint32
	fnGridContainsNum    uint32
	fnGridContainsText   uint32
	fnGridEqNum          uint32
	fnGridEqText         uint32
	fnGridEqRec          uint32
	fnGridToList         uint32
	fnUnionEq            uint32
	fnMapNew             uint32
	fnMapHash            uint32
	fnMapHtAlloc         uint32
	fnMapHtRebuild       uint32
	fnMapFindIdx         uint32
	fnMapInsert          uint32
	fnMapUpdate          uint32
	fnMapUpsert          uint32
	fnMapExclude         uint32
	fnMapMerge           uint32
	fnSetNew             uint32
	fnSetFindIdx         uint32
	fnSetInclude         uint32
	fnSetExclude         uint32
	fnSetMerge           uint32
	fnSetEq              uint32
	fnRecEq              uint32
	fnParseStrictNum     uint32
	fnMatchCast          uint32
	fnMatchEq            uint32
	fnMatchFrom          uint32
	fnMatchPattern       uint32
	fnCheckNumBounds     uint32
	fnMatchDomainPatAt   uint32
	fnMatchDomainPattern uint32
	fnPackWorld3D        uint32
	fnCountGroupProps    uint32
	fnComposeXform3D     uint32
	fnEmitGroupProps     uint32
	fnMeasureGlbProps    uint32
	fnMeasureGlbGroups   uint32
	fnEmitGlbGroups      uint32
	fnEmitGlbProps       uint32
	fnCamTrig            uint32
	fnMathAtan2          uint32
	fnMathExp            uint32
	fnMathLog            uint32
	fnMathPow            uint32
	fnMathNoise          uint32
	fnMathPNoise         uint32
	fnMathFbm            uint32
}

func newWasmRuntime(mod *wasmModule, allowHostCLI bool) *wasmRuntime {
	rt := &wasmRuntime{mod: mod}

	// Register host imports first (indices 0..6).
	rt.impLog = mod.addImportFunc("log", []byte{wasmI32, wasmI32}, nil)
	rt.impPanic = mod.addImportFunc("panic", []byte{wasmI32, wasmI32}, nil)
	rt.impOpenScreen = mod.addImportFunc("open_screen", []byte{wasmF64, wasmF64, wasmI32, wasmI32, wasmF64, wasmI32}, nil)
	rt.impClearScreen = mod.addImportFunc("clear_screen", []byte{wasmI32, wasmI32}, nil)
	rt.impDrawShape = mod.addImportFunc("draw_shape", []byte{wasmI32, wasmI32}, nil)
	rt.impBlitGrid = mod.addImportFunc("blit_grid", []byte{wasmI32, wasmI32, wasmI32}, nil)
	rt.impUploadTex = mod.addImportFunc("upload_texture", []byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.impUploadRGBA = mod.addImportFunc("upload_rgba", []byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.impUploadImgBytes = mod.addImportFunc("upload_image_bytes", []byte{wasmI32, wasmI32}, []byte{wasmI32})
	rt.impRenderWorld = mod.addImportFunc("render_world", []byte{wasmI32, wasmI32}, nil)
	rt.impExportGlb = mod.addImportFunc("export_glb", []byte{wasmI32, wasmI32, wasmI64}, []byte{wasmI32})
	rt.impExportPng = mod.addImportFunc("export_png", []byte{wasmI32, wasmI64, wasmI64}, []byte{wasmI32})
	rt.impPollEvent = mod.addImportFunc("poll_event", []byte{wasmI32}, []byte{wasmI32})
	rt.impPollKeys = mod.addImportFunc("poll_keys", []byte{wasmI32, wasmI32}, []byte{wasmI32})
	rt.impRandomInt = mod.addImportFunc("random_int", []byte{wasmI64, wasmI64}, []byte{wasmI64})
	rt.impPlayMelody = mod.addImportFunc("play_melody", []byte{wasmI32, wasmF64, wasmI32, wasmI32, wasmF64, wasmI32}, nil)
	rt.impStopMelody = mod.addImportFunc("stop_melody", nil, nil)
	rt.impF64ToText = mod.addImportFunc("f64_to_text", []byte{wasmF64, wasmI32, wasmI32}, []byte{wasmI32})
	if allowHostCLI {
		rt.impAsk = mod.addImportFunc("ask", []byte{wasmI32, wasmI32}, []byte{wasmI64})
		rt.impLoadFile = mod.addImportFunc("load_file", []byte{wasmI32, wasmI32, wasmI32, wasmI32}, []byte{wasmI64})
		rt.impSaveFile = mod.addImportFunc("save_file", []byte{wasmI32, wasmI32, wasmI64, wasmI32}, nil)
		rt.impSysArgs = mod.addImportFunc("sys_args", nil, []byte{wasmI32})
		rt.impSysEnv = mod.addImportFunc("sys_env", nil, []byte{wasmI32})
		rt.impSysRun = mod.addImportFunc("sys_run", []byte{wasmI32, wasmI32}, nil)
		rt.impSysRemove = mod.addImportFunc("sys_remove", []byte{wasmI32, wasmI32}, nil)
		rt.impSysStat = mod.addImportFunc("sys_stat", []byte{wasmI32, wasmI32, wasmI32}, nil)
		rt.impSysList = mod.addImportFunc("sys_list", []byte{wasmI32, wasmI32}, []byte{wasmI32})
		rt.impSysMkdir = mod.addImportFunc("sys_mkdir", []byte{wasmI32, wasmI32}, nil)
		rt.impSysMove = mod.addImportFunc("sys_move", []byte{wasmI32, wasmI32, wasmI32, wasmI32}, nil)
		rt.impSysCopy = mod.addImportFunc("sys_copy", []byte{wasmI32, wasmI32, wasmI32, wasmI32}, nil)
		rt.impSysAppend = mod.addImportFunc("sys_append", []byte{wasmI32, wasmI32, wasmI32, wasmI32}, nil)
		rt.impSysCwd = mod.addImportFunc("sys_cwd", nil, []byte{wasmI64})
		rt.impSysSleep = mod.addImportFunc("sys_sleep", []byte{wasmF64}, nil)
		rt.impSysExitCode = mod.addImportFunc("sys_exit_code", []byte{wasmF64}, nil)
		rt.impSysExitMsg = mod.addImportFunc("sys_exit_msg", []byte{wasmI32, wasmI32}, nil)
		rt.impSysNow = mod.addImportFunc("sys_now", nil, []byte{wasmI64})
		rt.impSysClock = mod.addImportFunc("sys_clock", nil, []byte{wasmF64})
		rt.impStepBegin = mod.addImportFunc("step_begin", []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, nil)
		rt.impStepEnd = mod.addImportFunc("step_end", nil, nil)
		rt.impStepFail = mod.addImportFunc("step_fail", []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, nil)
		rt.impGridProjDispatch = mod.addImportFunc("grid_proj_dispatch", []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, nil)
		rt.fnHeapPtr = mod.reserveFunc(nil, []byte{wasmI32})
	}

	// Globals (heapPtr initialized after static data is finalized).
	rt.heapPtrGlobal = mod.addGlobal(wasmI32, opI32Const)
	rt.frameMarkGlobal = mod.addGlobal(wasmI32, opI32Const)
	rt.gridFreeHeadGlobal = mod.addGlobal(wasmI32, opI32Const)

	// Reserve all runtime functions so they can call each other freely.
	rt.fnAlloc = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnMemcpy = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, nil)
	rt.fnStrEq = mod.reserveFunc([]byte{wasmI64, wasmI64}, []byte{wasmI32})
	rt.fnStrCmp = mod.reserveFunc([]byte{wasmI64, wasmI64}, []byte{wasmI32})
	rt.fnStrConcat = mod.reserveFunc([]byte{wasmI64, wasmI64}, []byte{wasmI64})
	rt.fnF64ToText = mod.reserveFunc([]byte{wasmF64}, []byte{wasmI64})
	rt.fnTextToF64 = mod.reserveFunc([]byte{wasmI64, wasmI32}, []byte{wasmF64})
	rt.fnStrContains = mod.reserveFunc([]byte{wasmI64, wasmI64}, []byte{wasmI32})
	rt.fnStrTrim = mod.reserveFunc([]byte{wasmI64}, []byte{wasmI64})
	rt.fnStrUpper = mod.reserveFunc([]byte{wasmI64}, []byte{wasmI64})
	rt.fnStrLower = mod.reserveFunc([]byte{wasmI64}, []byte{wasmI64})
	rt.fnUtf8RuneLen = mod.reserveFunc([]byte{wasmI64}, []byte{wasmI32})
	rt.fnUtf8ByteOffset = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnStrSlice = mod.reserveFunc([]byte{wasmI64, wasmF64, wasmF64}, []byte{wasmI64})
	rt.fnStrSplit = mod.reserveFunc([]byte{wasmI64, wasmI64}, []byte{wasmI32})
	rt.fnStrJoin = mod.reserveFunc([]byte{wasmI32, wasmI64}, []byte{wasmI64})
	rt.fnStrReplace = mod.reserveFunc([]byte{wasmI64, wasmI64, wasmI64}, []byte{wasmI64})
	rt.fnBytesValidUtf8 = mod.reserveFunc([]byte{wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnExtractBytes = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI64})
	rt.fnTextDetect = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI64})
	rt.fnResolveEncoding = mod.reserveFunc([]byte{wasmI64}, []byte{wasmI32})
	rt.fnAppendRune = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnDecodeUTF8 = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnDecodeUTF16 = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnDecodeSingleByte = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnTextDecodeRecover = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI32, wasmI64}, []byte{wasmI64})
	rt.fnIndexOfFrom = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnUtf8RuneStep = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnTextExtractLit = mod.reserveFunc([]byte{wasmI64, wasmI64}, []byte{wasmI32})
	rt.fnTextExtractPat = mod.reserveFunc([]byte{wasmI64, wasmI32}, []byte{wasmI32})
	rt.matchPrefixGlob = mod.addGlobal(wasmI32, opI32Const)
	rt.matchEndGlob = mod.addGlobal(wasmI32, opI32Const)
	rt.fnListNew = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnListPush = mod.reserveFunc([]byte{wasmI32, wasmI64}, []byte{wasmI32})
	rt.fnListGet = mod.reserveFunc([]byte{wasmI32, wasmF64}, []byte{wasmI64})
	rt.fnListSet = mod.reserveFunc([]byte{wasmI32, wasmF64, wasmI64}, []byte{wasmI32})
	rt.fnListLen = mod.reserveFunc([]byte{wasmI32}, []byte{wasmF64})
	rt.fnListRange = mod.reserveFunc([]byte{wasmF64, wasmF64}, []byte{wasmI32})
	rt.fnListSum = mod.reserveFunc([]byte{wasmI32}, []byte{wasmF64})
	rt.fnListAvg = mod.reserveFunc([]byte{wasmI32}, []byte{wasmF64})
	rt.fnListSlice = mod.reserveFunc([]byte{wasmI32, wasmF64, wasmF64}, []byte{wasmI32})
	rt.fnListSortNum = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnListSortText = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnListContainsNum = mod.reserveFunc([]byte{wasmI32, wasmF64}, []byte{wasmI32})
	rt.fnListContainsText = mod.reserveFunc([]byte{wasmI32, wasmI64}, []byte{wasmI32})
	rt.fnGridAlloc = mod.reserveFunc([]byte{wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnGridFree = mod.reserveFunc([]byte{wasmI32}, nil)
	rt.fnGridNew = mod.reserveFunc([]byte{wasmF64, wasmF64, wasmI64}, []byte{wasmI32})
	rt.fnGridGet = mod.reserveFunc([]byte{wasmI32, wasmF64, wasmF64}, []byte{wasmI64})
	rt.fnGridSet = mod.reserveFunc([]byte{wasmI32, wasmF64, wasmF64, wasmI64}, []byte{wasmI32})
	rt.fnGridSetInPlace = mod.reserveFunc([]byte{wasmI32, wasmF64, wasmF64, wasmI64}, []byte{wasmI32})
	rt.fnGridSize = mod.reserveFunc([]byte{wasmI32}, []byte{wasmF64})
	rt.fnGridSum = mod.reserveFunc([]byte{wasmI32}, []byte{wasmF64})
	rt.fnGridAvg = mod.reserveFunc([]byte{wasmI32}, []byte{wasmF64})
	rt.fnGridCountNum = mod.reserveFunc([]byte{wasmI32, wasmF64}, []byte{wasmF64})
	rt.fnGridCountText = mod.reserveFunc([]byte{wasmI32, wasmI64}, []byte{wasmF64})
	rt.fnGridContainsNum = mod.reserveFunc([]byte{wasmI32, wasmF64}, []byte{wasmI32})
	rt.fnGridContainsText = mod.reserveFunc([]byte{wasmI32, wasmI64}, []byte{wasmI32})
	rt.fnGridEqNum = mod.reserveFunc([]byte{wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnGridEqText = mod.reserveFunc([]byte{wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnGridEqRec = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnGridToList = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnUnionEq = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnMapNew = mod.reserveFunc(nil, []byte{wasmI32})
	rt.fnMapHash = mod.reserveFunc([]byte{wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnMapHtAlloc = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnMapHtRebuild = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnMapFindIdx = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnMapInsert = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnMapUpdate = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnMapUpsert = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnMapExclude = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnMapMerge = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnSetNew = mod.reserveFunc(nil, []byte{wasmI32})
	rt.fnSetFindIdx = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnSetInclude = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnSetExclude = mod.reserveFunc([]byte{wasmI32, wasmI64, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnSetMerge = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnSetEq = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnRecEq = mod.reserveFunc([]byte{wasmI64, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnParseStrictNum = mod.reserveFunc([]byte{wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnMatchCast = mod.reserveFunc([]byte{wasmI64, wasmI32, wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnMatchEq = mod.reserveFunc([]byte{wasmI64, wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnMatchFrom = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnMatchPattern = mod.reserveFunc([]byte{wasmI64, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnCheckNumBounds = mod.reserveFunc([]byte{wasmF64, wasmI32}, []byte{wasmI32})
	rt.fnMatchDomainPatAt = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, []byte{wasmI32})
	rt.fnMatchDomainPattern = mod.reserveFunc([]byte{wasmI64, wasmI32}, []byte{wasmI32})
	rt.fnPackWorld3D = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI64})
	rt.fnCountGroupProps = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnComposeXform3D = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, nil)
	rt.fnEmitGroupProps = mod.reserveFunc([]byte{wasmI32, wasmI32, wasmI32}, nil)
	rt.fnMeasureGlbProps = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnMeasureGlbGroups = mod.reserveFunc([]byte{wasmI32}, []byte{wasmI32})
	rt.fnEmitGlbGroups = mod.reserveFunc([]byte{wasmI32, wasmI32}, nil)
	rt.fnEmitGlbProps = mod.reserveFunc([]byte{wasmI32, wasmI32}, nil)
	rt.fnCamTrig = mod.reserveFunc([]byte{wasmF64, wasmI32}, []byte{wasmF64})
	rt.fnMathAtan2 = mod.reserveFunc([]byte{wasmF64, wasmF64}, []byte{wasmF64})
	rt.fnMathExp = mod.reserveFunc([]byte{wasmF64}, []byte{wasmF64})
	rt.fnMathLog = mod.reserveFunc([]byte{wasmF64}, []byte{wasmF64})
	rt.fnMathPow = mod.reserveFunc([]byte{wasmF64, wasmF64}, []byte{wasmF64})
	rt.fnMathNoise = mod.reserveFunc([]byte{wasmF64, wasmF64}, []byte{wasmF64})
	rt.fnMathPNoise = mod.reserveFunc([]byte{wasmF64, wasmF64, wasmF64, wasmF64}, []byte{wasmF64})
	rt.fnMathFbm = mod.reserveFunc([]byte{wasmF64, wasmF64, wasmF64, wasmF64, wasmF64}, []byte{wasmF64})

	// Export ease_alloc, ease_list_new, and memory
	mod.addExport("memory", wasmKindMem, 0)
	mod.addExport("ease_alloc", wasmKindFunc, rt.fnAlloc)
	mod.addExport("ease_list_new", wasmKindFunc, rt.fnListNew)
	if allowHostCLI {
		mod.addExport("ease_heap_ptr", wasmKindFunc, rt.fnHeapPtr)
	}

	return rt
}

func emitPackText(c *wasmCodeBuf, ptrLocal, lenLocal uint32) {
	c.localGet(ptrLocal)
	c.op(opI64ExtendI32U)
	c.i64Const(32)
	c.op(opI64Shl)
	c.localGet(lenLocal)
	c.op(opI64ExtendI32U)
	c.op(opI64Or)
}

func emitUnpackPtr(c *wasmCodeBuf) {
	c.i64Const(32)
	c.op(opI64ShrU)
	c.op(opI32WrapI64)
}

func emitUnpackLen(c *wasmCodeBuf) {
	c.op(opI32WrapI64)
}

func (rt *wasmRuntime) emitPanicConst(c *wasmCodeBuf, msg string) {
	packed := rt.mod.internString(msg)
	c.i32Const(int32(packed >> 32))
	c.i32Const(int32(uint32(packed)))
	c.call(rt.impPanic)
	c.op(opUnreachable)
}

func (rt *wasmRuntime) emitAllBodies() {
	rt.emitAlloc()
	if rt.fnHeapPtr != 0 {
		var hc wasmCodeBuf
		hc.globalGet(rt.heapPtrGlobal)
		rt.mod.setFuncBody(rt.fnHeapPtr, nil, hc.b)
	}
	rt.emitMemcpy()
	rt.emitStrEq()
	rt.emitStrCmp()
	rt.emitStrConcat()
	rt.emitF64ToText()
	rt.emitTextToF64()
	rt.emitStrContains()
	rt.emitStrTrim()
	rt.emitStrCase(true, rt.fnStrUpper)
	rt.emitStrCase(false, rt.fnStrLower)
	rt.emitUtf8RuneLen()
	rt.emitUtf8ByteOffset()
	rt.emitStrSlice()
	rt.emitStrSplit()
	rt.emitStrJoin()
	rt.emitStrReplace()
	rt.emitBytesValidUtf8()
	rt.emitExtractBytes()
	rt.emitTextDetect()
	rt.emitResolveEncoding()
	rt.emitAppendRune()
	rt.emitDecodeUTF8()
	rt.emitDecodeUTF16()
	rt.emitDecodeSingleByte()
	rt.emitTextDecodeRecover()
	rt.emitIndexOfFrom()
	rt.emitUtf8RuneStep()
	rt.emitTextExtractLit()
	rt.emitTextExtractPat()
	rt.emitListNew()
	rt.emitListPush()
	rt.emitListGet()
	rt.emitListSet()
	rt.emitListLen()
	rt.emitListRange()
	rt.emitContainerSumAvg(rt.fnListSum, false, false)
	rt.emitContainerSumAvg(rt.fnListAvg, false, true)
	rt.emitListSlice()
	rt.emitListSort(true, rt.fnListSortNum)
	rt.emitListSort(false, rt.fnListSortText)
	rt.emitLinearContains(rt.fnListContainsNum, false, false)
	rt.emitLinearContains(rt.fnListContainsText, false, true)
	rt.emitGridAlloc()
	rt.emitGridFree()
	rt.emitGridNew()
	rt.emitGridGet()
	rt.emitGridSet()
	rt.emitGridSetInPlace()
	rt.emitGridSize()
	rt.emitContainerSumAvg(rt.fnGridSum, true, false)
	rt.emitContainerSumAvg(rt.fnGridAvg, true, true)
	rt.emitGridCount(rt.fnGridCountNum, false)
	rt.emitGridCount(rt.fnGridCountText, true)
	rt.emitLinearContains(rt.fnGridContainsNum, true, false)
	rt.emitLinearContains(rt.fnGridContainsText, true, true)
	rt.emitGridEq(rt.fnGridEqNum, 0)
	rt.emitGridEq(rt.fnGridEqText, 1)
	rt.emitGridEq(rt.fnGridEqRec, 2)
	rt.emitGridToList()
	rt.emitUnionEq()
	rt.emitMapOps()
	rt.emitSetOps()
	rt.emitMatchOps()
	rt.emitCamTrig()
	rt.emitMathAtan2()
	rt.emitMathExp()
	rt.emitMathLog()
	rt.emitMathPow()
	rt.emitMathNoise()
	rt.emitMathPNoise()
	rt.emitMathFbm()
}

func (rt *wasmRuntime) emitAlloc() {
	// param 0: size (i32) -> i32
	// locals: 1: aligned, 2: ptr, 3: newEnd, 4: curBytes, 5: pagesNeeded
	var c wasmCodeBuf
	c.localGet(0)
	c.i32Const(7)
	c.op(opI32Add)
	c.i32Const(-8)
	c.op(opI32And)
	c.localTee(1)
	c.i32Const(8)
	c.op(opI32LtS)
	c.ifOp(wasmBlockVoid)
	c.i32Const(8)
	c.localSet(1)
	c.op(opEnd)

	c.globalGet(rt.heapPtrGlobal)
	c.localTee(2)
	c.localGet(1)
	c.op(opI32Add)
	c.localTee(3)

	c.op(opMemorySize, 0)
	c.i32Const(16)
	c.op(opI32Shl)
	c.localTee(4)
	c.op(opI32GtU)
	c.ifOp(wasmBlockVoid)
	// pagesNeeded = ((newEnd - curBytes) + 65535) >> 16
	c.localGet(3)
	c.localGet(4)
	c.op(opI32Sub)
	c.i32Const(65535)
	c.op(opI32Add)
	c.i32Const(16)
	c.op(opI32ShrU)
	c.localSet(5)

	// Grow geometrically (try adding curPages) to avoid O(N) memory.grow calls in V8/wazero.
	// If doubling fails (e.g. hits host max pages), fall back to the exact pagesNeeded.
	c.localGet(4)
	c.i32Const(16)
	c.op(opI32ShrU)
	c.localGet(5)
	c.op(opI32GtU)
	c.ifOp(wasmBlockVoid)
	c.localGet(4)
	c.i32Const(16)
	c.op(opI32ShrU)
	c.op(opMemoryGrow, 0)
	c.i32Const(-1)
	c.op(opI32Ne)
	c.ifOp(wasmBlockVoid)
	c.i32Const(0)
	c.localSet(5)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(5)
	c.i32Const(0)
	c.op(opI32GtU)
	c.ifOp(wasmBlockVoid)
	c.localGet(5)
	c.op(opMemoryGrow, 0)
	c.i32Const(-1)
	c.op(opI32Eq)
	c.ifOp(wasmBlockVoid)
	rt.emitPanicConst(&c, "Out of WASM linear memory")
	c.op(opEnd)
	c.op(opEnd)
	c.op(opEnd)

	c.localGet(3)
	c.globalSet(rt.heapPtrGlobal)
	c.localGet(2)
	rt.mod.setFuncBody(rt.fnAlloc, []byte{wasmI32, wasmI32, wasmI32, wasmI32, wasmI32}, c.b)
}

func (rt *wasmRuntime) emitMemcpy() {
	// params: 0=dst, 1=src, 2=len
	// Uses WASM bulk-memory memory.copy (0xFC 0x0A 0x00 0x00), which handles
	// overlapping ranges safely and lowers to native memmove in V8 and wazero.
	var c wasmCodeBuf
	c.localGet(0)
	c.localGet(1)
	c.localGet(2)
	c.b = append(c.b, 0xFC, 0x0A, 0x00, 0x00)
	rt.mod.setFuncBody(rt.fnMemcpy, nil, c.b)
}
