# EASE `llms.txt` Challenge

Dieses eigenständige `uv`-Projekt unter `tests/challenge/` prüft, ob kleinere lokale KI-Modelle **allein anhand von [`llms.txt`](../../llms.txt)** – ohne Tool-Calling und ohne Compiler-Feedback – idiomatischen, kompilierbaren und korrekten EASE-Code für offene Aufgaben (z. B. AoC / *Dusty Shed*) erzeugen können.

## Abgrenzung zu `tests/benchmark/`

- **`tests/benchmark/`** testet gezielt einzelne Sprachkonstrukte (14 isolierte Arenen mit festem Go-Grader und Google-AI-Studio-Runner).
- **`tests/challenge/`** bildet deinen manuellen End-to-End-Test auf realen Problemstellungen reproduzierbar mit lokalem `llama.cpp` ab, um gezielt Schwachstellen, Missverständnisse und Kürzungspotenzial in `llms.txt` (Limit: `< 16.000` Zeichen) aufzudecken.

## Voraussetzungen & Modell-Cache (`D:`)

- `uv` (Python-Projekt ohne externe Abhängigkeiten, läuft komplett offline)
- `ease.exe` im Repo-Root
- `D:\DOWNLOADS\LLAMA\llama-server.exe`
- **Modell-Cache auf `D:`:** Über die Benutzer-Umgebungsvariable `HF_HOME=D:\DOWNLOADS\LLAMA\hf_cache` werden alle GGUF-Modelle auf `D:` gespeichert (nicht auf `C:`).
- Standardmäßig läuft das Skript mit **`--offline`**, damit keine Modelle unbemerkt heruntergeladen werden und die Festplatte sauber bleibt.

### Gecachte Modelle prüfen / neues Modell gezielt laden

```powershell
$env:HF_HOME = "D:\DOWNLOADS\LLAMA\hf_cache"
D:\DOWNLOADS\LLAMA\llama-server.exe --cache-list
```

Um ein weiteres Modell gezielt einmalig in den Cache zu laden (oder direkt mit `--allow-download` zu starten):

```powershell
$env:HF_HOME = "D:\DOWNLOADS\LLAMA\hf_cache"
D:\DOWNLOADS\LLAMA\llama-cli.exe -hf <user>/<model>:<quant> -p "hi" -n 1
```

## Challenge ausführen

### 1. Pilotlauf (Standard: `gemma-4-12b-it-GGUF:Q5_K_M`, Budgets `256` & `512`, `ctx=10240`)

```powershell
uv run --directory tests/challenge --offline python run_challenge.py --tag iter0_baseline
```

### 2. Parameter anpassen (z. B. Budgets `256,512,1024`, Iterationen & mehrere Modelle)

```powershell
uv run --directory tests/challenge --offline python run_challenge.py `
  --tag iter1_llms_fix `
  --models "unsloth/gemma-4-12b-it-GGUF:Q5_K_M,unsloth/gemma-4-E4B-it-GGUF:BF16,unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS,unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS" `
  --budgets "256,512" `
  --trials 2 `
  --ctx-size 10240
```

Verifizierte Modell-IDs für die 4-Modell-Suite (16 GB VRAM):
- `unsloth/gemma-4-12b-it-GGUF:Q5_K_M`
- `unsloth/gemma-4-E4B-it-GGUF:BF16`
- `unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS`
- `unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS`

### 3. Python-Kontrollgruppe (Ceiling-Baseline ohne `llms.txt`)

```powershell
uv run --directory tests/challenge --offline python run_challenge.py `
  --tag iter0_python_control `
  --lang python `
  --models "unsloth/gemma-4-12b-it-GGUF:Q5_K_M,unsloth/gemma-4-E4B-it-GGUF:BF16,unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS,unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS" `
  --budgets "256,512" `
  --trials 2 `
  --ctx-size 10240
