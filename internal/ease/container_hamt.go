package ease

import (
	"math/bits"
	"sort"
)

// ============================================================================
// Persistent 32-way HAMT (Hash Array Mapped Trie) for SetValue, BagValue, MapValue
// ============================================================================

const (
	hamtBits     = 5
	hamtWidth    = 1 << hamtBits // 32
	hamtMask     = hamtWidth - 1
	hamtMaxShift = 65 // 13 levels * 5 bits = 65 >= 64-bit hash
)

type hamtLeaf struct {
	hash uint64
	key  Value
	val  any
}

type hamtCollision struct {
	hash    uint64
	entries []hamtLeaf
	weight  int
}

type hamtEntry struct {
	child     *hamtNode
	collision *hamtCollision
	leaf      hamtLeaf
}

func (e hamtEntry) entryWeight() int {
	if e.child != nil {
		return e.child.weight
	}
	if e.collision != nil {
		return e.collision.weight
	}
	if mult, ok := e.leaf.val.(int); ok {
		return mult
	}
	return 1
}

type hamtNode struct {
	bitmap  uint32
	weight  int
	entries []hamtEntry
}

func hamtGet(node *hamtNode, shift uint, hash uint64, key Value) (any, bool) {
	if node == nil {
		return nil, false
	}
	bit := uint32(1) << ((hash >> shift) & hamtMask)
	if node.bitmap&bit == 0 {
		return nil, false
	}
	idx := bits.OnesCount32(node.bitmap & (bit - 1))
	entry := node.entries[idx]
	if entry.child != nil {
		return hamtGet(entry.child, shift+hamtBits, hash, key)
	}
	if entry.collision != nil {
		for _, lf := range entry.collision.entries {
			if ValuesEqual(lf.key, key) {
				return lf.val, true
			}
		}
		return nil, false
	}
	if entry.leaf.hash == hash && ValuesEqual(entry.leaf.key, key) {
		return entry.leaf.val, true
	}
	return nil, false
}

func hamtAssoc(node *hamtNode, shift uint, hash uint64, key Value, val any, weightFn func(any) int) (newNode *hamtNode, oldVal any, existed bool) {
	w := weightFn(val)
	if node == nil {
		bit := uint32(1) << ((hash >> shift) & hamtMask)
		return &hamtNode{
			bitmap:  bit,
			weight:  w,
			entries: []hamtEntry{{leaf: hamtLeaf{hash: hash, key: key, val: val}}},
		}, nil, false
	}

	bit := uint32(1) << ((hash >> shift) & hamtMask)
	idx := bits.OnesCount32(node.bitmap & (bit - 1))

	if node.bitmap&bit == 0 {
		newEntries := make([]hamtEntry, len(node.entries)+1)
		copy(newEntries[:idx], node.entries[:idx])
		newEntries[idx] = hamtEntry{leaf: hamtLeaf{hash: hash, key: key, val: val}}
		copy(newEntries[idx+1:], node.entries[idx:])
		return &hamtNode{
			bitmap:  node.bitmap | bit,
			weight:  node.weight + w,
			entries: newEntries,
		}, nil, false
	}

	entry := node.entries[idx]
	var updated hamtEntry
	var deltaWeight int

	if entry.child != nil {
		newChild, ov, ex := hamtAssoc(entry.child, shift+hamtBits, hash, key, val, weightFn)
		if newChild == entry.child {
			return node, ov, ex
		}
		updated = hamtEntry{child: newChild}
		oldVal, existed = ov, ex
		deltaWeight = newChild.weight - entry.child.weight
	} else if entry.collision != nil {
		newCol, ov, ex := hamtCollisionAssoc(entry.collision, hash, key, val, weightFn)
		if newCol == entry.collision {
			return node, ov, ex
		}
		updated = hamtEntry{collision: newCol}
		oldVal, existed = ov, ex
		deltaWeight = newCol.weight - entry.collision.weight
	} else if entry.leaf.hash == hash && ValuesEqual(entry.leaf.key, key) {
		oldVal = entry.leaf.val
		existed = true
		updated = hamtEntry{leaf: hamtLeaf{hash: hash, key: key, val: val}}
		deltaWeight = w - weightFn(oldVal)
	} else {
		newEntry, dw := hamtSplitLeaf(shift+hamtBits, entry.leaf, hamtLeaf{hash: hash, key: key, val: val}, weightFn)
		updated = newEntry
		deltaWeight = dw
	}

	newEntries := make([]hamtEntry, len(node.entries))
	copy(newEntries, node.entries)
	newEntries[idx] = updated
	return &hamtNode{
		bitmap:  node.bitmap,
		weight:  node.weight + deltaWeight,
		entries: newEntries,
	}, oldVal, existed
}

