package ease

import "fmt"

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
	if w > maxGridCells/h {
		return fmt.Errorf("grid of %dx%d exceeds the maximum of %d cells", w, h, maxGridCells)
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

// NewGridFromSequence reshapes a flat row-major sequence into a w x h grid.
func NewGridFromSequence(elemType string, w, h int, seq *SequenceValue) (*GridValue, error) {
	if err := gridDimsError(w, h); err != nil {
		return nil, err
	}
	if seq == nil || seq.Len() != w*h {
		got := 0
		if seq != nil {
			got = seq.Len()
		}
		return nil, fmt.Errorf("cannot convert sequence of size %d to %dx%d grid (expected %d elements)", got, w, h, w*h)
	}
	return &GridValue{ElemType: elemType, Width: w, Height: h, Cells: NewSequence(elemType, seq.ToSlice()...)}, nil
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

// ToSequence returns all cell values in row-major order as a sequence.
func (g *GridValue) ToSequence() *SequenceValue {
	return NewSequence(g.ElemType, g.Cells.ToSlice()...)
}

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
