package main

import (
	"fmt"
	"strings"
)

type workloadSpec struct {
	ID          string
	Description string
	EaseSource  func(wadPath string) string
}

var benchWorkloads = []workloadSpec{
	{
		ID:          "fib35",
		Description: "Recursive Fibonacci fib(35) — pure call overhead & f64 arithmetic",
		EaseSource:  func(_ string) string { return easeFib35 },
	},
	{
		ID:          "grid_simd_project",
		Description: "Two 200x200 numeric grids, 100 iters of SIMD arithmetic + projection",
		EaseSource:  func(_ string) string { return easeGridSIMDProject },
	},
	{
		ID:          "grid_point_updates",
		Description: "100x100 numeric grid with 2,000 individual cell updates",
		EaseSource:  func(_ string) string { return easeGridPointUpdates },
	},
	{
		ID:          "map_lookups",
		Description: "Map of 5,000 text keys with 20,000 deterministic hit/miss lookups",
		EaseSource:  func(_ string) string { return easeMapLookups },
	},
	{
		ID:          "binary_load_4mb",
		Description: "Load 4,196,020-byte synthetic WAD via load-as-bytes & decode header/directory",
		EaseSource:  easeBinaryLoad4MB,
	},
}

const easeFib35 = `to fib n returns number
  if n < 2
    -> n
  end
  -> (fib (n - 1)) + (fib (n - 2))
end

to start
  say fib 35
end

start
`

const easeGridSIMDProject = `to start
  g = grid 200 200 of number with 1
  other = grid 200 200 of number with 2
  i = 0
  loop
    if i >= 100
      -> stop
    end
    tmp = g * 2 + other
    g = loop over tmp -> (it.value % 97) + 1
    i = i + 1
  end
  say sum g
end

start
`

const easeGridPointUpdates = `to start
  g = grid 100 100 of number with 0
  i = 0
  loop
    if i >= 2000
      -> stop
    end
    x = ((i * 37) % 100) + 1
    y = ((i * 73) % 100) + 1
    val = ((i * 17) % 997) + 1
    g = update g x y val
    i = i + 1
  end
  say sum g
end

start
`

const easeMapLookups = `to start
  m = map of number by text
  i = 1
  loop
    if i > 5000
      -> stop
    end
    k = "k_{i}"
    v = (i * 31) % 1000
    m = insert m k v
    i = i + 1
  end
  acc = 0
  j = 1
  loop
    if j > 20000
      -> stop
    end
    idx = ((j * 97) % 6500) + 1
    k = "k_{idx}"
    v = get m k or 0
    acc = acc + v
    j = j + 1
  end
  say acc
end

start
`

func easeBinaryLoad4MB(wadPath string) string {
	escaped := strings.ReplaceAll(wadPath, `\`, `/`)
	return fmt.Sprintf(`import system

def WAD_PATH = "%s"

to u32le data pos returns number
  b0 = get data pos or 0
  b1 = get data (pos + 1) or 0
  b2 = get data (pos + 2) or 0
  b3 = get data (pos + 3) or 0
  -> b0 + b1 * 256 + b2 * 65536 + b3 * 16777216
end

to start
  data = system:load WAD_PATH as bytes or (sequence of number)
  hdr = slice data 1 12
  magic_sum = (get hdr 1 or 0) + (get hdr 2 or 0) + (get hdr 3 or 0) + (get hdr 4 or 0)
  num_lumps = u32le hdr 5
  dir_offset = u32le hdr 9
  acc = magic_sum + num_lumps + dir_offset
  dir_len = num_lumps * 16
  dir_bytes = slice data (dir_offset + 1) (dir_offset + dir_len)
  i = 0
  loop
    if i >= num_lumps
      -> stop
    end
    base = i * 16 + 1
    filepos = u32le dir_bytes base
    lsize = u32le dir_bytes (base + 4)
    name0 = get dir_bytes (base + 8) or 0
    acc = acc + filepos + lsize + name0
    i = i + 1
  end
  say acc
end

start
`, escaped)
}
