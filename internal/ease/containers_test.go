package ease

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
)

func TestSequenceValueBasicAndPersistence(t *testing.T) {
	s0 := NewSequence("number")
	if s0.Len() != 0 {
		t.Fatalf("expected len 0, got %d", s0.Len())
	}

	// Build sequence crossing multiple 32-way trie levels (> 1024 + 32 = 1056 elements).
	const N = 2500
	s := s0
	for i := range N {
		s = s.Append(float64(i))
	}
	if s.Len() != N {
		t.Fatalf("expected len %d, got %d", N, s.Len())
	}
	if s0.Len() != 0 {
		t.Fatalf("original empty sequence mutated: len=%d", s0.Len())
	}

	// Verify At across all trie depths and tail.
	for i := range N {
		if got := s.At(i); got != float64(i) {
			t.Fatalf("At(%d) = %v, want %v", i, got, float64(i))
		}
	}

	// Structural sharing & immutability on Set (root, inner, leaf, and tail).
	sMod := s.Set(0, float64(-1)).Set(31, float64(-31)).Set(32, float64(-32)).Set(1024, float64(-1024)).Set(N-1, float64(-999))
	if s.At(0) != float64(0) || s.At(31) != float64(31) || s.At(32) != float64(32) || s.At(1024) != float64(1024) || s.At(N-1) != float64(N-1) {
		t.Fatalf("Set mutated original SequenceValue")
	}
	if sMod.At(0) != float64(-1) || sMod.At(31) != float64(-31) || sMod.At(32) != float64(-32) || sMod.At(1024) != float64(-1024) || sMod.At(N-1) != float64(-999) {
		t.Fatalf("Set did not update target indices properly")
	}

	// ForEach order check.
	seen := 0
	s.ForEach(func(idx int, v Value) bool {
		if idx != seen || v != float64(seen) {
			t.Fatalf("ForEach mismatch at %d: idx=%d v=%v", seen, idx, v)
		}
		seen++
		return true
	})
	if seen != N {
		t.Fatalf("ForEach visited %d elements, want %d", seen, N)
	}
}

func TestSequenceValueBranchingAndConcurrency(t *testing.T) {
	// Forking two sequences from the same base must never alias tail backing arrays.
	base := NewSequence("number", float64(1), float64(2), float64(3))
	a := base.Append(float64(10))
	b := base.Append(float64(20))
	if a.At(3) != float64(10) || b.At(3) != float64(20) || base.Len() != 3 {
		t.Fatalf("tail aliasing detected: a=%v b=%v baseLen=%d", a.At(3), b.At(3), base.Len())
	}

	// Concurrent lock-free reads & derived writes under -race.
	var wg sync.WaitGroup
	shared := NewSequence("number")
	for i := range 1200 {
		shared = shared.Append(float64(i))
	}
	for w := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			local := shared.Set(worker*10, float64(-worker-1)).Append(float64(9999 + worker))
			if local.At(worker*10) != float64(-worker-1) {
				t.Errorf("worker %d: unexpected modified value", worker)
			}
			if shared.At(worker*10) != float64(worker*10) {
				t.Errorf("worker %d: shared sequence mutated", worker)
			}
		}(w)
	}
	wg.Wait()
}

func TestSequenceValueConcatAndSlice(t *testing.T) {
	a := NewSequence("number", float64(1), float64(2), float64(3))
	b := NewSequence("number", float64(4), float64(5))
	c := a.Concat(b, "number")
	if c.Len() != 5 {
		t.Fatalf("Concat len = %d, want 5", c.Len())
	}
	for i := range 5 {
		if c.At(i) != float64(i+1) {
			t.Fatalf("Concat At(%d) = %v, want %v", i, c.At(i), float64(i+1))
		}
	}
	sl := c.Slice(1, 4)
	if sl.Len() != 3 || sl.At(0) != float64(2) || sl.At(2) != float64(4) {
		t.Fatalf("Slice(1,4) mismatch: %v", sl.ToSlice())
	}
}

