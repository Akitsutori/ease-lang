package ease

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPropertyGivenPositiveDomains(t *testing.T) {
	src := `
def Priority = "urgent" | "routine" | "low"
def SmallInt = number >= 1 and <= 5
def Digit = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
def Country = "US" | "DE"
def Tag4 = "{Country}-{Digit: 4}"

def Ticket
  id = SmallInt
  prio = Priority
  tag = Tag4
  note = "ok"
end

test "closed union exhaustive"
  given p is Priority
  expect p is Priority
end

test "tiny integer range exhaustive"
  given n is SmallInt
  expect n >= 1 and n <= 5
end

test "inline constrained number range"
  given x is number >= -1000 and <= 1000
  expect x >= -1000 and x <= 1000
end

test "exclusive and sub-unit number range"
  given r is number > 0 and < 1
  expect r > 0 and r < 1
end

test "text pattern domain"
  given code is Tag4
  expect code is Tag4
end

test "record domain with required and defaulted fields"
  given t is Ticket
  expect t.id >= 1 and t.id <= 5
  expect t.prio is Priority
  expect t.tag is Tag4
end

test "multiple given bindings budgeted"
  given a is number >= -500 and <= 500
  given b is Priority
  given c is Tag4
  expect a >= -500 and a <= 500
  expect b is Priority
  expect c is Tag4
end

test "ordinary example test alongside property tests"
  expect 2 + 3 is 5
end
`
	var trace bytes.Buffer
	rep, err := RunChecksWithTrace(src, &trace)
	if err != nil {
		t.Fatalf("RunChecksWithTrace failed: %v", err)
	}
	if rep.Failed != 0 {
		t.Fatalf("expected 0 failures, got %d: %+v", rep.Failed, rep.Results)
	}
	// 1 + 1 + 1 + 1 + 1 + 3 + 3 + 1 = 12 expect assertions
	if rep.Passed != 12 {
		t.Fatalf("expected 12 passed expect outcomes, got %d", rep.Passed)
	}
	if !strings.Contains(trace.String(), "3 generated case(s)") {
		t.Fatalf("expected Priority to run 3 exhaustive cases, trace:\n%s", trace.String())
	}
	if !strings.Contains(trace.String(), "5 generated case(s)") {
		t.Fatalf("expected SmallInt to run 5 exhaustive cases, trace:\n%s", trace.String())
	}
	if !strings.Contains(trace.String(), "100 generated case(s)") {
		t.Fatalf("expected large multiple-given test to cap at 100 cases, trace:\n%s", trace.String())
	}
}