func hamtSplitLeaf(shift uint, a, b hamtLeaf, weightFn func(any) int) (hamtEntry, int) {
	if shift >= hamtMaxShift {
		col := &hamtCollision{
			hash:    a.hash,
			entries: []hamtLeaf{a, b},
			weight:  weightFn(a.val) + weightFn(b.val),
		}
		return hamtEntry{collision: col}, weightFn(b.val)
	}
	ia := (a.hash >> shift) & hamtMask
	ib := (b.hash >> shift) & hamtMask
	if ia == ib {
		sub, dw := hamtSplitLeaf(shift+hamtBits, a, b, weightFn)
		bit := uint32(1) << ia
		return hamtEntry{
			child: &hamtNode{
				bitmap:  bit,
				weight:  sub.entryWeight(),
				entries: []hamtEntry{sub},
			},
		}, dw
	}
	bitA := uint32(1) << ia
	bitB := uint32(1) << ib
	var entries []hamtEntry
	if ia < ib {
		entries = []hamtEntry{{leaf: a}, {leaf: b}}
	} else {
		entries = []hamtEntry{{leaf: b}, {leaf: a}}
	}
	wa, wb := weightFn(a.val), weightFn(b.val)
	return hamtEntry{
		child: &hamtNode{
			bitmap:  bitA | bitB,
			weight:  wa + wb,
			entries: entries,
		},
	}, wb
}

func hamtCollisionAssoc(col *hamtCollision, hash uint64, key Value, val any, weightFn func(any) int) (*hamtCollision, any, bool) {
	w := weightFn(val)
	for i, lf := range col.entries {
		if ValuesEqual(lf.key, key) {
			newEntries := make([]hamtLeaf, len(col.entries))
			copy(newEntries, col.entries)
			newEntries[i].val = val
			return &hamtCollision{
				hash:    col.hash,
				entries: newEntries,
				weight:  col.weight + (w - weightFn(lf.val)),
			}, lf.val, true
		}
	}
	newEntries := make([]hamtLeaf, len(col.entries)+1)
	copy(newEntries, col.entries)
	newEntries[len(col.entries)] = hamtLeaf{hash: hash, key: key, val: val}
	return &hamtCollision{
		hash:    col.hash,
		entries: newEntries,
		weight:  col.weight + w,
	}, nil, false
}

func hamtDissoc(node *hamtNode, shift uint, hash uint64, key Value, weightFn func(any) int) (newNode *hamtNode, oldVal any, removed bool) {
	if node == nil {
		return nil, nil, false
	}
	bit := uint32(1) << ((hash >> shift) & hamtMask)
	if node.bitmap&bit == 0 {
		return node, nil, false
	}
	idx := bits.OnesCount32(node.bitmap & (bit - 1))
	entry := node.entries[idx]

	if entry.child != nil {
		newChild, ov, rem := hamtDissoc(entry.child, shift+hamtBits, hash, key, weightFn)
		if !rem {
			return node, nil, false
		}
		if newChild == nil {
			return hamtRemoveAt(node, bit, idx, weightFn(ov)), ov, true
		}
		// Collapse single-leaf child back to a leaf entry to keep canonical trie shape.
		var repl hamtEntry
		if len(newChild.entries) == 1 && newChild.entries[0].child == nil && newChild.entries[0].collision == nil {
			repl = newChild.entries[0]
		} else {
			repl = hamtEntry{child: newChild}
		}
		newEntries := make([]hamtEntry, len(node.entries))
		copy(newEntries, node.entries)
		newEntries[idx] = repl
		return &hamtNode{
			bitmap:  node.bitmap,
			weight:  node.weight - weightFn(ov),
			entries: newEntries,
		}, ov, true
	}

	if entry.collision != nil {
		newCol, singleLeaf, ov, rem := hamtCollisionDissoc(entry.collision, key, weightFn)
		if !rem {
			return node, nil, false
		}
		newEntries := make([]hamtEntry, len(node.entries))
		copy(newEntries, node.entries)
		if singleLeaf != nil {
			newEntries[idx] = hamtEntry{leaf: *singleLeaf}
		} else {
			newEntries[idx] = hamtEntry{collision: newCol}
		}
		return &hamtNode{
			bitmap:  node.bitmap,
			weight:  node.weight - weightFn(ov),
			entries: newEntries,
		}, ov, true
	}

	if entry.leaf.hash == hash && ValuesEqual(entry.leaf.key, key) {
		ov := entry.leaf.val
		return hamtRemoveAt(node, bit, idx, weightFn(ov)), ov, true
	}
	return node, nil, false
}