func TestMilestone1SequenceForEachLookupsWithAndConcat(t *testing.T) {
	src := `
def task
    sequence = 1
    title    = ""
end

to double_all xs returns sequence of number
    out = loop over xs -> it * 2
    -> out
end

to count_to_three returns number
    n = 0
    loop
        n = n + 1
        if n is 3 -> stop
    end
    -> n
end

test "Milestone 1 end-to-end semantics"
    # 1. sequence literals, field named sequence, is sequence
    t1 = task with sequence = 7, title = "ship"
    expect t1.sequence is 7
    nums = sequence 10, 20, 30
    expect nums is sequence
    expect 42 is not sequence

    # 2. first / last / at ... in ... [or ...] on sequence and text
    expect first nums is 10
    expect last nums is 30
    expect get nums 2 is 20
    idx = 1
    expect get nums (idx + 1) is 20
    expect get nums 99 or -1 is -1
    expect get nums 99 or -1 + 10 is 9
    empty = sequence of number
    expect first empty or 0 is 0
    expect last empty or -5 is -5

    expect first "äöü" is "ä"
    expect last "äöü" is "ü"
    expect get "äöü" 2 is "ö"
    expect get "äöü" 9 or "?" is "?"
    expect first "" or "empty" is "empty"

    # 3. immutable positional update (literal, var, computed expr, chained)
    u1 = update nums 2 99
    expect u1 is sequence 10, 99, 30
    expect nums is sequence 10, 20, 30
    u2 = update (update nums idx 11) (idx + 2) 33
    expect u2 is sequence 11, 20, 33
    u3 = update (update nums 1 100) 3 300
    expect u3 is sequence 100, 20, 300

    # 4. append (single item, including nested sequences) vs concat (two sequences)
    expect concat (sequence 1, 2) (sequence 3, 4) is sequence 1, 2, 3, 4
    expect append (sequence 1, 2) 3 is sequence 1, 2, 3
    matrix = sequence (sequence 1, 2)
    matrix = append matrix (sequence 3, 4)
    expect size matrix is 2
    expect get (get matrix 2) 2 is 4

    # 5. loop over (block + projection) and swarm over
    expect double_all nums is sequence 20, 40, 60
    sum_acc = 0
    loop over nums
        sum_acc = sum_acc + it * it.index
    end
    expect sum_acc is 140
    par = swarm over nums -> it + 1
    expect par is sequence 11, 21, 31

    # 6. pure infinite loop ... end with -> stop
    expect count_to_three is 3
end
`
	rep, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if rep.Failed != 0 || rep.Passed == 0 {
		t.Fatalf("expected all Milestone 1 assertions to pass, got passed=%d failed=%d:\n%+v", rep.Passed, rep.Failed, rep.Results)
	}
}

func TestHAMTSetAndBagBasicsHashDeltaAndCollisions(t *testing.T) {
	// 1. Set deduplication, Include/Exclude, Merge, O(1) equality
	s0 := NewSet("text", "go", "ease", "go")
	if s0.Len() != 2 || !s0.Contains("go") || !s0.Contains("ease") {
		t.Fatalf("unexpected set state: len=%d", s0.Len())
	}
	s1 := s0.Include("go")
	if s1 != s0 {
		t.Fatalf("idempotent Include should return same SetValue pointer")
	}
	s2, ok := s0.Exclude("ease")
	if !ok || s2.Len() != 1 || s0.Len() != 2 {
		t.Fatalf("Exclude mutated original or failed: ok=%v s2.Len=%d s0.Len=%d", ok, s2.Len(), s0.Len())
	}
	if _, missOK := s0.Exclude("missing"); missOK {
		t.Fatalf("Exclude on missing element should return ok=false")
	}
	sA := NewSet("text", "a", "b")
	sB := NewSet("text", "b", "a")
	if !ValuesEqual(sA, sB) || sA.hashSum != sB.hashSum {
		t.Fatalf("order-independent set equality/hashSum failed: %x vs %x", sA.hashSum, sB.hashSum)
	}

	// 2. Bag multiplicity, hashSum delta invariance, Merge
	b1 := NewBag("text", "a", "a", "b")
	b2 := NewBag("text", "a", "a", "a", "b")
	b2Dec, ok := b2.Exclude("a")
	if !ok || !ValuesEqual(b1, b2Dec) || b1.hashSum != b2Dec.hashSum {
		t.Fatalf("bag hashSum delta invariance failed: b1=%x b2Dec=%x", b1.hashSum, b2Dec.hashSum)
	}
	bMerged := NewBag("text", "a").Merge(NewBag("text", "a", "b"), "text")
	if !ValuesEqual(b1, bMerged) || b1.hashSum != bMerged.hashSum {
		t.Fatalf("bag Merge hashSum invariance failed: b1=%x bMerged=%x", b1.hashSum, bMerged.hashSum)
	}
	if bMerged.CountOf("a") != 2 || bMerged.CountOf("b") != 1 || bMerged.CountOf("z") != 0 {
		t.Fatalf("unexpected bag counts: a=%d b=%d z=%d", bMerged.CountOf("a"), bMerged.CountOf("b"), bMerged.CountOf("z"))
	}

	// 3. Normalized -0.0 == +0.0 hashing & equality
	negZero := math.Copysign(0, -1)
	sn := NewSet("number", negZero).Include(0.0)
	if sn.Len() != 1 || HashValue(negZero) != HashValue(0.0) {
		t.Fatalf("-0.0 and +0.0 must hash and deduplicate identically")
	}

	// 4. Forced 64-bit hash collision node handling (hamtMaxShift)
	var colRoot *hamtNode
	colRoot, _, _ = hamtAssoc(colRoot, 0, 0xdeadbeefcafebabe, "k1", 1, bagWeightFn)
	colRoot, _, _ = hamtAssoc(colRoot, 0, 0xdeadbeefcafebabe, "k2", 2, bagWeightFn)
	colRoot, _, _ = hamtAssoc(colRoot, 0, 0xdeadbeefcafebabe, "k3", 3, bagWeightFn)
	if v, ok := hamtGet(colRoot, 0, 0xdeadbeefcafebabe, "k2"); !ok || v.(int) != 2 {
		t.Fatalf("collision node lookup failed: ok=%v v=%v", ok, v)
	}
	colRoot2, ov, rem := hamtDissoc(colRoot, 0, 0xdeadbeefcafebabe, "k2", bagWeightFn)
	if !rem || ov.(int) != 2 || colRoot2.weight != 4 {
		t.Fatalf("collision node dissoc failed: rem=%v ov=%v w=%d", rem, ov, colRoot2.weight)
	}
	if _, ok := hamtGet(colRoot2, 0, 0xdeadbeefcafebabe, "k2"); ok {
		t.Fatalf("removed key still present in collision node")
	}
	if v, ok := hamtGet(colRoot, 0, 0xdeadbeefcafebabe, "k2"); !ok || v.(int) != 2 {
		t.Fatalf("original collision node was mutated")
	}
}