func TestPropertyASTBoundaryHarvesting(t *testing.T) {
	t.Run("catches_age_18_threshold_in_0_130", func(t *testing.T) {
		src := `
def Age = number >= 0 and <= 130

def Person
  age = Age
end

to classify_buggy p returns text
  if p.age <= 18
    -> "minor"
  end
  -> "adult"
end

test "age 18 must be adult"
  given p is Person
  expect p.age < 18 or (classify_buggy p is "adult")
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 1 {
			t.Fatalf("expected 1 failure catching age=18 off-by-one, got %d", rep.Failed)
		}
		fail := rep.Results[0]
		if !strings.Contains(fail.VarsDetail, "age: 18") {
			t.Fatalf("expected counterexample with age: 18, got %q", fail.VarsDetail)
		}
	})

	t.Run("catches_const_cutoff_in_indirect_helper_and_import", func(t *testing.T) {
		tmp := t.TempDir()
		helperPath := filepath.Join(tmp, "pricing.ease")
		helperSrc := `
def CUTOFF = 10000

to apply_discount amount returns number
  if amount > CUTOFF
    -> amount * 0.9
  end
  -> amount
end
`
		if err := os.WriteFile(helperPath, []byte(helperSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		mainPath := filepath.Join(tmp, "main.ease")
		mainSrc := `
import "./pricing.ease" as pricing

def Amount = number >= 0 and <= 1000000

to compute_total a returns number
  -> pricing:apply_discount a
end

test "cutoff 10000 gets discount"
  given amt is Amount
  expect amt < 10000 or compute_total amt < amt
end
`
		rep, err := RunChecksFromFile(mainSrc, mainPath)
		if err != nil {
			t.Fatalf("RunChecksFromFile failed: %v", err)
		}
		if rep.Failed != 1 {
			t.Fatalf("expected 1 failure at amt=10000, got %d", rep.Failed)
		}
		if rep.Results[0].Given["amt"] != "10000" {
			t.Fatalf("expected shrunk amt=10000, got %+v", rep.Results[0].Given)
		}
	})

	t.Run("harvests_string_literal_and_filters_out_of_bounds_noise", func(t *testing.T) {
		src := `
to check_code s returns text
  if s is "ADMIN"
    -> "forbidden"
  end
  -> "ok"
end

to noisy_bound x returns number
  if x < -500
    -> 0
  end
  -> x
end

test "string harvest catches ADMIN"
  given code is text
  expect check_code code is "ok"
end

test "out of bounds noise filtered"
  given n is number >= 0 and <= 100
  expect noisy_bound n >= 0
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 1 {
			t.Fatalf("expected 1 failure (only string harvest), got %d: %+v", rep.Failed, rep.Results)
		}
		if rep.Results[0].Given["code"] != `"ADMIN"` {
			t.Fatalf("expected ADMIN counterexample, got %+v", rep.Results[0].Given)
		}
	})
}

func TestPropertyShrinking(t *testing.T) {
	t.Run("number_range_shrinks_to_minimal_counterexample", func(t *testing.T) {
		src := `
test "shrinks to 25 while respecting >= 10"
  given x is number >= 10 and <= 1000
  expect x < 25
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 1 {
			t.Fatalf("expected 1 failure, got %d", rep.Failed)
		}
		if rep.Results[0].Given["x"] != "25" {
			t.Fatalf("expected shrunk x=25, got %+v", rep.Results[0].Given)
		}
	})

	t.Run("record_field_shrinks_cleanly", func(t *testing.T) {
		src := `
def Tier = "urgent" | "low"
def Qty = number >= 1 and <= 1000

def Order
  qty = Qty
  tier = Tier
end

test "record shrinks to minimal failing qty and tier"
  given o is Order
  expect not (o.qty > 10 and o.tier is "urgent")
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 1 {
			t.Fatalf("expected 1 failure, got %d", rep.Failed)
		}
		if !strings.Contains(rep.Results[0].VarsDetail, "qty: 11") {
			t.Fatalf("expected shrunk qty: 11, got %q", rep.Results[0].VarsDetail)
		}
	})
}

