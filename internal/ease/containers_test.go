package ease

import (
	"fmt"
	"math"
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
	for i := 0; i < N; i++ {
		s = s.Append(float64(i))
	}
	if s.Len() != N {
		t.Fatalf("expected len %d, got %d", N, s.Len())
	}
	if s0.Len() != 0 {
		t.Fatalf("original empty sequence mutated: len=%d", s0.Len())
	}

	// Verify At across all trie depths and tail.
	for i := 0; i < N; i++ {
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
	for i := 0; i < 1200; i++ {
		shared = shared.Append(float64(i))
	}
	for w := 0; w < 8; w++ {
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
	for i := 0; i < 5; i++ {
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
    out = for each in xs -> it * 2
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
    expect first in nums is 10
    expect last in nums is 30
    expect at 2 in nums is 20
    idx = 1
    expect at idx + 1 in nums is 20
    expect at 99 in nums or -1 is -1
    expect at 99 in nums or -1 + 10 is 9
    empty = sequence of number
    expect first in empty or 0 is 0
    expect last in empty or -5 is -5
    expect first in empty is error
    expect at 1.5 in nums or 0 is error

    expect first in "äöü" is "ä"
    expect last in "äöü" is "ü"
    expect at 2 in "äöü" is "ö"
    expect at 9 in "äöü" or "?" is "?"
    expect first in "" or "empty" is "empty"

    # 3. immutable positional with (literal, var, computed expr, multi-entry, multiline)
    u1 = nums with 2 = 99
    expect u1 is sequence 10, 99, 30
    expect nums is sequence 10, 20, 30
    u2 = nums with idx = 11, idx + 2 = 33
    expect u2 is sequence 11, 20, 33
    u3 = nums with
        1 = 100
        3 = 300
    end
    expect u3 is sequence 100, 20, 300

    # 4. append (single item, including nested sequences) vs concat (two sequences)
    expect concat (sequence 1, 2) (sequence 3, 4) is sequence 1, 2, 3, 4
    expect append (sequence 1, 2) 3 is sequence 1, 2, 3
    matrix = sequence (sequence 1, 2)
    matrix = append matrix (sequence 3, 4)
    expect count matrix is 2
    expect at 2 in (at 2 in matrix) is 4

    # 5. for each in (block + projection) and swarm for each in
    expect double_all nums is sequence 20, 40, 60
    sum_acc = 0
    for each in nums
        sum_acc = sum_acc + it * it.index
    end
    expect sum_acc is 140
    par = swarm for each in nums -> it + 1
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
	if _, ok := s0.Exclude("missing"); ok {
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
	for i := 0; i < N; i++ {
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
	for w := 0; w < 8; w++ {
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