func TestHAMT100kStructuralSharingAllocsAndRace(t *testing.T) {
	const N = 100_000
	s := NewSet("number")
	b := NewBag("number")
	for i := range N {
		v := float64(i)
		s = s.Include(v)
		b = b.Include(v)
	}
	if s.Len() != N || b.Len() != N {
		t.Fatalf("unexpected 100k sizes: set=%d bag=%d", s.Len(), b.Len())
	}

	// Verify O(log32 n) structural sharing (< 20 allocations per Include / Exclude).
	probeInc := float64(N + 42)
	probeExc := float64(N / 2)

	allocSetInc := testing.AllocsPerRun(20, func() {
		s2 := s.Include(probeInc)
		if s2.Len() != N+1 {
			t.Fatal("bad len")
		}
	})
	allocSetExc := testing.AllocsPerRun(20, func() {
		s2, ok := s.Exclude(probeExc)
		if !ok || s2.Len() != N-1 {
			t.Fatal("bad exclude")
		}
	})
	allocBagInc := testing.AllocsPerRun(20, func() {
		b2 := b.Include(probeExc)
		if b2.Len() != N+1 {
			t.Fatal("bad len")
		}
	})
	allocBagExc := testing.AllocsPerRun(20, func() {
		b2, ok := b.Exclude(probeExc)
		if !ok || b2.Len() != N-1 {
			t.Fatal("bad exclude")
		}
	})
	allocPick := testing.AllocsPerRun(50, func() {
		_ = s.Pick(N / 3)
		_ = b.Pick(N / 2)
	})

	if allocSetInc >= 20 || allocSetExc >= 20 || allocBagInc >= 20 || allocBagExc >= 20 {
		t.Fatalf("expected < 20 allocs (structural sharing), got setInc=%.1f setExc=%.1f bagInc=%.1f bagExc=%.1f",
			allocSetInc, allocSetExc, allocBagInc, allocBagExc)
	}
	if allocPick != 0 {
		t.Fatalf("expected 0 allocs for O(log32 n) Pick, got %.1f", allocPick)
	}

	// Concurrent lock-free reads & derived updates under -race.
	var wg sync.WaitGroup
	for w := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := float64(id * 1000)
			sMod, ok := s.Exclude(key)
			if !ok || sMod.Contains(key) || !s.Contains(key) {
				t.Errorf("worker %d: set isolation failed", id)
			}
			bMod := b.Include(float64(N + id)).Include(key)
			if bMod.CountOf(key) != 2 || b.CountOf(key) != 1 {
				t.Errorf("worker %d: bag isolation failed", id)
			}
			if got := fmt.Sprintf("%v", sMod.Pick(id)); got == "" {
				t.Errorf("worker %d: empty pick", id)
			}
		}(w)
	}
	wg.Wait()
}