func TestPropertyNegativeDiagnosticsAndContextualKeyword(t *testing.T) {
	cases := []struct {
		name        string
		src         string
		wantSubstr  string
		wantSuccess bool
	}{
		{
			name: "given_as_variable_outside_test_still_valid",
			src: `
to add_given x returns number
  given = 5
  -> x + given
end

test "ok"
  expect add_given 3 is 8
end
`,
			wantSuccess: true,
		},
		{
			name: "given_at_top_level_rejected",
			src: `
given x is number
`,
			wantSubstr: "only allowed at the top of a 'test' block",
		},
		{
			name: "given_inside_to_rejected",
			src: `
to f
  given x is number
end
`,
			wantSubstr: "only allowed at the top of a 'test' block",
		},
		{
			name: "given_inside_step_rejected",
			src: `
step "s"
  given x is number
  expect 1 is 1
end
`,
			wantSubstr: "only allowed at the top of a 'test' block",
		},
		{
			name: "given_after_expect_rejected",
			src: `
test "order"
  expect 1 is 1
  given x is number
end
`,
			wantSubstr: "must appear at the top of the 'test' block",
		},
		{
			name: "reassign_given_rejected",
			src: `
test "immutable"
  given x is number
  x = 1
  expect x is 1
end
`,
			wantSubstr: "Cannot reassign 'given' test binding",
		},
		{
			name: "unused_given_rejected",
			src: `
test "unused"
  given x is number
  expect 1 is 1
end
`,
			wantSubstr: "never used",
		},
		{
			name: "given_without_expect_rejected",
			src: `
test "no expect"
  given x is number
  y = x + 1
end
`,
			wantSubstr: "has no 'expect' assertions",
		},
		{
			name: "impossible_range_rejected",
			src: `
test "bad range"
  given x is number > 10 and < 5
  expect x > 0
end
`,
			wantSubstr: "Impossible number range",
		},
		{
			name: "duplicate_given_rejected",
			src: `
test "dup"
  given x is number
  given x is text
  expect x is x
end
`,
			wantSubstr: "Duplicate 'given' binding",
		},
		{
			name: "inline_pipe_union_rejected",
			src: `
def A = number >= 1
test "inline union"
  given x is A | text
  expect x is x
end
`,
			wantSubstr: "Inline '|' unions are not allowed",
		},
		{
			name: "inline_text_pattern_rejected",
			src: `
test "inline pattern"
  given x is "{Digit: 4}"
  expect x is x
end
`,
			wantSubstr: "Inline text patterns or literals are not allowed",
		},
		{
			name: "record_with_inbox_rejected",
			src: `
def Worker
  ch = inbox of number
end

test "inbox rec"
  given w is Worker
  expect w is Worker
end
`,
			wantSubstr: "cannot be generated by 'given'",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep, err := RunChecks(tc.src)
			if tc.wantSuccess {
				if err != nil {
					t.Fatalf("expected success, got err: %v", err)
				}
				if rep.Failed != 0 {
					t.Fatalf("expected 0 failures, got %d", rep.Failed)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSubstr)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantSubstr, err)
			}
		})
	}
}

func TestPropertyWasmParityAndLSP(t *testing.T) {
	src := `
def Age = number >= 0 and <= 130

def Person
  age = Age
end

to is_adult p returns number
  if p.age >= 18
    -> 1
  end
  -> 0
end

test "adult boundary"
  given p is Person
  res = is_adult p
  expect p.age < 18 or (res is 1)
end

say is_adult (Person with age = 20)
`
	// 1. WASM compilation succeeds cleanly when given tests are present.
	wasmBytes, err := CompileProgramToWasmForHost(src, "prop_parity.ease")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	stdout, trapped, err := runWasmInProcess(wasmBytes)
	if err != nil || trapped {
		t.Fatalf("runWasmInProcess failed (trapped=%v): %v", trapped, err)
	}
	if strings.TrimSpace(stdout) != "1" {
		t.Fatalf("expected WASM output '1', got %q", stdout)
	}

	// 2. LSP diagnostics, hover, go-to-definition, field completion, and given-type completion.
	diags := DiagnoseSource(src)
	if len(diags) != 0 {
		t.Fatalf("expected 0 LSP diagnostics, got %+v", diags)
	}

	s := NewLSPServer(nil, nil)
	uri := "file:///prop.ease"
	s.setDoc(uri, src)

	// Line 16 (0-indexed): `  res = is_adult p` -> hover on `p` (col 17)
	hov := s.hoverForURI(uri, LSPPosition{Line: 16, Character: 17})
	if hov == nil || !strings.Contains(hov.Contents.Value, "Person") {
		t.Fatalf("expected hover on given 'p' to mention Person, got %+v", hov)
	}

	// Go-to-definition from `p` on line 16 -> `given p is Person` on line 15 (0-indexed)
	defs := s.definitionForURI(uri, LSPPosition{Line: 16, Character: 17})
	if len(defs) == 0 || defs[0].Range.Start.Line != 15 {
		t.Fatalf("expected definition at line 15, got %+v", defs)
	}

	// Field completion on `p.` inside test block
	withDot := strings.Replace(src, "  res = is_adult p", "  res = p.", 1)
	compDot := CompletionItemsForURIAt(uri, withDot, LSPPosition{Line: 16, Character: 10})
	foundAge := false
	for _, item := range compDot {
		if item.Label == "age" {
			foundAge = true
			break
		}
	}
	if !foundAge {
		t.Fatalf("expected field completion 'age' on given record 'p.', got %+v", compDot)
	}

	// Domain type completion after `given x is `
	withGivenIs := strings.Replace(src, "  given p is Person", "  given p is ", 1)
	compType := CompletionItemsForURIAt(uri, withGivenIs, LSPPosition{Line: 15, Character: 13})
	foundPerson := false
	for _, item := range compType {
		if item.Label == "Person" {
			foundPerson = true
			break
		}
	}
	if !foundPerson {
		t.Fatalf("expected type completion 'Person' after 'given p is ', got %+v", compType)
	}
}

