package ease

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSwarmLoopParallelOrderingGuardsAndIO(t *testing.T) {
	t.Run("parallel execution with inverse latencies preserves 0..N-1 order and say output", func(t *testing.T) {
		var inflight atomic.Int64
		var maxInflight atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cur := inflight.Add(1)
			for {
				prev := maxInflight.Load()
				if cur <= prev || maxInflight.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer inflight.Add(-1)

			id := strings.TrimPrefix(r.URL.Path, "/item/")
			switch id {
			case "0":
				time.Sleep(45 * time.Millisecond)
			case "1":
				time.Sleep(25 * time.Millisecond)
			case "2":
				time.Sleep(10 * time.Millisecond)
			default:
				time.Sleep(2 * time.Millisecond)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id": %s, "val": %d}`, id, len(id)*10)
		}))
		defer srv.Close()

		src := fmt.Sprintf(`
import network

def ItemResp
  id  = 0
  val = 0
end

to fetch_item idx client returns ItemResp
  say "say:{idx}"
  raw = network:fetch client "/item/{idx}"
  parsed = raw as json
  -> parsed as ItemResp
end

to start
    client = network.network with url = %q, timeout = 5
    items = swarm for each in range 0 3 -> fetch_item it client
    say "count={size items}"
    say "ids={(first items).id},{(get items 2).id},{(get items 3).id},{(get items 4).id}"
end
start
`, srv.URL)

		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("EvalProgram failed: %v", err)
		}
		if maxInflight.Load() < 2 {
			t.Fatalf("expected concurrent HTTP requests in swarm loop, got maxInflight=%d", maxInflight.Load())
		}
		want := "say:0\nsay:1\nsay:2\nsay:3\ncount=4\nids=0,1,2,3\n"
		if out.String() != want {
			t.Fatalf("unexpected ordered output:\ngot:\n%q\nwant:\n%q", out.String(), want)
		}
	})

	t.Run("check guards, implicit return in to, nested swarm, inner sequential loop, and empty/single fast paths", func(t *testing.T) {
		src := `
def Order
  id     = 0
  amount = 0
end

to shipping_cost order returns number
  if order.amount >= 50 -> 0
  if order.amount <= 0  -> -1
  -> 5.90
end

to calc_shipping orders returns sequence of number
  res = swarm for each in orders -> shipping_cost it
  -> res
end

to nested_sum_item n returns number
  row = swarm for each in range 1 3 -> it * 10
  -> sum row + n
end

to nested_sums n returns sequence of number
  res = swarm for each in range 1 n -> nested_sum_item it
  -> res
end

to inner_seq_item limit returns number
  acc = 0
  for each in range 1 limit
    if it > 3 -> stop
    acc = acc + it
  end
  -> acc
end

to inner_seq_loop items returns sequence of number
  res = swarm for each in items -> inner_seq_item it
  -> res
end

to map_seven x returns number
  if x is 7 -> 70
  -> 0
end

test "guards, nesting, and fast paths"
  orders = sequence of Order with
    id = 1, amount = 20
    id = 2, amount = 75
    id = 3, amount = 50
  end
  costs = calc_shipping orders
  expect costs is sequence 5.9, 0, 0

  # Parenthesized expression + filter
  big = filter (swarm for each in range 1 5 -> it * it) where it > 10
  expect big is sequence 16, 25

  # Empty and single-element fast paths
  empty_res = swarm for each in (sequence of number) -> it + 1
  expect size empty_res is 0

  one_res = swarm for each in (sequence 7) -> map_seven it
  expect one_res is sequence 70

  expect nested_sums 2 is sequence 61, 62
  expect inner_seq_loop (sequence 2, 5) is sequence 3, 6
end
`
		report, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if report.Failed != 0 || report.Passed != 6 {
			t.Fatalf("unexpected check report: %+v", report)
		}
	})

	t.Run("deterministic error reports smallest failing it.index", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := strings.TrimPrefix(r.URL.Path, "/")
			if id == "2" {
				time.Sleep(35 * time.Millisecond)
			}
			fmt.Fprint(w, id)
		}))
		defer srv.Close()

		src := fmt.Sprintf(`
import network
to fetch_and_check idx cl returns text
  txt = network:fetch cl "/{idx}"
  if txt is "4"
    bad4 = "err-at-4" as number
    -> "{bad4}"
  end
  if txt is "2"
    bad2 = "err-at-2" as number
    -> "{bad2}"
  end
  -> txt as text
end
to start
    client = network.network with url = %q, timeout = 5
    res = swarm for each in range 0 5 -> fetch_and_check it client
    say size res
end
start
`, srv.URL)
		_, err := EvalProgram(src, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "err-at-2") {
			t.Fatalf("expected deterministic error from smallest index (err-at-2), got: %v", err)
		}
	})

	t.Run("race detector stress test with append, frozen outer list, records, with, json, and functions", func(t *testing.T) {
		src := `
def Point
  x = 0
  label = ""
end

to transform n base_list returns Point
  xs = append base_list n
  p = Point with x = sum xs, label = "n={n}"
  raw = p as json
  parsed = raw as json
  -> parsed as Point
end

to step_point n base_list returns Point
  local_xs = append base_list n
  if n % 2 is 0 -> transform n local_xs
  -> Point with x = n, label = "odd"
end

to start
    shared = sequence 10, 20
    out = swarm for each in range 1 200 -> step_point it shared
    say "{size out}|{(first out).x}|{(get out 2).label}|{size shared}"
end

start
`
		var out bytes.Buffer
		if _, err := EvalProgram(src, &out); err != nil {
			t.Fatalf("stress EvalProgram failed: %v", err)
		}
		if out.String() != "200|1|n=2|2\n" {
			t.Fatalf("unexpected stress output: %q", out.String())
		}
	})
}

