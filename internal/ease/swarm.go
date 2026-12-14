package ease

import (
	"bytes"
	"fmt"
	"io"
	"runtime"
	"sync"
	"sync/atomic"
)

func maxSwarmWorkers() int {
	return max(4, min(64, runtime.NumCPU()*2))
}

func freezeValueForParallel(v Value, seen map[any]bool) {
	switch val := v.(type) {
	case *SequenceValue:
		if val == nil || seen[val] {
			return
		}
		seen[val] = true
		val.ForEach(func(_ int, el Value) bool {
			freezeValueForParallel(el, seen)
			return true
		})
	case *RecordValue:
		if val == nil || seen[val] {
			return
		}
		seen[val] = true
		for _, fv := range val.Fields {
			freezeValueForParallel(fv, seen)
		}
	case *RawMapValue:
		if val == nil || seen[val] {
			return
		}
		seen[val] = true
		for _, fv := range val.Fields {
			freezeValueForParallel(fv, seen)
		}
	case *MapValue:
		if val == nil || seen[val] {
			return
		}
		seen[val] = true
		val.ForEachSorted(func(k, fv Value) bool {
			freezeValueForParallel(k, seen)
			freezeValueForParallel(fv, seen)
			return true
		})
	case *GridValue:
		if val == nil || seen[val] {
			return
		}
		seen[val] = true
		val.Cells.ForEach(func(_ int, el Value) bool {
			freezeValueForParallel(el, seen)
			return true
		})
	case *GridCellValue:
		if val != nil {
			freezeValueForParallel(val.Val, seen)
		}
	case *ModuleValue:
		if val == nil || seen[val] || val.Env == nil {
			return
		}
		seen[val] = true
		freezeEnvForParallel(val.Env, seen)
	}
}

func freezeEnvForParallel(env *Env, seen map[any]bool) {
	for cur := env; cur != nil; cur = cur.parent {
		cur.mu.RLock()
		vals := make([]Value, 0, len(cur.vars))
		for _, b := range cur.vars {
			vals = append(vals, b.val)
		}
		cur.mu.RUnlock()
		for _, v := range vals {
			freezeValueForParallel(v, seen)
		}
	}
}

func (ev *Evaluator) forkWorker(outBuf io.Writer) *Evaluator {
	w := &Evaluator{
		source:         ev.source,
		out:            outBuf,
		trace:          ev.trace,
		ioMu:           ev.ioMu,
		rt:             ev.rt,
		isChild:        true,
		inReader:       nil,
		modules:        make(map[string]*Evaluator, len(ev.modules)),
		global:         ev.global,
		callDepth:      0,
		inSwarmWorker:  true,
		headlessScreen: ev.headlessScreen,
		headlessNet:    ev.headlessNet,
		headlessAudio:  ev.headlessAudio,
		httpClient:     ev.httpClient,
		programArgs:    ev.programArgs,
		programEnv:     ev.programEnv,
		policy:         ev.policy,
		startMono:      ev.startMono,
		nowFunc:        ev.nowFunc,
		clockFunc:      ev.clockFunc,
	}
	for alias, modEv := range ev.modules {
		w.modules[alias] = modEv.forkWorker(outBuf)
	}
	return w
}