func hamtRemoveAt(node *hamtNode, bit uint32, idx int, removedWeight int) *hamtNode {
	if len(node.entries) == 1 {
		return nil
	}
	newEntries := make([]hamtEntry, len(node.entries)-1)
	copy(newEntries[:idx], node.entries[:idx])
	copy(newEntries[idx:], node.entries[idx+1:])
	return &hamtNode{
		bitmap:  node.bitmap &^ bit,
		weight:  node.weight - removedWeight,
		entries: newEntries,
	}
}

func hamtCollisionDissoc(col *hamtCollision, key Value, weightFn func(any) int) (*hamtCollision, *hamtLeaf, any, bool) {
	for i, lf := range col.entries {
		if ValuesEqual(lf.key, key) {
			if len(col.entries) == 2 {
				other := col.entries[1-i]
				return nil, &other, lf.val, true
			}
			newEntries := make([]hamtLeaf, len(col.entries)-1)
			copy(newEntries[:i], col.entries[:i])
			copy(newEntries[i:], col.entries[i+1:])
			return &hamtCollision{
				hash:    col.hash,
				entries: newEntries,
				weight:  col.weight - weightFn(lf.val),
			}, nil, lf.val, true
		}
	}
	return col, nil, nil, false
}

func hamtForEach(node *hamtNode, fn func(hash uint64, key Value, val any) bool) bool {
	if node == nil {
		return true
	}
	for _, e := range node.entries {
		if e.child != nil {
			if !hamtForEach(e.child, fn) {
				return false
			}
		} else if e.collision != nil {
			for _, lf := range e.collision.entries {
				if !fn(lf.hash, lf.key, lf.val) {
					return false
				}
			}
		} else {
			if !fn(e.leaf.hash, e.leaf.key, e.leaf.val) {
				return false
			}
		}
	}
	return true
}

func hamtPick(node *hamtNode, target int) Value {
	for {
		for _, e := range node.entries {
			w := e.entryWeight()
			if target < w {
				if e.child != nil {
					node = e.child
					break
				}
				if e.collision != nil {
					for _, lf := range e.collision.entries {
						lw := 1
						if m, ok := lf.val.(int); ok {
							lw = m
						}
						if target < lw {
							return lf.key
						}
						target -= lw
					}
				}
				return e.leaf.key
			}
			target -= w
		}
	}
}

func setWeightFn(any) int { return 1 }

func bagWeightFn(v any) int {
	if m, ok := v.(int); ok {
		return m
	}
	return 1
}

// ============================================================================
// SetValue: immutable, unordered, unique uniform collection
// ============================================================================

type SetValue struct {
	ElemType string
	count    int
	hashSum  uint64
	root     *hamtNode
}

func NewSet(elemType string, elems ...Value) *SetValue {
	s := &SetValue{ElemType: elemType}
	for _, el := range elems {
		s = s.Include(el)
	}
	return s
}

func (s *SetValue) Len() int {
	if s == nil {
		return 0
	}
	return s.count
}