func TestPersistentMapHAMT(t *testing.T) {
	m0 := NewMap("text", "number")
	m1, ok := m0.Insert("ada", float64(10))
	if !ok || m1.Len() != 1 || m0.Len() != 0 {
		t.Fatalf("expected persistent insert")
	}
	if _, dupOK := m1.Insert("ada", float64(20)); dupOK {
		t.Fatalf("expected duplicate insert to fail")
	}
	m2, ok := m1.Insert("bob", float64(25))
	if !ok || m2.Len() != 2 {
		t.Fatalf("expected second insert")
	}
	m3, ok := m2.Update("ada", float64(15))
	if !ok {
		t.Fatalf("expected update on existing key")
	}
	if v, _ := m2.Get("ada"); v != float64(10) {
		t.Fatalf("expected m2 immutable, got %v", v)
	}
	if v, _ := m3.Get("ada"); v != float64(15) {
		t.Fatalf("expected m3 updated to 15, got %v", v)
	}
	if _, missOK := m3.Update("missing", float64(1)); missOK {
		t.Fatalf("expected update on missing key to fail")
	}
	m4, ok := m3.Exclude("bob")
	if !ok || m4.Len() != 1 || m4.Contains("bob") {
		t.Fatalf("expected exclude to remove bob")
	}
	if _, missOK := m4.Exclude("bob"); missOK {
		t.Fatalf("expected exclude on missing key to fail")
	}

	// O(1) structural equality & HashValue regardless of insertion order
	a1, _ := NewMap("text", "number").Insert("x", float64(1))
	a2, _ := a1.Insert("y", float64(2))
	b1, _ := NewMap("text", "number").Insert("y", float64(2))
	b2, _ := b1.Insert("x", float64(1))
	if !a2.Equals(b2) || HashValue(a2) != HashValue(b2) {
		t.Fatalf("expected order-independent Equals and HashValue")
	}

	// Disjoint merge vs collision
	c1, _ := NewMap("text", "number").Insert("z", float64(3))
	merged, _, ok := a2.Merge(c1)
	if !ok || merged.Len() != 3 {
		t.Fatalf("expected disjoint merge")
	}
	if _, colKey, ok := a2.Merge(b2); ok || colKey == nil {
		t.Fatalf("expected merge collision")
	}

	// Keys & Values
	ks := a2.Keys()
	vs := a2.Values()
	if ks.Len() != 2 || !ks.Contains("x") || !ks.Contains("y") {
		t.Fatalf("unexpected keys set: %v", ks)
	}
	if vs.Len() != 2 || vs.CountOf(float64(1)) != 1 || vs.CountOf(float64(2)) != 1 {
		t.Fatalf("unexpected values bag: %v", vs)
	}
}

func TestGridValueRuntimeStructure(t *testing.T) {
	if _, err := NewGridFill("number", 0, 3, 0.0); err == nil {
		t.Fatal("expected error for width 0")
	}
	if _, err := NewGridFill("number", 3, 0, 0.0); err == nil {
		t.Fatal("expected error for height 0")
	}
	if _, err := NewGridFill("number", maxGridCells, 2, 0.0); err == nil {
		t.Fatal("expected overflow-safe size error")
	}

	g, err := NewGridFill("number", 4, 3, 0.0)
	if err != nil {
		t.Fatal(err)
	}
	if g.Len() != 12 || g.Width != 4 || g.Height != 3 {
		t.Fatalf("unexpected dims: %+v", g)
	}
	g2, ok := g.Set(2, 3, 7.0)
	if !ok {
		t.Fatal("Set in bounds failed")
	}
	if v, _ := g.At(2, 3); v != 0.0 {
		t.Fatalf("original grid was mutated: %v", v)
	}
	if v, _ := g2.At(2, 3); v != 7.0 {
		t.Fatalf("expected 7 at (2,3), got %v", v)
	}
	if idx := g2.index(2, 3); idx != 9 {
		t.Fatalf("expected row-major index 9, got %d", idx)
	}
	if _, ok := g2.At(5, 1); ok {
		t.Fatal("x out of bounds should fail")
	}
	if _, ok := g2.Set(1, 4, 1.0); ok {
		t.Fatal("y out of bounds should fail")
	}
	if g2.CountOf(0.0) != 11 || !g2.Contains(7.0) || g2.Contains(8.0) {
		t.Fatal("CountOf/Contains mismatch")
	}

	// Equality, hash, compare
	g3, _ := g.Set(2, 3, 7.0)
	if !g2.Equals(g3) || HashValue(g2) != HashValue(g3) || CompareValues(g2, g3) != 0 {
		t.Fatal("structurally equal grids must be equal, hash-equal and compare 0")
	}
	if g.Equals(g2) || CompareValues(g, g2) >= 0 {
		t.Fatal("different grids must differ")
	}
	other, _ := NewGridFill("number", 3, 4, 0.0)
	if g.Equals(other) {
		t.Fatal("grids with different dimensions must differ")
	}

	// Row-major iteration order
	var order []string
	small, _ := NewGridFromRows("number", [][]Value{{1.0, 2.0}, {3.0, 4.0}})
	small.ForEachRowMajor(func(x, y int, v Value) bool {
		order = append(order, fmt.Sprintf("%d,%d=%v", x, y, v))
		return true
	})
	if strings.Join(order, " ") != "1,1=1 2,1=2 1,2=3 2,2=4" {
		t.Fatalf("unexpected iteration order: %v", order)
	}
	if _, err := NewGridFromRows("number", [][]Value{{1.0, 2.0}, {3.0}}); err == nil {
		t.Fatal("expected ragged-row error")
	}
	if _, err := NewGridFromRows("number", nil); err == nil {
		t.Fatal("expected empty-grid error")
	}

	// ToBag / ToSet
	dup, _ := NewGridFromRows("number", [][]Value{{1.0, 1.0}, {2.0, 1.0}})
	if b := dup.ToBag(); b.CountOf(1.0) != 3 || b.Len() != 4 {
		t.Fatalf("unexpected bag: %v", FormatValue(b))
	}
	if s := dup.ToSet(); s.Len() != 2 || !s.Contains(2.0) {
		t.Fatalf("unexpected set: %v", FormatValue(s))
	}

	// Cells
	c1 := &GridCellValue{X: 1, Y: 2, Val: "a"}
	c2 := &GridCellValue{X: 1, Y: 2, Val: "a"}
	if !ValuesEqual(c1, c2) || HashValue(c1) != HashValue(c2) || CompareValues(c1, c2) != 0 {
		t.Fatal("equal cells must be equal")
	}
	if TypeName(g) != "grid" || TypeName(c1) != "grid_cell" || !matchesEaseType(g, "grid") {
		t.Fatal("type names mismatch")
	}
}

