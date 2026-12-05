package ease

import (
	"encoding/binary"
	"hash/fnv"
	"math"
	"strings"
)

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
