package ease

import (
	"testing"
)

func TestCastSequenceOf(t *testing.T) {
	src := `
def ScoreEntry
  player = "Pilot"
  score = 0
  hits = 0
end

test "as sequence of ScoreEntry from JSON"
  raw = '[{"player":"Ace","score":150,"hits":8},{"player":"Nova","score":90,"hits":5}]'
  entries = raw as json
  parsed = entries as sequence of ScoreEntry
  expect size parsed is 2
  expect (first parsed).player is "Ace"
  expect (first parsed).score is 150
  expect (last parsed).player is "Nova"
end

test "as sequence of scalar types"
  nums = sequence "1", "2", "3"
  parsed_nums = nums as sequence of number
  expect parsed_nums is sequence 1, 2, 3

  strs = sequence 10, 20
  parsed_strs = strs as sequence of text
  expect parsed_strs is sequence "10", "20"
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks failed: %v", err)
	}
	if report.Failed != 0 || report.Passed == 0 {
		t.Fatalf("unexpected test summary: %+v", report)
	}
}

func TestCastSequenceOfRejectsFallback(t *testing.T) {
	src := `
def ScoreEntry
  player = "Pilot"
  score = 0
end

test "reject or fallback"
  xs = sequence
  y = xs as sequence of ScoreEntry or xs
  expect size y is 0
end
`
	_, err := RunChecks(src)
	if err == nil {
		t.Fatal("expected TypeError for 'or' fallback with 'as sequence of ...'")
	}
}