func TestSwarmLoopStaticAndRuntimeErrors(t *testing.T) {
	errorCases := []struct {
		name    string
		src     string
		wantSub string
	}{
		{
			name:    "unbounded swarm loop rejected",
			src:     "xs = swarm for each -> 1\n",
			wantSub: "Expected 'in' after 'swarm for each'",
		},
		{
			name:    "bare swarm loop as function arg rejected",
			src:     "total = sum swarm for each in range 1 5 -> it\n",
			wantSub: "Wrap 'swarm for each in ... -> <expr>' in parentheses",
		},
		{
			name:    "multiline swarm block rejected",
			src:     "xs = swarm for each in range 1 3\n  -> it * 2\nend\n",
			wantSub: "Multi-line 'swarm for each in ... end' blocks are not supported",
		},
		{
			name:    "newline after arrow in swarm projection rejected with hint",
			src:     "xs = swarm for each in range 1 3 ->\n  it * 2\nend\n",
			wantSub: "Single-line projection 'swarm for each in ... -> <expr>' cannot span multiple lines or end with 'end'",
		},
		{
			name:    "newline after arrow in for projection rejected with hint",
			src:     "xs = for each in range 1 3 ->\n  it * 2\nend\n",
			wantSub: "Single-line projection 'for each in ... -> <expr>' cannot span multiple lines or end with 'end'",
		},
		{
			name:    "statement form swarm rejected",
			src:     "swarm for each in range 1 3 -> it\n",
			wantSub: "'swarm for each in' is a projection expression, not a statement",
		},
		{
			name:    "ask inside swarm projection rejected statically",
			src:     "xs = swarm for each in range 1 3 -> ask \"name?\"\n",
			wantSub: "'ask' cannot be used inside 'swarm loop'",
		},
		{
			name:    "transitive ask inside swarm helper rejected statically",
			src:     "to ask_it x returns text\n  -> (ask \"name?\") as text\nend\nxs = swarm for each in range 1 3 -> ask_it it\n",
			wantSub: "because it uses 'ask'",
		},
		{
			name:    "transitive system:exit inside swarm helper rejected statically",
			src:     "import system\nto exit_it x returns number\n  system:exit 1\n  -> x\nend\nxs = swarm for each in range 1 3 -> exit_it it\n",
			wantSub: "because it uses 'system:exit'",
		},
		{
			name:    "condition returned in swarm loop rejected",
			src:     "xs = swarm for each in range 1 3 -> it > 1\n",
			wantSub: "Conditions cannot be stored or printed",
		},
		{
			name: "downstream inferred record field check",
			src: `
def Item
  code = 0
end
res = swarm for each in range 1 3 -> Item with code = it
bad = filter res where it.missing is 1
`,
			wantSub: `Item has no field "missing"`,
		},
		{
			name: "downstream inferred text list rejected by sum",
			src: `
res = swarm for each in range 1 3 -> "{it}"
s = sum res
`,
			wantSub: "sum requires a list of numbers",
		},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.src
			if tc.name == "statement form swarm rejected" {
				src = "to start\n    " + strings.TrimSpace(src) + "\nend\n"
			} else if strings.Contains(src, "def Item") {
				idx := strings.Index(src, "\nend\n")
				src = src[:idx+5] + "to start\n    " + strings.ReplaceAll(strings.TrimSpace(src[idx+5:]), "\n", "\n    ") + "\nend\n"
			} else if strings.Contains(src, "\nend\n") {
				idx := strings.Index(src, "\nend\n")
				src = src[:idx+5] + "to start\n    " + strings.ReplaceAll(strings.TrimSpace(src[idx+5:]), "\n", "\n    ") + "\nend\n"
			} else {
				src = "to start\n    " + strings.ReplaceAll(strings.TrimSpace(src), "\n", "\n    ") + "\nend\n"
			}
			_, err := ParseProgram(src)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("expected error containing %q, got:\n%v", tc.wantSub, err)
			}
		})
	}

	// Dynamic mixed return types via untyped helper
	dynMixed := `
def NumOrText = number | text
to id_or_text x returns NumOrText
  if x is 1 -> 10
  -> "two"
end
to start
    res = swarm for each in range 1 2 -> id_or_text it
    say size res
end
start
`
	if _, err := EvalProgram(dynMixed, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "Mixed result types in 'swarm loop'") {
		t.Fatalf("expected runtime mixed result type error, got: %v", err)
	}
}
