package ease

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"math/bits"
	"sort"
	"strings"
)

// Persistent 32-way bit-partitioned vector trie with tail optimization.
// All nodes and tail slices are strictly immutable once published, making
// SequenceValue 100% lock-free and safe for concurrent reads across `swarm`
// workers and `inbox` message passing.

const (
	seqBranchBits = 5
	seqBranchSize = 1 << seqBranchBits // 32
	seqBranchMask = seqBranchSize - 1
)

type seqNode struct {
	children [seqBranchSize]any // inner nodes hold *seqNode; leaf nodes hold Value
}

// SequenceValue is Ease's immutable, ordered, uniform sequence container.
type SequenceValue struct {
	ElemType string
	count    int
	shift    uint     // 5 * (trie depth - 1); 0 when depth == 1
	root     *seqNode // immutable trie holding indices [0 .. tailOffset)
	tail     []Value  // immutable tail holding indices [tailOffset .. count); len <= 32, len == cap
}

// NewSequence creates an immutable SequenceValue from an optional element slice.
func NewSequence(elemType string, elems ...Value) *SequenceValue {
	if len(elems) == 0 {
		return &SequenceValue{ElemType: elemType}
	}
	if len(elems) <= seqBranchSize {
		tail := make([]Value, len(elems))
		copy(tail, elems)
		return &SequenceValue{
			ElemType: elemType,
			count:    len(elems),
			tail:     tail,
		}
	}
	b := newSeqBuilder(elemType)
	for _, el := range elems {
		b.append(el)
	}
	return b.build()
}

// Len returns the number of elements in O(1).
func (s *SequenceValue) Len() int {
	if s == nil {
		return 0
	}
	return s.count
}

func (s *SequenceValue) tailOffset() int {
	if s.count < seqBranchSize {
		return 0
	}
	return ((s.count - 1) >> seqBranchBits) << seqBranchBits
}

// At returns the element at 0-based index idx in O(log32 n) (O(1) for tail).
// Panics if idx is out of range [0, Len()).
func (s *SequenceValue) At(idx int) Value {
	if idx < 0 || idx >= s.count {
		panic("SequenceValue.At: index out of range")
	}
	tOff := s.tailOffset()
	if idx >= tOff {
		return s.tail[idx-tOff]
	}
	node := s.root
	for level := s.shift; level > 0; level -= seqBranchBits {
		node = node.children[(idx>>level)&seqBranchMask].(*seqNode)
	}
	return node.children[idx&seqBranchMask]
}

// Set returns a new SequenceValue with element at 0-based index idx replaced by val.
// Uses structural sharing in O(log32 n) without mutating s.
func (s *SequenceValue) Set(idx int, val Value) *SequenceValue {
	if idx < 0 || idx >= s.count {
		panic("SequenceValue.Set: index out of range")
	}
	tOff := s.tailOffset()
	if idx >= tOff {
		newTail := make([]Value, len(s.tail))
		copy(newTail, s.tail)
		newTail[idx-tOff] = val
		return &SequenceValue{
			ElemType: s.ElemType,
			count:    s.count,
			shift:    s.shift,
			root:     s.root,
			tail:     newTail,
		}
	}
	return &SequenceValue{
		ElemType: s.ElemType,
		count:    s.count,
		shift:    s.shift,
		root:     seqDoSet(s.shift, s.root, idx, val),
		tail:     s.tail,
	}
}

func seqDoSet(level uint, node *seqNode, idx int, val Value) *seqNode {
	clone := *node
	if level == 0 {
		clone.children[idx&seqBranchMask] = val
		return &clone
	}
	subIdx := (idx >> level) & seqBranchMask
	clone.children[subIdx] = seqDoSet(level-seqBranchBits, node.children[subIdx].(*seqNode), idx, val)
	return &clone
}

// Append returns a new SequenceValue with val appended at the end in O(1) amortized.
func (s *SequenceValue) Append(val Value) *SequenceValue {
	return s.AppendWithType(val, s.ElemType)
}

