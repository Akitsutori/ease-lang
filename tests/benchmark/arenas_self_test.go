package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func buildEaseTestBinary(t *testing.T) string {
	t.Helper()
	exeName := "ease"
	if runtime.GOOS == "windows" {
		exeName = "ease.exe"
	}
	outPath := filepath.Join(t.TempDir(), exeName)
	cmd := exec.Command("go", "build", "-o", outPath, "../../cmd/ease")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("failed to build ease binary: %v\n%s", err, string(out))
	}
	return outPath
}

func TestZeroHintArenas09To14ReferenceSolutions(t *testing.T) {
	easeExe := buildEaseTestBinary(t)

	cases := []struct {
		name string
		code string
	}{
		{
			name: "09_aoc_list_reconcile",
			code: `to split_non_empty line returns sequence of text
    parts = split line " "
    -> filter parts where (trim it) is not ""
end

to parse_columns raw_text returns map of sequence of number by text
    normalized = replace (replace raw_text "\r\n" "\n") "\t" " "
    lines = split normalized "\n"
    left = sequence of number
    right = sequence of number
    loop over lines
        tokens = split_non_empty it
        if size tokens >= 2
            a = (trim (get tokens 1)) as number or 0
            b = (trim (get tokens 2)) as number or 0
            left = append left a
            right = append right b
        end
    end
    res = map of sequence of number by text with
        "left" -> left
        "right" -> right
    end
    -> res
end

to total_distance raw_text returns number
    cols = parse_columns raw_text
    sl = sort (get cols "left")
    sr = sort (get cols "right")
    total = 0
    loop over sl
        total = total + (abs (it - (get sr it.index)))
    end
    -> total
end

to similarity_score raw_text returns number
    cols = parse_columns raw_text
    counts = (get cols "right") as bag
    score = 0
    loop over (get cols "left")
        score = score + it * (count counts it)
    end
    -> score
end
`,
		},
		{
			name: "10_log_ledger_rollup",
			code: `def AccountRow
    account = ""
    balance = 0
end

def LedgerSummary
    total_balance = 0
    account_count = 0
    flagged = sequence of text
end

def TxDelta
    acct = ""
    delta = 0
end

to split_tokens line returns sequence of text
    parts = split line " "
    -> filter parts where (trim it) is not ""
end

to parse_line_deltas ln returns sequence of TxDelta
    t = trim ln
    if t is "" or (first t) is "#"
        -> sequence of TxDelta
    end
    toks = split_tokens t
    if size toks < 3
        -> sequence of TxDelta
    end
    cmd = get toks 1
    if cmd is "DEPOSIT"
        amt = (get toks 3) as number or -999999999
        if amt is not -999999999
            -> sequence (TxDelta with acct = (get toks 2), delta = amt)
        end
        -> sequence of TxDelta
    end
    if cmd is "WITHDRAW"
        amt = (get toks 3) as number or -999999999
        if amt is not -999999999
            -> sequence (TxDelta with acct = (get toks 2), delta = (0 - amt))
        end
        -> sequence of TxDelta
    end
    if cmd is "TRANSFER" and size toks >= 4
        amt = (get toks 4) as number or -999999999
        if amt is not -999999999
            -> sequence (TxDelta with acct = (get toks 2), delta = (0 - amt)), (TxDelta with acct = (get toks 3), delta = amt)
        end
    end
    -> sequence of TxDelta
end

to compute_balances log_text returns map of number by text
    normalized = replace log_text "\r\n" "\n"
    lines = split normalized "\n"
    bal = map of number by text
    loop over lines
        deltas = parse_line_deltas it
        loop over deltas
            if contains (keys bal) it.acct
                prev = get bal it.acct or 0
                bal = update bal it.acct (prev + it.delta)
            else
                bal = insert bal it.acct it.delta
            end
        end
    end
    -> bal
end

to top_accounts balances min_balance returns sequence of AccountRow
    entries = filter (loop over balances -> AccountRow with account = it.key, balance = it.value) where it.balance >= min_balance
    -> sort entries by -it.balance, it.account
end

to rollup_summary log_text min_balance returns LedgerSummary
    bal = compute_balances log_text
    total = sum (bal as bag)
    cnt = size bal
    top = top_accounts bal min_balance
    flagged = loop over top -> it.account
    -> LedgerSummary with total_balance = total, account_count = cnt, flagged = flagged
end
`,
		},
		{
			name: "11_grid_neighbor_sim",
			code: `to parse_grid raw_text returns grid of number
    normalized = replace raw_text "\r\n" "\n"
    lines = filter (split normalized "\n") where (trim it) is not ""
    h = size lines
    w = 0
    if h > 0
        w = size (trim (get lines 1))
    end
    g = grid w h of number
    if h is 0 or w is 0
        -> g
    end
    loop over (range 1 h)
        y = it
        row_str = trim (get lines y)
        loop over (range 1 w)
            x = it
            if (get row_str x) is "#"
                g = update g x y 1
            end
        end
    end
    -> g
end

to count_neighbors g x y returns number
    total = 0
    loop over (range -1 1)
        dy = it
        ny = y + dy
        loop over (range -1 1)
            dx = it
            nx = x + dx
            if not (dx is 0 and dy is 0)
                total = total + (get g nx ny or 0)
            end
        end
    end
    -> total
end

to next_cell cur n returns number
    if cur is 1
        if n is 2 or n is 3
            -> 1
        end
        -> 0
    end
    if n is 3
        -> 1
    end
    -> 0
end

to step_grid g steps returns grid of number
    if steps <= 0
        -> g
    end
    cur = g
    loop over (range 1 steps)
        prev = cur
        cur = loop over prev -> next_cell it.value (count_neighbors prev it.x it.y)
    end
    -> cur
end

to live_count g returns number
    -> sum g
end
`,
		},
		{
			name: "12_cli_csv_and_system",
			code: `import system

def CsvRow
    item = ""
    category = ""
    amount = ""
end

def ReportRow
    category = ""
    total = 0
end

def ByteReport
    status = "missing"
    byte_count = 0
    first_byte = -1
end

def SysSnap
    env_val = ""
    arg_count = 0
    ok_code = 0
end

to add_cat_amount totals cat amt returns map of number by text
    if contains (keys totals) cat
        prev = get totals cat or 0
        -> update totals cat (prev + amt)
    end
    -> insert totals cat amt
end

to summarize_csv csv_path min_amount returns map of number by text
    raw = system:load csv_path as text or ""
    totals = map of number by text
    if (trim raw) is ""
        -> totals
    end
    rows = system:load csv_path as csv
    loop over rows
        amt = (get it "amount" or "0") as number or 0
        if amt >= min_amount
            cat = get it "category" or ""
            totals = add_cat_amount totals cat amt
        end
    end
    -> totals
end

to export_report_csv out_path totals returns number
    rows = sort (loop over totals -> ReportRow with category = it.key, total = it.value) by it.category
    system:save out_path rows as csv
    -> size rows
end

to load_text_or_default path fallback_text returns text
    -> system:load path as text or fallback_text
end

to inspect_bytes path returns ByteReport
    raw_ok = system:load path as text or "__MISSING__"
    if raw_ok is "__MISSING__"
        -> ByteReport with status = "missing", byte_count = 0, first_byte = -1
    end
    data = system:load path as bytes or sequence of number
    if size data is 0
        -> ByteReport with status = "ok", byte_count = 0, first_byte = -1
    end
    -> ByteReport with status = "ok", byte_count = size data, first_byte = first data
end

to system_snapshot env_key default_val returns SysSnap
    ev = get system.environment env_key or default_val
    if ev is ""
        ev = default_val
    end
    -> SysSnap with env_val = ev, arg_count = size system.arguments, ok_code = system.ok
end

to run_command_capture prog args_list returns text
    cmd = system.command with program = prog, args = args_list
    res = system:run cmd
    -> "{res.code}:{trim res.stdout}"
end

to cleanup_file path
    system:remove path
end
`,
		},
		{
			name: "13_http_inbox_microservice",
			code: `import network

to batch_echo items returns sequence of text
    if size items is 0
        -> sequence of text
    end
    res = swarm over items -> "ok:{it}"
    -> res
end

to handle_one req
    body = match "{req.method} {req.path}"
        "GET /ping"   -> "pong"
        "GET /status" -> '{"status":"healthy","mode":"bench"}'
        "POST /echo"  -> "posted:{req.body}"
        else          -> "__404__"
    end
    if body is "__404__"
        network:reply_text req 404 "missing"
    else
        network:reply_text req 200 body
    end
end

to serve_loop requests
    loop
        req = take requests
        spawn handle_one req
    end
end

to probe_routes payload extra_path returns text
    requests = inbox of network.http_request
    port = network:serve_http 0 requests
    spawn serve_loop requests

    client = network.network with url = "http://127.0.0.1:{port}"
    r_ping = network:fetch client "/ping"
    r_status = network:fetch client "/status"
    r_post = network:send client "/echo" payload
    r_extra = network:fetch client extra_path

    close requests
    -> "{r_ping}|{r_status}|{r_post}|{r_extra}"
end
`,
		},
		{
			name: "14_game_scene_synth_random",
			code: `import "./palette.ease" as pal
import screen
import synth
import random

def RollResult
    rolled = 0
    chosen = ""
    shuffled = sequence of text
    badge = ""
end

to roll_and_pick sides items returns RollResult
    r = random:roll 1 sides
    c = random:pick items
    shuf = random:shuffle items
    b = pal:make_label_text c r
    -> RollResult with rolled = r, chosen = c, shuffled = shuf, badge = b
end

to build_preview_scene title_text returns screen.Scene
    bx = screen.Box with x = 10, y = 10, width = 40, height = 20, color = pal.Theme.accent, style = "solid"
    cr = screen.Circle with x = 80, y = 40, size = 12, color = pal.Theme.accent, style = "solid"
    p0 = screen.Point2D with x = 0, y = 0
    p1 = screen.Point2D with x = 100, y = 100
    ln = screen.Line with start = p0, finish = p1, width = 2, color = pal.Theme.accent
    ta = screen.Point2D with x = 120, y = 20
    tb = screen.Point2D with x = 140, y = 60
    tc = screen.Point2D with x = 100, y = 60
    tr = screen.Triangle with start = ta, middle = tb, finish = tc, color = pal.Theme.accent, style = "solid"
    lb = screen.Label with x = 10, y = 150, content = title_text, size = 16, color = "#FFFFFF"
    -> screen.Scene with background = pal.Theme.bg, boxes = (sequence bx), circles = (sequence cr), lines = (sequence ln), triangles = (sequence tr), labels = (sequence lb)
end

to render_preview_frame title_text returns text
    cfg = screen.Screen with title = title_text, width = 320, height = 200, fps = 60
    events = inbox of screen.Event
    screen:open cfg events
    sc = build_preview_scene title_text
    st = screen:present cfg sc
    close events
    -> st.status as text
end

to play_chime tempo returns number
    notes = sequence pal.theme.note_c4, pal.theme.note_e4, pal.theme.note_g4
    mel = synth.melody with notes = notes, bpm = tempo, wave = "triangle", repeat = "once"
    synth:play mel
    synth:stop
    -> size notes
end
`,
		},
	}

	tmpSubs := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			subPath := filepath.Join(tmpSubs, tc.name+".ease")
			if err := os.WriteFile(subPath, []byte(tc.code), 0644); err != nil {
				t.Fatalf("write submission: %v", err)
			}
			hiddenDir := filepath.Join("hidden", tc.name)
			rep := gradeCodingArena(easeExe, hiddenDir, subPath, tc.name)
			if !rep.CheckPass {
				t.Fatalf("%s CheckPass=false: %s", tc.name, rep.ErrorMsg)
			}
			if !rep.TestPass {
				t.Fatalf("%s TestPass=false: %s", tc.name, rep.ErrorMsg)
			}
			if rep.IdiomScore != 100 {
				t.Fatalf("%s IdiomScore=%d (want 100), notes=%v", tc.name, rep.IdiomScore, rep.Notes)
			}
		})
	}
}