func (s *SetValue) Contains(item Value) bool {
	if s == nil || s.count == 0 {
		return false
	}
	_, ok := hamtGet(s.root, 0, HashValue(item), item)
	return ok
}

func (s *SetValue) Include(item Value) *SetValue {
	if s == nil {
		s = &SetValue{}
	}
	h := HashValue(item)
	newRoot, _, existed := hamtAssoc(s.root, 0, h, item, struct{}{}, setWeightFn)
	if existed {
		return s
	}
	return &SetValue{
		ElemType: s.ElemType,
		count:    s.count + 1,
		hashSum:  s.hashSum + bagEntrySig(h, 1),
		root:     newRoot,
	}
}

func (s *SetValue) Exclude(item Value) (*SetValue, bool) {
	if s == nil || s.count == 0 {
		return s, false
	}
	h := HashValue(item)
	newRoot, _, removed := hamtDissoc(s.root, 0, h, item, setWeightFn)
	if !removed {
		return s, false
	}
	return &SetValue{
		ElemType: s.ElemType,
		count:    s.count - 1,
		hashSum:  s.hashSum - bagEntrySig(h, 1),
		root:     newRoot,
	}, true
}

func hamtEquals(aNil, bNil bool, aCount, bCount int, aHash, bHash uint64, aRoot, bRoot *hamtNode, valEq func(a, b any) bool) bool {
	if aNil || bNil {
		return aCount == 0 && bCount == 0
	}
	if aRoot == bRoot {
		return true
	}
	if aCount != bCount || aHash != bHash {
		return false
	}
	eq := true
	hamtForEach(aRoot, func(h uint64, key Value, val any) bool {
		ov, ok := hamtGet(bRoot, 0, h, key)
		if !ok || (valEq != nil && !valEq(val, ov)) {
			eq = false
			return false
		}
		return true
	})
	return eq
}

func hamtMergeOrder(aCount, bCount int, aHash, bHash uint64, aRoot, bRoot *hamtNode) (int, uint64, *hamtNode, *hamtNode) {
	if bCount > aCount {
		return bCount, bHash, bRoot, aRoot
	}
	return aCount, aHash, aRoot, bRoot
}

func (s *SetValue) Merge(other *SetValue, elemType string) *SetValue {
	if s == nil || s.count == 0 {
		if other == nil {
			return &SetValue{ElemType: elemType}
		}
		if other.ElemType == elemType {
			return other
		}
		return &SetValue{ElemType: elemType, count: other.count, hashSum: other.hashSum, root: other.root}
	}
	if other == nil || other.count == 0 {
		if s.ElemType == elemType {
			return s
		}
		return &SetValue{ElemType: elemType, count: s.count, hashSum: s.hashSum, root: s.root}
	}
	baseCount, baseHash, baseRoot, addRoot := hamtMergeOrder(s.count, other.count, s.hashSum, other.hashSum, s.root, other.root)
	res := &SetValue{ElemType: elemType, count: baseCount, hashSum: baseHash, root: baseRoot}
	hamtForEach(addRoot, func(_ uint64, key Value, _ any) bool {
		res = res.Include(key)
		return true
	})
	return res
}

func (s *SetValue) Pick(idx int) Value {
	if s == nil || idx < 0 || idx >= s.count {
		panic("SetValue.Pick: index out of range")
	}
	return hamtPick(s.root, idx)
}

func (s *SetValue) ToSortedSlice() []Value {
	if s == nil || s.count == 0 {
		return nil
	}
	out := make([]Value, 0, s.count)
	hamtForEach(s.root, func(_ uint64, key Value, _ any) bool {
		out = append(out, key)
		return true
	})
	sort.Slice(out, func(i, j int) bool {
		return CompareValues(out[i], out[j]) < 0
	})
	return out
}

func (s *SetValue) ForEachSorted(fn func(v Value) bool) {
	for _, el := range s.ToSortedSlice() {
		if !fn(el) {
			return
		}
	}
}

func (s *SetValue) Equals(other *SetValue) bool {
	if s == other {
		return true
	}
	return hamtEquals(s == nil, other == nil, s.Len(), other.Len(), s.hashSumOrZero(), other.hashSumOrZero(), s.rootOrNil(), other.rootOrNil(), nil)
}