func (ev *Evaluator) evalSwarmLoop(e *SwarmLoopExpr, env *Env) (Value, error) {
	iterVal, err := ev.EvalExpr(e.Iterable, env)
	if err != nil {
		return nil, err
	}
	if err := ev.checkNotConditionValue(iterVal, e.Line, e.Col); err != nil {
		return nil, err
	}
	var iterItems []Value
	var isSeq bool
	var isUnordered bool
	var isGrid bool
	var gridW, gridH int
	switch c := iterVal.(type) {
	case *SequenceValue:
		isSeq = true
		iterItems = c.ToSlice()
	case *SetValue:
		isUnordered = true
		iterItems = c.ToSortedSlice()
	case *BagValue:
		isUnordered = true
		iterItems = c.ToSortedSlice()
	case *MapValue:
		isUnordered = true
		entries := c.ToSortedEntries()
		iterItems = make([]Value, len(entries))
		for i, ent := range entries {
			iterItems[i] = &MapEntryValue{Key: ent.Key, Val: ent.Value}
		}
	case *GridValue:
		isGrid = true
		gridW, gridH = c.Width, c.Height
		iterItems = make([]Value, 0, c.Len())
		c.ForEachRowMajor(func(x, y int, v Value) bool {
			iterItems = append(iterItems, &GridCellValue{X: float64(x), Y: float64(y), Val: v})
			return true
		})
	default:
		return nil, newError(
			"RuntimeError",
			e.Line,
			e.Col,
			ev.source,
			fmt.Sprintf("'swarm for each in' requires a sequence, set, bag, map, or range, got %s", TypeName(iterVal)),
			"Iterate over a container like 'swarm for each in xs ... end' or a range like 'swarm for each in range 1 5 ... end'.",
		)
	}

	n := len(iterItems)
	if n == 0 {
		if isUnordered {
			return NewBag(""), nil
		}
		return NewSequence(""), nil
	}

	// Freeze outer/shared values before launching workers.
	seen := make(map[any]bool)
	freezeValueForParallel(iterVal, seen)
	freezeEnvForParallel(env, seen)

	results := make([]Value, n)
	outs := make([]bytes.Buffer, n)

	runItem := func(idx int) (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = newError(
					"RuntimeError",
					e.Line,
					e.Col,
					ev.source,
					fmt.Sprintf("swarm worker panic: %v", r),
					"",
				)
			}
		}()
		worker := ev.forkWorker(&outs[idx])
		workerEnv := NewWorkerEnv(env, nil)
		workerEnv.Define("it", iterItems[idx], false)
		if isSeq {
			workerEnv.SetLoopIndex(float64(idx + 1))
		}

		val, execErr := worker.EvalExpr(e.Body, workerEnv)
		if execErr != nil {
			return execErr
		}
		if err := worker.checkNotConditionValue(val, e.Line, e.Col); err != nil {
			return err
		}
		results[idx] = val
		return nil
	}

	if n == 1 {
		if err := runItem(0); err != nil {
			return nil, err
		}
	} else if err := ev.runSwarmWorkerPool(n, e.Line, e.Col, runItem); err != nil {
		return nil, err
	}

	for i := range n {
		if outs[i].Len() > 0 {
			ev.writeOutString(outs[i].String())
		}
	}

	firstType := structuredTypeName(results[0])
	for i := 1; i < n; i++ {
		gotType := structuredTypeName(results[i])
		if gotType != firstType {
			return nil, newError(
				"TypeError",
				e.Line,
				e.Col,
				ev.source,
				fmt.Sprintf("Mixed result types in 'swarm loop': expected %s, got %s", firstType, gotType),
				"All iterations of 'swarm loop' must return the same type.",
			)
		}
	}
	elemType := firstType
	if elemType == "none" {
		elemType = ""
	}
	if isGrid {
		return &GridValue{ElemType: elemType, Width: gridW, Height: gridH, Cells: NewSequence(elemType, results...)}, nil
	}
	if isUnordered {
		return NewBag(elemType, results...), nil
	}
	return NewSequence(elemType, results...), nil
}

func recordSwarmItemError(firstErrIdx *atomic.Int64, idx int) {
	for {
		cur := firstErrIdx.Load()
		if cur >= 0 && cur <= int64(idx) {
			return
		}
		if firstErrIdx.CompareAndSwap(cur, int64(idx)) {
			return
		}
	}
}

func (ev *Evaluator) runSwarmWorkerPool(n, line, col int, runItem func(int) error) error {
	errs := make([]error, n)
	workers := min(n, maxSwarmWorkers())
	var nextIdx atomic.Int64
	var firstErrIdx atomic.Int64
	firstErrIdx.Store(-1)

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			var activeIdx int64 = -1
			defer func() {
				if r := recover(); r != nil && activeIdx >= 0 && int(activeIdx) < n {
					errs[activeIdx] = newError("RuntimeError", line, col, ev.source, fmt.Sprintf("swarm worker panic: %v", r), "")
					recordSwarmItemError(&firstErrIdx, int(activeIdx))
				}
			}()
			for {
				idx := int(nextIdx.Add(1) - 1)
				if idx >= n {
					return
				}
				if errIdx := firstErrIdx.Load(); errIdx >= 0 && int64(idx) > errIdx {
					return
				}
				activeIdx = int64(idx)
				if runErr := runItem(idx); runErr != nil {
					errs[idx] = runErr
					recordSwarmItemError(&firstErrIdx, idx)
					return
				}
				activeIdx = -1
			}
		}()
	}
	wg.Wait()

	for i := range n {
		if errs[i] != nil {
			return errs[i]
		}
	}
	return nil
}