func TestGridLexerAndParserDisambiguation(t *testing.T) {
	parseOnly := func(src string) (*Program, error) {
		toks, err := NewLexer(src).Tokenize()
		if err != nil {
			return nil, err
		}
		p := &Parser{tokens: toks, source: src, allowTopLevelStatements: true}
		return p.parseProgram()
	}

	src := `
def cell_holder
    grid = 1
    width = 10
    height = 20
end

to make_board w h returns grid of number
    -> grid w h of number
end

a = get xs 1 - 1
b = get board x y or 1
c = get board (-1) 2
d = update xs 1 a + b
e = update board x y (a + 1)
m = grid 3 2 of number with
    1, 2, 3
    4, 5, 6
end
ok = m is grid
`
	prog, err := parseOnly(src)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	var gotA, gotB, gotD, gotE, gotM bool
	for _, st := range prog.Body {
		as, ok := st.(*AssignStmt)
		if !ok {
			continue
		}
		switch as.Name {
		case "a":
			gotA = true
			bin, ok := as.Value.(*BinaryExpr)
			if !ok || bin.Op != "-" {
				t.Fatalf("expected 'get xs 1 - 1' to parse as (get xs 1) - 1, got %T", as.Value)
			}
			lk, ok := bin.Left.(*LookupExpr)
			if !ok || lk.Index2 != nil {
				t.Fatalf("expected 1D LookupExpr on LHS of '-', got %+v", bin.Left)
			}
		case "b":
			gotB = true
			lk, ok := as.Value.(*LookupExpr)
			if !ok || lk.Index2 == nil || lk.Fallback == nil {
				t.Fatalf("expected 2D LookupExpr with fallback, got %+v", as.Value)
			}
		case "d":
			gotD = true
			up, ok := as.Value.(*UpdateExpr)
			if !ok || up.Index2 != nil {
				t.Fatalf("expected 2-arg UpdateExpr for 'update xs 1 a + b', got %+v", as.Value)
			}
		case "e":
			gotE = true
			up, ok := as.Value.(*UpdateExpr)
			if !ok || up.Index2 == nil {
				t.Fatalf("expected 3-arg UpdateExpr for 'update board x y (a + 1)', got %+v", as.Value)
			}
		case "m":
			gotM = true
			ge, ok := as.Value.(*GridExpr)
			if !ok || len(ge.Rows) != 2 || len(ge.Rows[0]) != 3 {
				t.Fatalf("expected 2x3 GridExpr, got %+v", as.Value)
			}
		}
	}
	if !gotA || !gotB || !gotD || !gotE || !gotM {
		t.Fatalf("missing parsed statements: a=%v b=%v d=%v e=%v m=%v", gotA, gotB, gotD, gotE, gotM)
	}

	badCases := []struct {
		name string
		src  string
		sub  string
	}{
		{"ragged row", "m = grid 2 2 of number with\n  1, 2\n  3\nend\n", "expected 2"},
		{"empty block", "m = grid 2 2 of number with\nend\n", "at least 1 row"},
		{"single line grid of", "m = grid of number 1\n", "requires explicit '<x> <y>'"},
		{"bare as grid", "x = 1 as grid\n", "requires explicit '<x> <y>'"},
	}
	for _, tc := range badCases {
		if _, err := parseOnly(tc.src); err == nil || !strings.Contains(err.Error(), tc.sub) {
			t.Fatalf("%s: expected error containing %q, got %v", tc.name, tc.sub, err)
		}
	}
}