func TestPropertyMultiStepBFSAndLoopExpect(t *testing.T) {
	t.Run("order_3_step_shortest_counterexample", func(t *testing.T) {
		src := `
def OrderStatus = "draft" | "paid" | "shipped" | "cancelled"
def OrderAction = "pay" | "ship" | "cancel"

def Order
  status = OrderStatus
end

to handle_order order action returns Order
  if action is "pay" and order.status is "draft"
    -> order with status = "paid"
  end
  if action is "ship" and order.status is "paid"
    -> order with status = "shipped"
  end
  if action is "cancel"
    -> order with status = "cancelled"
  end
  -> order
end

test "shipped order must never transition to cancelled"
  given steps is sequence of OrderAction
  current = Order with status = "draft"
  loop over steps
    before = current
    current = handle_order before it
    expect not (before.status is "shipped" and current.status is "cancelled")
  end
end
`
		var trace bytes.Buffer
		rep, err := RunChecksWithTrace(src, &trace)
		if err != nil {
			t.Fatalf("RunChecksWithTrace failed: %v", err)
		}
		if rep.Failed != 1 {
			t.Fatalf("expected 1 failure, got %d", rep.Failed)
		}
		fail := rep.Results[0]
		if fail.Given["steps"] != `["pay", "ship", "cancel"]` {
			t.Fatalf("expected shortest 3-step counterexample [\"pay\", \"ship\", \"cancel\"], got %q", fail.Given["steps"])
		}
		if !strings.Contains(fail.VarsDetail, "step 3/3") {
			t.Fatalf("expected step 3/3 in VarsDetail, got %q", fail.VarsDetail)
		}
	})

	t.Run("order_fixed_passes_exhaustively_with_pruning", func(t *testing.T) {
		src := `
def OrderStatus = "draft" | "paid" | "shipped" | "cancelled"
def OrderAction = "pay" | "ship" | "cancel"

def Order
  status = OrderStatus
end

to handle_order order action returns Order
  if action is "pay" and order.status is "draft"
    -> order with status = "paid"
  end
  if action is "ship" and order.status is "paid"
    -> order with status = "shipped"
  end
  if action is "cancel" and not (order.status is "shipped")
    -> order with status = "cancelled"
  end
  -> order
end

test "shipped order never cancelled"
  given steps is sequence of OrderAction
  current = Order with status = "draft"
  loop over steps
    before = current
    current = handle_order before it
    expect not (before.status is "shipped" and current.status is "cancelled")
  end
end
`
		var trace bytes.Buffer
		rep, err := RunChecksWithTrace(src, &trace)
		if err != nil {
			t.Fatalf("RunChecksWithTrace failed: %v", err)
		}
		if rep.Failed != 0 || rep.Passed != 1 {
			t.Fatalf("expected 1 pass, 0 fail, got %+v", rep)
		}
		if !strings.Contains(trace.String(), "explored 4 unique state(s), 12 transition(s), 9 pruned") {
			t.Fatalf("expected exhaustive 4-state/12-transition/9-pruned trace, got:\n%s", trace.String())
		}
	})

	t.Run("locker_3_step_buggy_and_fixed", func(t *testing.T) {
		buggySrc := `
def LockerState = "empty" | "reserved" | "loaded" | "collected"
def LockerEvent = "reserve" | "load" | "pickup" | "expire"

def Locker
  state = LockerState
end

to apply_locker_buggy locker event returns Locker
  if event is "reserve" and locker.state is "empty"
    -> locker with state = "reserved"
  end
  if event is "load" and locker.state is "reserved"
    -> locker with state = "loaded"
  end
  if event is "pickup" and locker.state is "loaded"
    -> locker with state = "collected"
  end
  if event is "expire"
    -> locker with state = "empty"
  end
  -> locker
end

test "loaded locker never expires to empty"
  given steps is sequence of LockerEvent
  current = Locker with state = "empty"
  loop over steps
    before = current
    current = apply_locker_buggy before it
    expect not (before.state is "loaded" and current.state is "empty")
  end
end
`
		rep, err := RunChecks(buggySrc)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 1 || rep.Results[0].Given["steps"] != `["reserve", "load", "expire"]` {
			t.Fatalf("expected shortest 3-step locker counterexample, got %+v", rep.Results)
		}
	})

	t.Run("coupled_record_avoids_unreachable_false_positives", func(t *testing.T) {
		src := `
def ShipStatus = "draft" | "shipped"
def ShipEvent = "ship" | "noop"

def Parcel
  status = ShipStatus
  tracking_code = ""
end

to step_parcel p ev returns Parcel
  if ev is "ship" and p.status is "draft"
    -> p with status = "shipped", tracking_code = "TRK-1"
  end
  -> p
end

test "coupled fields hold across all reachable states"
  given steps is sequence of ShipEvent
  p = Parcel with status = "draft"
  loop over steps
    p = step_parcel p it
    expect (p.status is "draft" and p.tracking_code is "") or (p.status is "shipped" and p.tracking_code is "TRK-1")
  end
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 0 || rep.Passed != 1 {
			t.Fatalf("expected 1 pass, 0 fail, got %+v", rep)
		}
	})

	t.Run("post_loop_state_expect_evaluated_at_all_depths", func(t *testing.T) {
		src := `
def Mode = "a" | "b"
def Act = "to_b" | "stay"

to next_mode m act returns Mode
  if act is "to_b"
    -> "b"
  end
  -> m
end

test "post-loop invariant"
  given steps is sequence of Act
  m = "a"
  loop over steps
    m = next_mode m it
  end
  expect m is "a"
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 1 || rep.Results[0].Given["steps"] != `["to_b"]` {
			t.Fatalf("expected shortest 1-step failure [\"to_b\"], got %+v", rep.Results)
		}
	})
}