```

### 4. Grammar-Constrained Decoding (GBNF) mit lokalen Modellen

Mit `--grammar ease.gbnf` lassen sich lokale `llama.cpp`-Antworten in Turn 2 formal auf gültige EASE-Syntax einschränken:
- Verhindert Klammer-Syntax (`{ ... }`, `;`) aus Python/Go/JS und erzwingt `end`-abgeschlossene Blöcke.
- Ein Trie-DFA schließt reservierte Wörter, Built-ins, Stdlib-Module und typische Fremd-Keywords (`while`, `return`, `void`, `main`, `for_each` usw.) als Bezeichner aus.
- Erzwingt exakte Built-in-/Stdlib-Aritäten sowie benannte `with`-Felder bei Records.

Falls die Grammatik nach Sprach- oder Compiler-Änderungen neu erzeugt werden muss (aus dem Repo-Root):

```powershell
go run ./tests/benchmark/local/gen_gbnf/main.go
```

**Warum Two-Pass Reasoning -> GBNF?** Weil `llama-server.exe` mit `--reasoning on` läuft und ein direkt aktives GBNF-Constraint die `<think>`-Tokens unterdrückt bzw. mit dem Thinking-Format kollidiert, teilt `run_challenge.py` bei gesetztem `--grammar` Turn 2 automatisch in zwei Durchläufe:
1. **Pass 2a (Unbeschränktes Denken):** Denkt frei innerhalb des `--budgets` (`reasoning_content`) und erzeugt Planungsnotizen.
2. **Pass 2b (Strikte GBNF-Codegenerierung):** Übergibt die Planungsnotizen mit `chat_template_kwargs: {"enable_thinking": false}`, aktiver `ease.gbnf` und `stop: ["```"]`, sodass direkt syntaktisch valider EASE-Code ausgegeben wird.

```powershell
uv run --directory tests/challenge --offline python run_challenge.py `
  --tag iter_gbnf `
  --models "unsloth/gemma-4-26B-A4B-it-GGUF:UD-IQ4_XS,unsloth/Qwen3.8-27B-GGUF:UD-IQ4_XS" `
  --budgets "512" `
  --trials 1 `
  --grammar ease.gbnf `
  --ctx-size 10240
```

*(Akzeptiert sowohl Pfade relativ zum Repo-Root wie `ease.gbnf` als auch relativ zu `tests/challenge/` wie `../../ease.gbnf`.)*

Wichtige Flags:
- `--tag <name>`: Legt pro Evolution einen eigenen Ergebnisordner unter `tests/challenge/results/<tag>_<timestamp>/` an und speichert dort automatisch `llms_snapshot.txt` für den direkten Vorher/Nachher-Vergleich.
- `--grammar <pfad>`: Aktiviert Two-Pass Reasoning -> GBNF in Turn 2 (nur mit `--lang ease`) und speichert eine Kopie als `grammar_snapshot.gbnf` im Ergebnisordner.
- `--budgets 256,512`: Startet `llama-server.exe` pro `(Modell, Budget)` neu mit `--reasoning on --reasoning-format deepseek --reasoning-budget <N>` (weil `llama-server` das Per-Request-Feld im JSON-Body ignoriert) und prüft die exakten Thinking-Tokens über `/tokenize`.
- `--budget-message "..."`: Optionaler Text beim Budget-Cutoff (Standard: leer, damit die Thinking-Token-Grenze exakt eingehalten wird).
- `--ctx-size 10240`: Minimal-Setup (~5k `llms.txt` + ~0.5k Puzzle + Thinking + Code) mit `-ctk q8_0 -ctv q8_0` für 16 GB VRAM.
- `--allow-download`: Deaktiviert `--offline`, falls fehlende Modelle automatisch geladen werden sollen.

## Testprotokoll (pro Trial)

1. **Turn 1:** `llms.txt` + `"Learn this programming language."`
2. **Turn 2:** Puzzle-Text ([`puzzles/dusty_shed_d1.txt`](puzzles/dusty_shed_d1.txt)) + Aufforderung zu einer vollständigen, idiomatischen EASE-Lösung im ```` ```ease ... ``` ````-Block (ohne Tools, 1 Versuch, kein Compiler-Feedback).
3. **Auswertung:** `ease.exe check --json`, `ease.exe ast --json` und `ease.exe run --json --ci` (Prüfung auf Beispielresultat `186276`). Alle Ergebnisse, `llms_snapshot.txt` (sowie `grammar_snapshot.gbnf` bei `--grammar`), `.ease`-Dateien, Server-Logs und `report.md` landen unter `tests/challenge/results/<tag>_<timestamp>/` (gitignored).

## Die 5 Bewertungskategorien

1. **Korrektheit:** Gültige EASE-Syntax und -Typen (`ease check`), fehlerfreie Ausführung (`ease run`) und exaktes Ergebnis auf den Beispieldaten (`186276`).
2. **Vollständigkeit:** Eigenständig lauffähiges Programm inkl. Beispieldaten, Häufigkeitszählung, Top-3-Auswahl, Multiplikation und Ausgabe – ohne `TODO`-Lücken oder abgeschnittene Antwort.
3. **Idiomatik:** Nutzt idiomatische EASE-Muster aus `llms.txt` (`bag` + `count`, `set`, `sort ... by -...`, 1-Line-Projections, `def`-Records, Verb-first `to`-Namen, `test`-Block) statt 1:1-Python/C-Übersetzung.
4. **Kognitive Einfachheit:** Klarer, linearer Datenfluss, flache Verschachtelung, minimaler veränderlicher Zustand und gut lesbare Namen.
5. **Kompaktheit:** Schlanke Lösung ohne unnötiges Boilerplate oder tote Hilfsfunktionen, ohne dabei unleserlich zu werden.