// TestGridM43 is the M4.3 end-to-end test for grid as a first-class container.
func TestGridM43(t *testing.T) {
	evalStart := func(body string, out *bytes.Buffer) (Value, error) {
		if strings.Contains(body, "\nto ") || strings.HasPrefix(strings.TrimSpace(body), "to ") {
			return EvalProgram(body, out)
		}
		wrapped := "to start\n    " + strings.ReplaceAll(strings.TrimSpace(body), "\n", "\n    ") + "\nend\nstart\n"
		return EvalProgram(wrapped, out)
	}
	t.Run("form1 default-filled grid x y of Type", func(t *testing.T) {
		src := `
g = grid 3 2 of number
say g
say g.x
say g.y
say size g
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "grid(3x2:") {
			t.Fatalf("expected grid(3x2: ...) in output, got: %q", got)
		}
		if !strings.Contains(got, "3\n") {
			t.Fatalf("expected x 3, got: %q", got)
		}
		if !strings.Contains(got, "2\n") {
			t.Fatalf("expected y 2, got: %q", got)
		}
		if !strings.Contains(got, "6\n") {
			t.Fatalf("expected size 6, got: %q", got)
		}
	})

	t.Run("form2 literal grid x y of number with", func(t *testing.T) {
		src := `
g = grid 3 2 of number with
  1, 2, 3
  4, 5, 6
end
say g
say g.x
say g.y
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "grid(3x2:") {
			t.Fatalf("expected grid(3x2: ...), got: %q", got)
		}
		if !strings.Contains(got, "3\n") {
			t.Fatalf("expected x 3, got: %q", got)
		}
		if !strings.Contains(got, "2\n") {
			t.Fatalf("expected y 2, got: %q", got)
		}
	})

	t.Run("get with or fallback and update", func(t *testing.T) {
		src := `
g = grid 2 2 of number with
  10, 20
  30, 40
end
say get g 1 1
say get g 2 2
say get g 99 99 or -1
g2 = update g 1 2 99
say get g2 1 2
say get g 1 2
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		got := out.String()
		want := "10\n40\n-1\n99\n30\n"
		if got != want {
			t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", got, want)
		}
	})

	t.Run("sum avg count contains", func(t *testing.T) {
		src := `
g = grid 3 2 of number with
  1, 2, 3
  4, 5, 6
end
say sum g
say avg g
say count g 3
if contains g 5
  say "has5"
end
if not (contains g 99)
  say "no99"
end
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		got := out.String()
		want := "21\n3.5\n1\nhas5\nno99\n"
		if got != want {
			t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", got, want)
		}
	})

	t.Run("SIMD arithmetic grid+number grid*grid", func(t *testing.T) {
		src := `
g = grid 2 2 of number with
  1, 2
  3, 4
end
say g + 10
say g * 2
g2 = grid 2 2 of number with
  10, 20
  30, 40
end
say g + g2
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "11 12") {
			t.Fatalf("expected 11 12 in first grid row: %q", got)
		}
		if !strings.Contains(got, "2 4") {
			t.Fatalf("expected 2 4 in doubled grid: %q", got)
		}
		if !strings.Contains(got, "11 22") {
			t.Fatalf("expected 11 22 in grid+grid result: %q", got)
		}
	})

	t.Run("loop over grid it.x it.y it.value", func(t *testing.T) {
		src := `
g = grid 2 2 of number with
  7, 8
  9, 10
end
loop over g
  say "({it.x},{it.y})={it.value}"
end
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "(1,1)=7") {
			t.Fatalf("expected (1,1)=7 in output: %q", got)
		}
		if !strings.Contains(got, "(2,2)=10") {
			t.Fatalf("expected (2,2)=10 in output: %q", got)
		}
	})

	t.Run("project arrow grid stays grid same dimensions", func(t *testing.T) {
		src := `
g = grid 3 2 of number with
  1, 2, 3
  4, 5, 6
end
doubled = loop over g -> it.value * 2
say doubled
say doubled.x
say doubled.y
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "grid(3x2:") {
			t.Fatalf("expected grid(3x2: ...) after projection, got: %q", got)
		}
		if !strings.Contains(got, "2 4 6") {
			t.Fatalf("expected first row 2 4 6, got: %q", got)
		}
	})

	t.Run("filter grid where returns sequence of grid_cell", func(t *testing.T) {
		src := `
g = grid 3 2 of number with
  1, 2, 3
  4, 5, 6
end
diag = filter g where it.x is it.y
say size diag
loop over diag
  say "{it.x},{it.y}:{it.value}"
end
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		want := "2\n1,1:1\n2,2:5\n"
		if out.String() != want {
			t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
		}
	})

	t.Run("any none quantifiers on grid", func(t *testing.T) {
		src := `
g = grid 2 2 of number with
  1, 2
  3, 4
end
if any g where it.value > 3
  say "any_gt_3"
end
if none g where it.value > 10
  say "none_gt_10"
end
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		want := "any_gt_3\nnone_gt_10\n"
		if out.String() != want {
			t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
		}
	})

	t.Run("as bag and as set", func(t *testing.T) {
		src := `
g = grid 2 2 of number with
  1, 2
  2, 3
end
b = g as bag
s = g as set
say size b
say size s
if contains b 2
  say "b_has_2"
end
if contains s 2
  say "s_has_2"
end
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		want := "4\n3\nb_has_2\ns_has_2\n"
		if out.String() != want {
			t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
		}
	})

	t.Run("swarm over grid returns grid", func(t *testing.T) {
		src := `
g = grid 2 2 of number with
  1, 2
  3, 4
end
result = swarm over g -> it.value * 10
say result
say result.x
say result.y
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		got := out.String()
		if !strings.Contains(got, "grid(2x2:") {
			t.Fatalf("expected grid(2x2: ...) from swarm, got: %q", got)
		}
		if !strings.Contains(got, "10 20") {
			t.Fatalf("expected first row 10 20 in swarm result, got: %q", got)
		}
	})

	t.Run("polymorphic my_sum with if items is grid narrowing", func(t *testing.T) {
		src := `
to my_sum items returns number
  total = 0
  if items is grid
    loop over items
      total = total + it.value
    end
  end
  if items is sequence
    loop over items
      total = total + it
    end
  end
  -> total
end

to start
    g = grid 2 2 of number with
      1, 2
      3, 4
    end
    say my_sum g

    xs = sequence 10, 20, 30
    say my_sum xs
end
start
`
		var out bytes.Buffer
		if _, err := evalStart(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		want := "10\n60\n"
		if out.String() != want {
			t.Fatalf("output mismatch:\ngot:  %q\nwant: %q", out.String(), want)
		}
	})

	t.Run("is grid type check in test block", func(t *testing.T) {
		src := `
test "grid type checks"
  g = grid 2 2 of number with 1
  expect g is grid
  expect g is not sequence
  expect g.x is 2
  expect g.y is 2
  expect sum g is 4
end
`
		report, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if report.Failed != 0 {
			t.Fatalf("test failures: %+v", report)
		}
	})
}

// TestGridM43Errors verifies that forbidden operations on grids produce proper errors.
func TestGridM43Errors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "sort grid rejected",
			src:  "g = grid 2 2 of number\nsay sort g\n",
			want: "TypeError",
		},
		{
			name: "append to grid rejected",
			src:  "g = grid 2 2 of number\nsay append g 1\n",
			want: "TypeError",
		},
		{
			name: "concat grid rejected",
			src:  "g = grid 2 2 of number\ng2 = grid 2 2 of number with 1\nsay concat g g2\n",
			want: "TypeError",
		},
		{
			name: "grid as json rejected",
			src:  "g = grid 2 2 of number\nsay g as json\n",
			want: "TypeError",
		},
		{
			name: "get grid needs 2 indices",
			src:  "g = grid 2 2 of number\nsay get g 1\n",
			want: "TypeError",
		},
		{
			name: "get sequence with 2 indices rejected",
			src:  "xs = sequence 1, 2, 3\nsay get xs 1 2\n",
			want: "TypeError",
		},
		{
			name: "float coordinate is runtime error",
			src:  "g = grid 2 2 of number\nsay get g 1.5 1\n",
			want: "RuntimeError",
		},
		{
			name: "grid size mismatch arithmetic",
			src:  "g1 = grid 2 2 of number with 1\ng2 = grid 3 2 of number with 1\nsay g1 + g2\n",
			want: "RuntimeError",
		},
		{
			name: ".index on grid cell rejected with hint",
			src:  "g = grid 2 2 of number\nloop over g\n  say it.index\nend\n",
			want: "TypeError",
		},
		{
			name: "with on grid rejected",
			src:  "g = grid 2 2 of number\nsay g with x = 5\n",
			want: "TypeError",
		},
		{
			name: ".width on grid rejected with .x/.y hint",
			src:  "g = grid 2 2 of number\nsay g.width\n",
			want: "Use '<grid>.x' and '<grid>.y' to read grid dimensions",
		},
		{
			name: "uncast JSON + hole in returns number rejected",
			src: `to bad_age raw returns number
  m = raw as json
  -> 0 + (get m "age")
end
say bad_age '{}'
`,
			want: "Cannot verify return value matches declared type 'number'",
		},
		{
			name: "polymorphic my_sum called with grid of text rejected at call site",
			src: `to my_sum items returns number
  total = 0
  if items is grid
    loop over items
      total = total + it.value
    end
  end
  if items is sequence
    loop over items
      total = total + it
    end
  end
  -> total
end
say my_sum (grid 2 2 of text with "bad")
`,
			want: "TypeError",
		},
		{
			name: "sum on grid of text rejected statically",
			src:  "say sum (grid 2 2 of text with \"a\")\n",
			want: "TypeError",
		},
		{
			name: "avg on grid of text rejected statically",
			src:  "say avg (grid 2 2 of text with \"a\")\n",
			want: "TypeError",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.src
			if !strings.Contains(src, "to ") {
				src = "to start\n    " + strings.ReplaceAll(strings.TrimSpace(src), "\n", "\n    ") + "\nend\nstart\n"
			} else if idx := strings.LastIndex(src, "\nend\n"); idx >= 0 {
				rest := strings.TrimSpace(src[idx+5:])
				if rest != "" && !strings.HasPrefix(rest, "say ") {
					src = src[:idx+5] + "to start\n    " + strings.ReplaceAll(rest, "\n", "\n    ") + "\nend\nstart\n"
				}
			}
			_, err := EvalProgram(src, &bytes.Buffer{})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got: %v", tc.want, err)
			}
		})
	}
}

func TestUnspecializedParamCastAndGridArith(t *testing.T) {
	t.Run("positive to_bag and scale_grid", func(t *testing.T) {
		src := `
to to_bag xs returns bag of number
    -> xs as bag
end

to scale_grid w h init scale returns grid of number
    g = grid w h of number with init
    -> g * scale
end

test "unspecialized param as bag and grid arith"
    b = to_bag (sequence 1, 2, 1)
    expect count b 1 is 2
    g = scale_grid 2 2 5 3
    expect get g 1 1 is 15
    expect sum g is 60
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed > 0 {
			for _, r := range rep.Results {
				if !r.Passed {
					t.Fatalf("test %q failed: %s", r.TestTitle, r.Message)
				}
			}
		}
	})

	negCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "to_bag called with non-container rejected at call site",
			src: `
to to_bag xs returns bag of number
    -> xs as bag
end
say to_bag 42
`,
			want: "TypeError",
		},
		{
			name: "scale_grid called with text fill rejected at call site",
			src: `
to scale_grid w h init scale returns grid of number
    g = grid w h of number with init
    -> g * scale
end
say scale_grid 2 2 "bad" 3
`,
			want: "TypeError",
		},
	}

	for _, tc := range negCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := EvalProgram(tc.src, &bytes.Buffer{})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got: %v", tc.want, err)
			}
		})
	}
}