func (s *SetValue) hashSumOrZero() uint64 {
	if s == nil {
		return 0
	}
	return s.hashSum
}

func (s *SetValue) rootOrNil() *hamtNode {
	if s == nil {
		return nil
	}
	return s.root
}

// ============================================================================
// BagValue: immutable, unordered, multiplicity-tracked multiset
// ============================================================================

type BagEntry struct {
	Value Value
	Count int
}

type BagValue struct {
	ElemType string
	count    int // sum of all multiplicities
	hashSum  uint64
	root     *hamtNode
}

func NewBag(elemType string, elems ...Value) *BagValue {
	b := &BagValue{ElemType: elemType}
	for _, el := range elems {
		b = b.Include(el)
	}
	return b
}

func (b *BagValue) Len() int {
	if b == nil {
		return 0
	}
	return b.count
}

func (b *BagValue) CountOf(item Value) int {
	if b == nil || b.count == 0 {
		return 0
	}
	v, ok := hamtGet(b.root, 0, HashValue(item), item)
	if !ok {
		return 0
	}
	return v.(int)
}

func (b *BagValue) Contains(item Value) bool {
	return b.CountOf(item) > 0
}

func (b *BagValue) IncludeN(item Value, n int) *BagValue {
	if n <= 0 {
		if b == nil {
			return &BagValue{}
		}
		return b
	}
	if b == nil {
		b = &BagValue{}
	}
	h := HashValue(item)
	oldMult := b.CountOf(item)
	newMult := oldMult + n
	newRoot, _, _ := hamtAssoc(b.root, 0, h, item, newMult, bagWeightFn)
	newSum := b.hashSum
	if oldMult > 0 {
		newSum -= bagEntrySig(h, oldMult)
	}
	newSum += bagEntrySig(h, newMult)
	return &BagValue{
		ElemType: b.ElemType,
		count:    b.count + n,
		hashSum:  newSum,
		root:     newRoot,
	}
}

func (b *BagValue) Include(item Value) *BagValue {
	return b.IncludeN(item, 1)
}

func (b *BagValue) Exclude(item Value) (*BagValue, bool) {
	if b == nil || b.count == 0 {
		return b, false
	}
	h := HashValue(item)
	oldMult := b.CountOf(item)
	if oldMult == 0 {
		return b, false
	}
	newMult := oldMult - 1
	var newRoot *hamtNode
	if newMult == 0 {
		newRoot, _, _ = hamtDissoc(b.root, 0, h, item, bagWeightFn)
	} else {
		newRoot, _, _ = hamtAssoc(b.root, 0, h, item, newMult, bagWeightFn)
	}
	newSum := b.hashSum - bagEntrySig(h, oldMult)
	if newMult > 0 {
		newSum += bagEntrySig(h, newMult)
	}
	return &BagValue{
		ElemType: b.ElemType,
		count:    b.count - 1,
		hashSum:  newSum,
		root:     newRoot,
	}, true
}

func (b *BagValue) Merge(other *BagValue, elemType string) *BagValue {
	if b == nil || b.count == 0 {
		if other == nil {
			return &BagValue{ElemType: elemType}
		}
		if other.ElemType == elemType {
			return other
		}
		return &BagValue{ElemType: elemType, count: other.count, hashSum: other.hashSum, root: other.root}
	}
	if other == nil || other.count == 0 {
		if b.ElemType == elemType {
			return b
		}
		return &BagValue{ElemType: elemType, count: b.count, hashSum: b.hashSum, root: b.root}
	}
	baseCount, baseHash, baseRoot, addRoot := hamtMergeOrder(b.count, other.count, b.hashSum, other.hashSum, b.root, other.root)
	res := &BagValue{ElemType: elemType, count: baseCount, hashSum: baseHash, root: baseRoot}
	hamtForEach(addRoot, func(_ uint64, key Value, val any) bool {
		res = res.IncludeN(key, val.(int))
		return true
	})
	return res
}

func (b *BagValue) Pick(idx int) Value {
	if b == nil || idx < 0 || idx >= b.count {
		panic("BagValue.Pick: index out of range")
	}
	return hamtPick(b.root, idx)
}