// AppendWithType returns a new SequenceValue with val appended and the given ElemType.
func (s *SequenceValue) AppendWithType(val Value, elemType string) *SequenceValue {
	if s == nil || s.count == 0 {
		return &SequenceValue{
			ElemType: elemType,
			count:    1,
			tail:     []Value{val},
		}
	}
	// Fast path: room in tail (< 32 elements). Always allocate exact-cap slice for lock-free safety.
	if len(s.tail) < seqBranchSize {
		newTail := make([]Value, len(s.tail)+1)
		copy(newTail, s.tail)
		newTail[len(s.tail)] = val
		return &SequenceValue{
			ElemType: elemType,
			count:    s.count + 1,
			shift:    s.shift,
			root:     s.root,
			tail:     newTail,
		}
	}
	// Tail is full (32 elements): promote tail into a leaf node in the trie.
	tailNode := &seqNode{}
	for i, v := range s.tail {
		tailNode.children[i] = v
	}
	newShift := s.shift
	var newRoot *seqNode
	// Root overflow when (count >> 5) > (1 << shift)?
	if s.root == nil {
		newRoot = tailNode
		newShift = 0
	} else if (s.count >> seqBranchBits) > (1 << s.shift) {
		newRoot = &seqNode{}
		newRoot.children[0] = s.root
		newRoot.children[1] = seqNewPath(s.shift, tailNode)
		newShift = s.shift + seqBranchBits
	} else {
		newRoot = seqPushTail(s.shift, s.root, s.count-1, tailNode)
	}
	return &SequenceValue{
		ElemType: elemType,
		count:    s.count + 1,
		shift:    newShift,
		root:     newRoot,
		tail:     []Value{val},
	}
}

func seqPushTail(level uint, parent *seqNode, idx int, tailNode *seqNode) *seqNode {
	subIdx := (idx >> level) & seqBranchMask
	var clone seqNode
	if parent != nil {
		clone = *parent
	}
	if level == seqBranchBits {
		clone.children[subIdx] = tailNode
		return &clone
	}
	if parent != nil && parent.children[subIdx] != nil {
		clone.children[subIdx] = seqPushTail(level-seqBranchBits, parent.children[subIdx].(*seqNode), idx, tailNode)
	} else {
		clone.children[subIdx] = seqNewPath(level-seqBranchBits, tailNode)
	}
	return &clone
}

func seqNewPath(level uint, node *seqNode) *seqNode {
	if level == 0 {
		return node
	}
	p := &seqNode{}
	p.children[0] = seqNewPath(level-seqBranchBits, node)
	return p
}

// WithElemType returns a SequenceValue sharing structure with s but tagged with elemType.
func (s *SequenceValue) WithElemType(elemType string) *SequenceValue {
	if s == nil {
		return &SequenceValue{ElemType: elemType}
	}
	if s.ElemType == elemType {
		return s
	}
	return &SequenceValue{
		ElemType: elemType,
		count:    s.count,
		shift:    s.shift,
		root:     s.root,
		tail:     s.tail,
	}
}

// Concat returns a new SequenceValue containing all elements of s followed by other.
func (s *SequenceValue) Concat(other *SequenceValue, elemType string) *SequenceValue {
	if s == nil || s.count == 0 {
		if other == nil || other.count == 0 {
			return &SequenceValue{ElemType: elemType}
		}
		return other.WithElemType(elemType)
	}
	if other == nil || other.count == 0 {
		return s.WithElemType(elemType)
	}
	cur := s.WithElemType(elemType)
	other.ForEach(func(_ int, v Value) bool {
		cur = cur.AppendWithType(v, elemType)
		return true
	})
	return cur
}

// Slice returns a new SequenceValue for the 0-based half-open range [start, end).
func (s *SequenceValue) Slice(start, end int) *SequenceValue {
	if s == nil || start >= end || start >= s.count || end <= 0 {
		elemType := ""
		if s != nil {
			elemType = s.ElemType
		}
		return &SequenceValue{ElemType: elemType}
	}
	if start < 0 {
		start = 0
	}
	if end > s.count {
		end = s.count
	}
	if start == 0 && end == s.count {
		return s
	}
	b := newSeqBuilder(s.ElemType)
	for i := start; i < end; i++ {
		b.append(s.At(i))
	}
	return b.build()
}

// ForEach iterates all elements in order [0, Len()). Stops early if fn returns false.
func (s *SequenceValue) ForEach(fn func(idx int, v Value) bool) {
	if s == nil || s.count == 0 {
		return
	}
	tOff := s.tailOffset()
	if tOff > 0 && s.root != nil {
		idx := 0
		if !seqWalkNode(s.shift, s.root, tOff, &idx, fn) {
			return
		}
	}
	for i, v := range s.tail {
		if !fn(tOff+i, v) {
			return
		}
	}
}