func TestTypedSetAndBagCasts(t *testing.T) {
	okSrc := `
to start
    xs = sequence 1, 2, 2
    s = xs as set of number
    b = xs as bag of number
    say size s
    say count b 2
end
start
`
	var buf bytes.Buffer
	if _, err := EvalProgram(okSrc, &buf); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.TrimSpace(buf.String()) != "2\n2" {
		t.Fatalf("expected 2\\n2, got %q", buf.String())
	}

	badSrc := `
to start
    xs = sequence "a", "b"
    s = xs as set of number
    say size s
end
start
`
	if _, err := EvalProgram(badSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("expected TypeError for mismatched 'as set of number', got %v", err)
	}
}

func TestMapAndInboxRuntimeErrors(t *testing.T) {
	mapPrefix := "to start\n  m = map of number by text with\n    \"Ada\" -> 10\n    \"Bob\" -> 25\n  end\n"
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"get missing key", "  say (get m \"Missing\")\n", "RuntimeError"},
		{"insert duplicate key", "  m2 = insert m \"Ada\" 99\n  say size m2\n", "RuntimeError"},
		{"update missing key", "  m2 = update m \"Missing\" 5\n  say size m2\n", "RuntimeError"},
		{"exclude missing key", "  m2 = exclude m \"Missing\"\n  say size m2\n", "RuntimeError"},
		{"merge duplicate key", "  rev = map of number by text with\n    \"Ada\" -> 1\n  end\n  m2 = merge m rev\n  say size m2\n", "RuntimeError"},
	} {
		src := mapPrefix + tc.body + "end\nstart\n"
		if _, err := EvalProgram(src, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected %s, got: %v", tc.name, tc.want, err)
		}
	}

	closedInboxSrc := "to start\n  ch = inbox of text\n  close ch\n  put ch \"late\"\nend\nstart\n"
	if _, err := EvalProgram(closedInboxSrc, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "RuntimeError") {
		t.Fatalf("expected RuntimeError for put into closed inbox, got: %v", err)
	}
}