func (b *BagValue) ToSortedEntries() []BagEntry {
	if b == nil || b.count == 0 {
		return nil
	}
	out := make([]BagEntry, 0, 16)
	hamtForEach(b.root, func(_ uint64, key Value, val any) bool {
		out = append(out, BagEntry{Value: key, Count: val.(int)})
		return true
	})
	sort.Slice(out, func(i, j int) bool {
		return CompareValues(out[i].Value, out[j].Value) < 0
	})
	return out
}

func (b *BagValue) ToSortedSlice() []Value {
	if b == nil || b.count == 0 {
		return nil
	}
	out := make([]Value, 0, b.count)
	for _, ent := range b.ToSortedEntries() {
		for i := 0; i < ent.Count; i++ {
			out = append(out, ent.Value)
		}
	}
	return out
}

func (b *BagValue) ForEachSorted(fn func(v Value) bool) {
	for _, ent := range b.ToSortedEntries() {
		for i := 0; i < ent.Count; i++ {
			if !fn(ent.Value) {
				return
			}
		}
	}
}

func (b *BagValue) Equals(other *BagValue) bool {
	if b == other {
		return true
	}
	if b == nil || other == nil {
		return b.Len() == 0 && other.Len() == 0
	}
	return hamtEquals(false, false, b.count, other.count, b.hashSum, other.hashSum, b.root, other.root, func(a, bv any) bool {
		return a.(int) == bv.(int)
	})
}

// ============================================================================
// MapValue: immutable, unordered, typed key-value HAMT
// ============================================================================

type MapEntry struct {
	Key   Value
	Value Value
}

type MapValue struct {
	KeyType        string
	ValType        string
	ValIsBoolUnion bool
	count          int
	hashSum        uint64
	root           *hamtNode
}

func NewMap(keyType, valType string) *MapValue {
	return &MapValue{KeyType: keyType, ValType: valType}
}

func (m *MapValue) Len() int {
	if m == nil {
		return 0
	}
	return m.count
}

func (m *MapValue) Get(key Value) (Value, bool) {
	if m == nil || m.count == 0 {
		return nil, false
	}
	v, ok := hamtGet(m.root, 0, HashValue(key), key)
	if !ok {
		return nil, false
	}
	return v, true
}

func (m *MapValue) Contains(key Value) bool {
	_, ok := m.Get(key)
	return ok
}

func (m *MapValue) Insert(key, val Value) (*MapValue, bool) {
	if m == nil {
		m = &MapValue{}
	}
	kh := HashValue(key)
	if _, exists := hamtGet(m.root, 0, kh, key); exists {
		return m, false
	}
	newRoot, _, _ := hamtAssoc(m.root, 0, kh, key, val, setWeightFn)
	return &MapValue{
		KeyType:        m.KeyType,
		ValType:        m.ValType,
		ValIsBoolUnion: m.ValIsBoolUnion,
		count:          m.count + 1,
		hashSum:        m.hashSum + mapEntrySig(kh, HashValue(val)),
		root:           newRoot,
	}, true
}

func (m *MapValue) Update(key, val Value) (*MapValue, bool) {
	if m == nil || m.count == 0 {
		return m, false
	}
	kh := HashValue(key)
	oldVal, exists := hamtGet(m.root, 0, kh, key)
	if !exists {
		return m, false
	}
	newRoot, _, _ := hamtAssoc(m.root, 0, kh, key, val, setWeightFn)
	newSum := m.hashSum - mapEntrySig(kh, HashValue(oldVal)) + mapEntrySig(kh, HashValue(val))
	return &MapValue{
		KeyType:        m.KeyType,
		ValType:        m.ValType,
		ValIsBoolUnion: m.ValIsBoolUnion,
		count:          m.count,
		hashSum:        newSum,
		root:           newRoot,
	}, true
}