func seqWalkNode(level uint, node *seqNode, limit int, idx *int, fn func(int, Value) bool) bool {
	if level == 0 {
		for i := 0; i < seqBranchSize && *idx < limit; i++ {
			if !fn(*idx, node.children[i]) {
				return false
			}
			*idx++
		}
		return true
	}
	for i := 0; i < seqBranchSize && *idx < limit; i++ {
		child, ok := node.children[i].(*seqNode)
		if !ok || child == nil {
			break
		}
		if !seqWalkNode(level-seqBranchBits, child, limit, idx, fn) {
			return false
		}
	}
	return true
}

// ToSlice materializes all elements into a freshly allocated Go slice.
func (s *SequenceValue) ToSlice() []Value {
	if s == nil || s.count == 0 {
		return nil
	}
	out := make([]Value, 0, s.count)
	s.ForEach(func(_ int, v Value) bool {
		out = append(out, v)
		return true
	})
	return out
}

// seqBuilder constructs a SequenceValue efficiently in batch before publishing it as immutable.
type seqBuilder struct {
	seq *SequenceValue
}

func newSeqBuilder(elemType string) *seqBuilder {
	return &seqBuilder{seq: &SequenceValue{ElemType: elemType}}
}

func (b *seqBuilder) append(v Value) {
	b.seq = b.seq.Append(v)
}

func (b *seqBuilder) build() *SequenceValue {
	return b.seq
}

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

func mix64(z uint64) uint64 {
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func bagEntrySig(h uint64, mult int) uint64 {
	return mix64(h ^ (uint64(mult) * 0x9e3779b97f4a7c15))
}

func mapEntrySig(keyHash, valHash uint64) uint64 {
	return mix64(keyHash ^ mix64(valHash^0x9e3779b97f4a7c15))
}

// HashValue computes a deterministic, canonical 64-bit hash for any hashable Ease value.
func HashValue(v Value) uint64 {
	switch val := v.(type) {
	case float64:
		if val == 0 {
			val = 0 // normalize -0.0 to +0.0
		}
		return mix64(math.Float64bits(val) ^ 0x1111111111111111)
	case string:
		h := fnv.New64a()
		_, _ = h.Write([]byte(val))
		return mix64(h.Sum64() ^ 0x2222222222222222)
	case *RecordValue:
		h := fnv.New64a()
		_, _ = h.Write([]byte(val.TypeName))
		var buf [8]byte
		for _, k := range val.Order {
			_, _ = h.Write([]byte{0xff})
			_, _ = h.Write([]byte(k))
			binary.LittleEndian.PutUint64(buf[:], HashValue(val.Fields[k]))
			_, _ = h.Write(buf[:])
		}
		return mix64(h.Sum64() ^ 0x3333333333333333)
	case *SequenceValue:
		h := fnv.New64a()
		_, _ = h.Write([]byte(val.ElemType))
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], uint64(val.Len()))
		_, _ = h.Write(buf[:])
		val.ForEach(func(_ int, el Value) bool {
			binary.LittleEndian.PutUint64(buf[:], HashValue(el))
			_, _ = h.Write(buf[:])
			return true
		})
		return mix64(h.Sum64() ^ 0x4444444444444444)
	case *SetValue:
		return mix64(val.hashSum ^ uint64(val.count)*0x5555555555555555)
	case *BagValue:
		return mix64(val.hashSum ^ uint64(val.count)*0x6666666666666666)
	case *MapValue:
		return mix64(val.hashSum ^ uint64(val.count)*0x7777777777777777)
	case *GridValue:
		h := fnv.New64a()
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], uint64(val.Width))
		_, _ = h.Write(buf[:])
		binary.LittleEndian.PutUint64(buf[:], uint64(val.Height))
		_, _ = h.Write(buf[:])
		val.Cells.ForEach(func(_ int, el Value) bool {
			binary.LittleEndian.PutUint64(buf[:], HashValue(el))
			_, _ = h.Write(buf[:])
			return true
		})
		return mix64(h.Sum64() ^ 0x8888888888888888)
	case *GridCellValue:
		return mix64(HashValue(val.X) ^ mix64(HashValue(val.Y)^mix64(HashValue(val.Val)^0x9999999999999999)))
	default:
		return 0
	}
}