func TestGridRedesignEvaluatorCases(t *testing.T) {
	posSrc := `def Tile
  kind = "floor" | "wall"
  hp = 1
end
to start
  g_num = grid 2 2 of number
  g_txt = grid 2 2 of text
  g_rec = grid 2 2 of Tile with (Tile with kind = "floor")
  expect_x = g_num.x + g_txt.y + (get g_rec 1 1).hp
  xs = sequence 10, 20, 30, 40
  g_from = xs as grid 2 2
  xs_back = g_from as sequence
  g_fb = (sequence 1, 2) as grid 2 2 or (grid 2 2 of number with 7)
  zero = 0
  g_fb2 = xs as grid zero 2 or (grid 2 2 of number with 8)
  say "{expect_x}|{get g_from 2 1},{get g_from 1 2}|{size xs_back}|{get g_fb 1 1},{get g_fb2 1 1}"
end
start
`
	var out bytes.Buffer
	if _, err := EvalProgram(posSrc, &out); err != nil {
		t.Fatalf("EvalProgram failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "5|20,30|4|7,8" {
		t.Fatalf("unexpected output: %q", out.String())
	}

	errCases := []struct {
		name string
		src  string
		want string
	}{
		{"dynamic_literal_dim_mismatch", "to start\n  w = 3\n  g = grid w 2 of number with\n    1, 2\n    3, 4\n  end\n  say size g\nend\nstart\n", "RuntimeError"},
		{"as_grid_size_mismatch", "to start\n  xs = sequence 1, 2, 3\n  g = xs as grid 2 2\n  say size g\nend\nstart\n", "RuntimeError"},
		{"as_grid_dim_div_zero_propagates_even_with_or", "to start\n  xs = sequence 1, 2\n  g = xs as grid (1 / 0) 2 or (grid 2 2 of number)\n  say size g\nend\nstart\n", "RuntimeError"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := EvalProgram(tc.src, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s: expected %s, got: %v", tc.name, tc.want, err)
			}
		})
	}
}
