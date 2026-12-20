package ease

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestTakeFromClosedEmptyInboxReportsPositionAndWayOut(t *testing.T) {
	src := `to start
    ch = inbox of number
    close ch
    n = take ch
    say n
end
start
`
	_, err := EvalProgram(src, &bytes.Buffer{})
	easeErr, ok := errors.AsType[*EaseError](err)
	if !ok {
		t.Fatalf("expected *EaseError, got %T: %v", err, err)
	}
	if easeErr.Stage != "RuntimeError" {
		t.Errorf("stage = %q, want RuntimeError", easeErr.Stage)
	}
	if easeErr.Line != 4 || easeErr.Col != 9 {
		t.Errorf("position = %d:%d, want 4:9 (the 'take')", easeErr.Line, easeErr.Col)
	}
	if !strings.Contains(easeErr.Message, "closed, empty inbox") {
		t.Errorf("message = %q, want it to name the closed, empty inbox", easeErr.Message)
	}
	if !strings.Contains(easeErr.Hint, "loop") || !strings.Contains(easeErr.Hint, " or ") {
		t.Errorf("hint = %q, want both ways out: 'loop' and a fallback with 'or'", easeErr.Hint)
	}
}

func TestTakeFromClosedEmptyInboxInTestBlockShowsMessageAndHint(t *testing.T) {
	src := `to grab returns number
  ch = inbox of number
  close ch
  x = take ch
  -> x + 1
end

test "take outside loop"
  expect grab is 1
end
`
	report, err := RunChecks(src)
	if err != nil {
		t.Fatalf("RunChecks: %v", err)
	}
	if report.Failed != 1 || len(report.Results) != 1 {
		t.Fatalf("want exactly one failed result, got %+v", report)
	}
	msg := report.Results[0].Message
	if !strings.Contains(msg, "closed, empty inbox") || !strings.Contains(msg, "loop") {
		t.Errorf("message = %q, want the closed-inbox message and its hint", msg)
	}
}

func TestTakeInLoopStillEndsLoopWhenInboxCloses(t *testing.T) {
	src := `to sum_all returns number
    ch = inbox of number
    put ch 2
    put ch 3
    close ch
    total = 0
    loop
        n = take ch
        total = total + n
    end
    -> total
end
say sum_all
`
	var out bytes.Buffer
	if _, err := EvalProgramFromFile(src, "sum_all.ease", &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.TrimSpace(out.String()) != "5" {
		t.Errorf("output = %q, want 5", out.String())
	}
}

func TestTakeDuringShutdownReportsCancelWithWayOut(t *testing.T) {
	ev := NewEvaluator("", nil, &bytes.Buffer{})
	ev.Close()
	env := NewEnv(ev.global)
	env.Define("ch", newInboxValue("number"), false)
	expr := &TakeExpr{Inbox: &IdentExpr{Name: "ch"}}
	expr.Line, expr.Col = 3, 7

	_, err := ev.evalTakeExpr(expr, env)
	easeErr, ok := errors.AsType[*EaseError](err)
	if !ok {
		t.Fatalf("expected *EaseError, got %T: %v", err, err)
	}
	if easeErr.Line != 3 || easeErr.Col != 7 {
		t.Errorf("position = %d:%d, want 3:7", easeErr.Line, easeErr.Col)
	}
	if !strings.Contains(easeErr.Message, "cancelled") {
		t.Errorf("message = %q, want it to say the take was cancelled", easeErr.Message)
	}
	if easeErr.Hint == "" {
		t.Error("hint is empty, want a way out")
	}
}

func TestTakeClosedErrorKeepsLoopSignalWhenCallAddsFileLabel(t *testing.T) {
	ev := newEvaluatorWithOptions("", nil, nil, &bytes.Buffer{}, nil, nil, "dir/worker.ease", nil)
	defer ev.Close()
	take := &TakeExpr{}
	take.Line, take.Col = 2, 5
	err := ev.newTakeClosedError(take)

	labelled := withErrorFile(err, ev.errorFileLabel())
	if !errors.Is(labelled, errTakeClosed) {
		t.Fatalf("errors.Is(labelled, errTakeClosed) = false, want true: %v", labelled)
	}
	easeErr, ok := errors.AsType[*EaseError](labelled)
	if !ok || easeErr.File != "worker.ease" {
		t.Errorf("want *EaseError with File worker.ease, got %T %+v", labelled, easeErr)
	}
}