func TestPropertySequenceFallbacksAndPruningGuards(t *testing.T) {
	t.Run("infinite_sequence_of_number_generation_and_shrinking", func(t *testing.T) {
		src := `
test "sequence of number shrinks"
  given xs is sequence of number
  expect size xs < 2
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 1 {
			t.Fatalf("expected 1 failure, got %d", rep.Failed)
		}
		if !strings.Contains(rep.Results[0].Given["xs"], "[") {
			t.Fatalf("expected sequence counterexample, got %+v", rep.Results[0].Given)
		}
	})

	t.Run("sequence_passed_to_helper_falls_back_cleanly", func(t *testing.T) {
		src := `
def Act = "inc" | "dec"

to net_delta steps returns number
  acc = 0
  loop over steps
    if it is "inc"
      acc = acc + 1
    else
      acc = acc - 1
    end
  end
  -> acc
end

test "helper call sequence"
  given steps is sequence of Act
  expect net_delta steps <= size steps
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 0 || rep.Passed != 1 {
			t.Fatalf("expected 1 pass, 0 fail, got %+v", rep)
		}
	})

	t.Run("auxiliary_counter_still_catches_depth_3_shortest_prefix", func(t *testing.T) {
		src := `
def OrderStatus = "draft" | "paid" | "shipped" | "cancelled"
def OrderAction = "pay" | "ship" | "cancel"

def Order
  status = OrderStatus
end

to handle_order order action returns Order
  if action is "pay" and order.status is "draft"
    -> order with status = "paid"
  end
  if action is "ship" and order.status is "paid"
    -> order with status = "shipped"
  end
  if action is "cancel"
    -> order with status = "cancelled"
  end
  -> order
end

test "auxiliary counter"
  given steps is sequence of OrderAction
  current = Order with status = "draft"
  count_steps = 0
  loop over steps
    count_steps = count_steps + 1
    before = current
    current = handle_order before it
    expect not (before.status is "shipped" and current.status is "cancelled")
  end
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 1 || rep.Results[0].Given["steps"] != `["pay", "ship", "cancel"]` {
			t.Fatalf("expected shortest 3-step failure even with auxiliary counter, got %+v", rep.Results)
		}
	})

	t.Run("auxiliary_counter_budget_trace_note", func(t *testing.T) {
		src := `
def Act = "a" | "b" | "c"

test "auxiliary counter hits budget cleanly"
  given steps is sequence of Act
  n = 0
  loop over steps
    n = n + 1
    expect n > 0
  end
end
`
		var trace bytes.Buffer
		rep, err := RunChecksWithTrace(src, &trace)
		if err != nil {
			t.Fatalf("RunChecksWithTrace failed: %v", err)
		}
		if rep.Failed != 0 || rep.Passed != 1 {
			t.Fatalf("expected 1 pass, 0 fail, got %+v", rep)
		}
		if !strings.Contains(trace.String(), "auxiliary state may vary per step") {
			t.Fatalf("expected auxiliary state trace note, got:\n%s", trace.String())
		}
	})

	t.Run("non_deterministic_call_disables_pruning", func(t *testing.T) {
		src := `
import random
def Act = "a" | "b"

test "random disables pruning"
  given steps is sequence of Act
  x = 0
  loop over steps
    x = random:roll 1 2
    expect x >= 1
  end
end
`
		var trace bytes.Buffer
		rep, err := RunChecksWithTrace(src, &trace)
		if err != nil {
			t.Fatalf("RunChecksWithTrace failed: %v", err)
		}
		if rep.Failed != 0 || rep.Passed != 1 {
			t.Fatalf("expected 1 pass, 0 fail, got %+v", rep)
		}
		if !strings.Contains(trace.String(), "(pruning disabled)") {
			t.Fatalf("expected pruning disabled trace note, got:\n%s", trace.String())
		}
	})

	t.Run("direct_steps_read_inside_loop_falls_back_cleanly", func(t *testing.T) {
		src := `
def Act = "a" | "b"

test "direct steps read"
  given steps is sequence of Act
  loop over steps
    expect size steps >= 1
  end
end
`
		rep, err := RunChecks(src)
		if err != nil {
			t.Fatalf("RunChecks failed: %v", err)
		}
		if rep.Failed != 0 || rep.Passed != 1 {
			t.Fatalf("expected 1 pass, 0 fail, got %+v", rep)
		}
	})
}

func TestPropertySequenceNegativeAndLSPWasm(t *testing.T) {
	negCases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "expect_in_if_inside_loop_over_in_test_rejected",
			src: `
test "bad"
  loop over (sequence 1, 2)
    if it > 0
      expect it > 0
    end
  end
end
`,
			want: "cannot be nested inside control-flow blocks",
		},
		{
			name: "expect_in_loop_over_in_to_rejected",
			src: `
to f xs
  loop over xs
    expect it > 0
  end
end
`,
			want: "'expect' can only be used inside a 'step ... end' or 'test ... end' block",
		},
		{
			name: "sequence_of_inbox_record_rejected",
			src: `
def Worker
  ch = inbox of number
end

test "bad seq"
  given ws is sequence of Worker
  expect size ws >= 0
end
`,
			want: "cannot be generated by 'given'",
		},
		{
			name: "sequence_of_unknown_type_rejected",
			src: `
test "bad seq type"
  given xs is sequence of MissingType
  expect size xs >= 0
end
`,
			want: "Unknown domain type",
		},
		{
			name: "nested_sequence_of_rejected",
			src: `
test "nested seq"
  given xs is sequence of sequence of number
  expect size xs >= 0
end
`,
			want: "Nested 'sequence of' is not supported",
		},
	}

	for _, tc := range negCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RunChecks(tc.src)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}

	// WASM build parity & LSP support for `given steps is sequence of OrderAction`
	src := `
def OrderStatus = "draft" | "paid"
def OrderAction = "pay" | "noop"

def Order
  status = OrderStatus
end

to handle_order order action returns Order
  if action is "pay" and order.status is "draft"
    -> order with status = "paid"
  end
  -> order
end

test "wasm and lsp parity"
  given steps is sequence of OrderAction
  current = Order with status = "draft"
  loop over steps
    current = handle_order current it
    expect current.status is OrderStatus
  end
end

say (handle_order (Order with status = "draft") "pay").status
`
	wasmBytes, err := CompileProgramToWasmForHost(src, "seq_prop_parity.ease")
	if err != nil {
		t.Fatalf("CompileProgramToWasmForHost failed: %v", err)
	}
	stdout, trapped, err := runWasmInProcess(wasmBytes)
	if err != nil || trapped {
		t.Fatalf("runWasmInProcess failed (trapped=%v): %v", trapped, err)
	}
	if strings.TrimSpace(stdout) != "paid" {
		t.Fatalf("expected WASM output 'paid', got %q", stdout)
	}

	if diags := DiagnoseSource(src); len(diags) != 0 {
		t.Fatalf("expected 0 LSP diagnostics, got %+v", diags)
	}

	s := NewLSPServer(nil, nil)
	uri := "file:///seq_prop.ease"
	s.setDoc(uri, src)

	// Line 19 (0-indexed): `    current = handle_order current it` -> hover on `it` (col 35)
	hov := s.hoverForURI(uri, LSPPosition{Line: 19, Character: 35})
	if hov == nil || !strings.Contains(hov.Contents.Value, "OrderAction") {
		t.Fatalf("expected hover on 'it' inside loop over steps to mention OrderAction, got %+v", hov)
	}

	// Completion after `given steps is ` includes `sequence of`
	withGivenIs := strings.Replace(src, "  given steps is sequence of OrderAction", "  given steps is ", 1)
	compIs := CompletionItemsForURIAt(uri, withGivenIs, LSPPosition{Line: 16, Character: 17})
	foundSeqOf := false
	for _, item := range compIs {
		if item.Label == "sequence of" {
			foundSeqOf = true
			break
		}
	}
	if !foundSeqOf {
		t.Fatalf("expected 'sequence of' completion after 'given steps is ', got %+v", compIs)
	}

	// Completion after `given steps is sequence of ` includes `OrderAction`
	withSeqOf := strings.Replace(src, "  given steps is sequence of OrderAction", "  given steps is sequence of ", 1)
	compElem := CompletionItemsForURIAt(uri, withSeqOf, LSPPosition{Line: 16, Character: 29})
	foundAction := false
	for _, item := range compElem {
		if item.Label == "OrderAction" {
			foundAction = true
			break
		}
	}
	if !foundAction {
		t.Fatalf("expected 'OrderAction' completion after 'given steps is sequence of ', got %+v", compElem)
	}
}
