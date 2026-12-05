package ease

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