func (m *MapValue) Upsert(key, val Value) *MapValue {
	if m == nil {
		m = &MapValue{}
	}
	kh := HashValue(key)
	oldVal, exists := hamtGet(m.root, 0, kh, key)
	newRoot, _, _ := hamtAssoc(m.root, 0, kh, key, val, setWeightFn)
	if exists {
		newSum := m.hashSum - mapEntrySig(kh, HashValue(oldVal)) + mapEntrySig(kh, HashValue(val))
		return &MapValue{
			KeyType:        m.KeyType,
			ValType:        m.ValType,
			ValIsBoolUnion: m.ValIsBoolUnion,
			count:          m.count,
			hashSum:        newSum,
			root:           newRoot,
		}
	}
	return &MapValue{
		KeyType:        m.KeyType,
		ValType:        m.ValType,
		ValIsBoolUnion: m.ValIsBoolUnion,
		count:          m.count + 1,
		hashSum:        m.hashSum + mapEntrySig(kh, HashValue(val)),
		root:           newRoot,
	}
}

func (m *MapValue) Exclude(key Value) (*MapValue, bool) {
	if m == nil || m.count == 0 {
		return m, false
	}
	kh := HashValue(key)
	newRoot, oldVal, removed := hamtDissoc(m.root, 0, kh, key, setWeightFn)
	if !removed {
		return m, false
	}
	return &MapValue{
		KeyType:        m.KeyType,
		ValType:        m.ValType,
		ValIsBoolUnion: m.ValIsBoolUnion,
		count:          m.count - 1,
		hashSum:        m.hashSum - mapEntrySig(kh, HashValue(oldVal)),
		root:           newRoot,
	}, true
}

func (m *MapValue) Merge(other *MapValue) (*MapValue, Value, bool) {
	if m == nil || m.count == 0 {
		if other == nil {
			return &MapValue{}, nil, true
		}
		return other, nil, true
	}
	if other == nil || other.count == 0 {
		return m, nil, true
	}
	baseCount, baseHash, baseRoot, addRoot := hamtMergeOrder(m.count, other.count, m.hashSum, other.hashSum, m.root, other.root)
	res := &MapValue{
		KeyType:        m.KeyType,
		ValType:        m.ValType,
		ValIsBoolUnion: m.ValIsBoolUnion || other.ValIsBoolUnion,
		count:          baseCount,
		hashSum:        baseHash,
		root:           baseRoot,
	}
	var collidingKey Value
	ok := true
	hamtForEach(addRoot, func(_ uint64, key Value, val any) bool {
		next, inserted := res.Insert(key, val)
		if !inserted {
			collidingKey = key
			ok = false
			return false
		}
		res = next
		return true
	})
	if !ok {
		return nil, collidingKey, false
	}
	return res, nil, true
}

func (m *MapValue) Keys() *SetValue {
	s := &SetValue{ElemType: m.KeyType}
	if m == nil || m.count == 0 {
		return s
	}
	hamtForEach(m.root, func(_ uint64, key Value, _ any) bool {
		s = s.Include(key)
		return true
	})
	return s
}

func (m *MapValue) Values() *BagValue {
	b := &BagValue{ElemType: m.ValType}
	if m == nil || m.count == 0 {
		return b
	}
	hamtForEach(m.root, func(_ uint64, _ Value, val any) bool {
		b = b.Include(val)
		return true
	})
	return b
}

func (m *MapValue) ToSortedEntries() []MapEntry {
	if m == nil || m.count == 0 {
		return nil
	}
	out := make([]MapEntry, 0, m.count)
	hamtForEach(m.root, func(_ uint64, key Value, val any) bool {
		out = append(out, MapEntry{Key: key, Value: val})
		return true
	})
	sort.Slice(out, func(i, j int) bool {
		return CompareValues(out[i].Key, out[j].Key) < 0
	})
	return out
}

func (m *MapValue) ForEachSorted(fn func(key, val Value) bool) {
	for _, ent := range m.ToSortedEntries() {
		if !fn(ent.Key, ent.Value) {
			return
		}
	}
}

func (m *MapValue) Equals(other *MapValue) bool {
	if m == other {
		return true
	}
	if m == nil || other == nil {
		return m.Len() == 0 && other.Len() == 0
	}
	return hamtEquals(false, false, m.count, other.count, m.hashSum, other.hashSum, m.root, other.root, ValuesEqual)
}