func valueSortRank(v Value) int {
	switch v.(type) {
	case float64:
		return 1
	case string:
		return 2
	case *RecordValue:
		return 3
	case *SequenceValue:
		return 4
	case *SetValue:
		return 5
	case *BagValue:
		return 6
	case *MapValue:
		return 7
	case *GridValue:
		return 8
	case *GridCellValue:
		return 9
	default:
		return 10
	}
}

// CompareValues defines a total, deterministic, cross-platform ordering over Ease values.
func CompareValues(a, b Value) int {
	ra, rb := valueSortRank(a), valueSortRank(b)
	if ra != rb {
		if ra < rb {
			return -1
		}
		return 1
	}
	switch va := a.(type) {
	case float64:
		vb := b.(float64)
		if va == 0 && vb == 0 {
			return 0
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
		return 0
	case string:
		return strings.Compare(va, b.(string))
	case *RecordValue:
		vb := b.(*RecordValue)
		if va.TypeName != vb.TypeName {
			return strings.Compare(va.TypeName, vb.TypeName)
		}
		n := min(len(va.Order), len(vb.Order))
		for i := 0; i < n; i++ {
			if va.Order[i] != vb.Order[i] {
				return strings.Compare(va.Order[i], vb.Order[i])
			}
			if c := CompareValues(va.Fields[va.Order[i]], vb.Fields[vb.Order[i]]); c != 0 {
				return c
			}
		}
		if len(va.Order) < len(vb.Order) {
			return -1
		}
		if len(va.Order) > len(vb.Order) {
			return 1
		}
		return 0
	case *SequenceValue:
		vb := b.(*SequenceValue)
		n := min(va.Len(), vb.Len())
		for i := 0; i < n; i++ {
			if c := CompareValues(va.At(i), vb.At(i)); c != 0 {
				return c
			}
		}
		if va.Len() < vb.Len() {
			return -1
		}
		if va.Len() > vb.Len() {
			return 1
		}
		return 0
	case *SetValue:
		vb := b.(*SetValue)
		sa := va.ToSortedSlice()
		sb := vb.ToSortedSlice()
		n := min(len(sa), len(sb))
		for i := 0; i < n; i++ {
			if c := CompareValues(sa[i], sb[i]); c != 0 {
				return c
			}
		}
		if len(sa) < len(sb) {
			return -1
		}
		if len(sa) > len(sb) {
			return 1
		}
		return 0
	case *BagValue:
		vb := b.(*BagValue)
		ea := va.ToSortedEntries()
		eb := vb.ToSortedEntries()
		n := min(len(ea), len(eb))
		for i := 0; i < n; i++ {
			if c := CompareValues(ea[i].Value, eb[i].Value); c != 0 {
				return c
			}
			if ea[i].Count < eb[i].Count {
				return -1
			}
			if ea[i].Count > eb[i].Count {
				return 1
			}
		}
		if len(ea) < len(eb) {
			return -1
		}
		if len(ea) > len(eb) {
			return 1
		}
		return 0
	case *MapValue:
		vb := b.(*MapValue)
		ea := va.ToSortedEntries()
		eb := vb.ToSortedEntries()
		n := min(len(ea), len(eb))
		for i := 0; i < n; i++ {
			if c := CompareValues(ea[i].Key, eb[i].Key); c != 0 {
				return c
			}
			if c := CompareValues(ea[i].Value, eb[i].Value); c != 0 {
				return c
			}
		}
		if len(ea) < len(eb) {
			return -1
		}
		if len(ea) > len(eb) {
			return 1
		}
		return 0
	case *GridValue:
		vb := b.(*GridValue)
		if va.Width != vb.Width {
			if va.Width < vb.Width {
				return -1
			}
			return 1
		}
		if va.Height != vb.Height {
			if va.Height < vb.Height {
				return -1
			}
			return 1
		}
		return CompareValues(va.Cells, vb.Cells)
	case *GridCellValue:
		vb := b.(*GridCellValue)
		if c := CompareValues(va.Y, vb.Y); c != 0 {
			return c
		}
		if c := CompareValues(va.X, vb.X); c != 0 {
			return c
		}
		return CompareValues(va.Val, vb.Val)
	default:
		return 0
	}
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
	// Iterate smaller set into larger set for speed.
	base, add := s, other
	if other.count > s.count {
		base, add = other, s
	}
	res := &SetValue{ElemType: elemType, count: base.count, hashSum: base.hashSum, root: base.root}
	hamtForEach(add.root, func(_ uint64, key Value, _ any) bool {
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
	if s == nil || other == nil {
		return s.Len() == 0 && other.Len() == 0
	}
	if s.root == other.root {
		return true
	}
	if s.count != other.count || s.hashSum != other.hashSum {
		return false
	}
	eq := true
	hamtForEach(s.root, func(h uint64, key Value, _ any) bool {
		if _, ok := hamtGet(other.root, 0, h, key); !ok {
			eq = false
			return false
		}
		return true
	})
	return eq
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
	base, add := b, other
	if other.count > b.count {
		base, add = other, b
	}
	res := &BagValue{ElemType: elemType, count: base.count, hashSum: base.hashSum, root: base.root}
	hamtForEach(add.root, func(_ uint64, key Value, val any) bool {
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
	if b.root == other.root {
		return true
	}
	if b.count != other.count || b.hashSum != other.hashSum {
		return false
	}
	eq := true
	hamtForEach(b.root, func(h uint64, key Value, val any) bool {
		ov, ok := hamtGet(other.root, 0, h, key)
		if !ok || ov.(int) != val.(int) {
			eq = false
			return false
		}
		return true
	})
	return eq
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
	base, add := m, other
	if other.count > m.count {
		base, add = other, m
	}
	res := &MapValue{
		KeyType:        m.KeyType,
		ValType:        m.ValType,
		ValIsBoolUnion: m.ValIsBoolUnion || other.ValIsBoolUnion,
		count:          base.count,
		hashSum:        base.hashSum,
		root:           base.root,
	}
	var collidingKey Value
	ok := true
	hamtForEach(add.root, func(_ uint64, key Value, val any) bool {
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
	if m.root == other.root {
		return true
	}
	if m.count != other.count || m.hashSum != other.hashSum {
		return false
	}
	eq := true
	hamtForEach(m.root, func(h uint64, key Value, val any) bool {
		ov, ok := hamtGet(other.root, 0, h, key)
		if !ok || !ValuesEqual(val, ov) {
			eq = false
			return false
		}
		return true
	})
	return eq
}

// firstNonHashableMapValue returns the first (key-sorted) map value that is not
// hashable, or nil when every value can be stored in a set or bag.
func firstNonHashableMapValue(m *MapValue) Value {
	if m == nil {
		return nil
	}
	var bad Value
	m.ForEachSorted(func(_, val Value) bool {
		if !isHashableRuntimeValue(val) {
			bad = val
			return false
		}
		return true
	})
	return bad
}

func isHashableRuntimeValue(v Value) bool {
	switch val := v.(type) {
	case float64, string, *SetValue, *BagValue:
		return true
	case *SequenceValue:
		ok := true
		val.ForEach(func(_ int, el Value) bool {
			if !isHashableRuntimeValue(el) {
				ok = false
				return false
			}
			return true
		})
		return ok
	case *RecordValue:
		if val == nil || val.IsPrototype {
			return false
		}
		for _, fv := range val.Fields {
			if !isHashableRuntimeValue(fv) {
				return false
			}
		}
		return true
	case *MapValue:
		ok := true
		val.ForEachSorted(func(k, fv Value) bool {
			if !isHashableRuntimeValue(k) || !isHashableRuntimeValue(fv) {
				ok = false
				return false
			}
			return true
		})
		return ok
	case *GridValue:
		return val.firstNonHashable() == nil
	case *GridCellValue:
		return isHashableRuntimeValue(val.Val)
	default:
		return false
	}
}

// ---------------------------------------------------------------------------
// GridValue: dense, fixed-size, gap-free 2D coordinate field (1-based x/y).
// Cells live row-major in a persistent SequenceValue: idx = (y-1)*Width + (x-1).
// ---------------------------------------------------------------------------

// GridValue is an immutable Width x Height grid. Width and Height are always >= 1.
type GridValue struct {
	ElemType string
	Width    int
	Height   int
	Cells    *SequenceValue
}

// GridCellValue is the synthetic cell entry exposed as `it` (it.x, it.y, it.value).
type GridCellValue struct {
	X   float64
	Y   float64
	Val Value
}

func gridDimsError(w, h int) error {
	if w < 1 || h < 1 {
		return fmt.Errorf("grid width and height must be >= 1, got %dx%d", w, h)
	}
	if w > maxListSize/h {
		return fmt.Errorf("grid of %dx%d exceeds the maximum of %d cells", w, h, maxListSize)
	}
	return nil
}

// NewGridFill creates a w x h grid with every cell set to fill. A record prototype
// is instantiated into a concrete record first.
func NewGridFill(elemType string, w, h int, fill Value) (*GridValue, error) {
	if err := gridDimsError(w, h); err != nil {
		return nil, err
	}
	fill = instantiateRecordValue(fill)
	elems := make([]Value, w*h)
	for i := range elems {
		elems[i] = fill
	}
	return &GridValue{ElemType: elemType, Width: w, Height: h, Cells: NewSequence(elemType, elems...)}, nil
}

// NewGridFromRows creates a grid from row-major rows; every row must have the same length.
func NewGridFromRows(elemType string, rows [][]Value) (*GridValue, error) {
	h := len(rows)
	if h == 0 || len(rows[0]) == 0 {
		return nil, fmt.Errorf("a grid needs at least 1 row and 1 column")
	}
	w := len(rows[0])
	if err := gridDimsError(w, h); err != nil {
		return nil, err
	}
	elems := make([]Value, 0, w*h)
	for i, row := range rows {
		if len(row) != w {
			return nil, fmt.Errorf("grid row %d has %d columns, expected %d", i+1, len(row), w)
		}
		for _, v := range row {
			elems = append(elems, instantiateRecordValue(v))
		}
	}
	return &GridValue{ElemType: elemType, Width: w, Height: h, Cells: NewSequence(elemType, elems...)}, nil
}

// Len returns the total number of cells (Width * Height).
func (g *GridValue) Len() int { return g.Width * g.Height }

func (g *GridValue) inBounds(x, y int) bool {
	return x >= 1 && x <= g.Width && y >= 1 && y <= g.Height
}

func (g *GridValue) index(x, y int) int { return (y-1)*g.Width + (x - 1) }

// At returns the cell at 1-based (x, y); ok is false when out of bounds.
func (g *GridValue) At(x, y int) (Value, bool) {
	if !g.inBounds(x, y) {
		return nil, false
	}
	return g.Cells.At(g.index(x, y)), true
}

// Set returns a new grid with (x, y) replaced; ok is false when out of bounds.
func (g *GridValue) Set(x, y int, val Value) (*GridValue, bool) {
	if !g.inBounds(x, y) {
		return nil, false
	}
	return &GridValue{ElemType: g.ElemType, Width: g.Width, Height: g.Height, Cells: g.Cells.Set(g.index(x, y), val)}, true
}

// ForEachRowMajor visits cells with y = 1..Height (outer) and x = 1..Width (inner).
func (g *GridValue) ForEachRowMajor(fn func(x, y int, v Value) bool) {
	g.Cells.ForEach(func(i int, v Value) bool {
		return fn(i%g.Width+1, i/g.Width+1, v)
	})
}

// CountOf counts cells equal to item.
func (g *GridValue) CountOf(item Value) int {
	n := 0
	g.Cells.ForEach(func(_ int, v Value) bool {
		if ValuesEqual(v, item) {
			n++
		}
		return true
	})
	return n
}

// Contains reports whether any cell equals item.
func (g *GridValue) Contains(item Value) bool {
	found := false
	g.Cells.ForEach(func(_ int, v Value) bool {
		if ValuesEqual(v, item) {
			found = true
			return false
		}
		return true
	})
	return found
}

// Equals is structural equality: same dimensions and all cells equal.
func (g *GridValue) Equals(other *GridValue) bool {
	if g == nil || other == nil {
		return g == other
	}
	if g.Width != other.Width || g.Height != other.Height {
		return false
	}
	return ValuesEqual(g.Cells, other.Cells)
}

// ToBag returns all cell values as a bag.
func (g *GridValue) ToBag() *BagValue { return NewBag(g.ElemType, g.Cells.ToSlice()...) }

// ToSet returns the deduplicated cell values as a set.
func (g *GridValue) ToSet() *SetValue { return NewSet(g.ElemType, g.Cells.ToSlice()...) }

// firstNonHashable returns the first cell value that cannot be stored in a set or bag.
func (g *GridValue) firstNonHashable() Value {
	var bad Value
	g.Cells.ForEach(func(_ int, v Value) bool {
		if !isHashableRuntimeValue(v) {
			bad = v
			return false
		}
		return true
	})
	return bad
}
