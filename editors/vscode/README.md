# Ease in VS Code

The Ease VS Code extension integrates VS Code with Ease's built-in Language Server (`ease lsp`) and Debug Adapter (`ease dap`):

- **Syntax highlighting** for `.ease` files (keywords, types, `#` comments, numbers, operators, and `{expr}` string interpolation)
- **Live diagnostics & navigation** via `ease lsp` (errors, source spans, hints, hover info, go-to-definition, find references, outline/breadcrumbs for `def` records, unions, `to` functions, and `test` blocks, plus autocomplete)
- **Integrated debugging** via `ease dap` (breakpoints, stepping, scopes/variables inspection, watch evaluation, `stopOnEntry`, and `args` for `system.arguments`)
- **Run & Test** directly in the editor (`Ctrl+F5`, ▶ Run button, or `Ease: Run Tests`)
- **Editor helpers**: `#` comment toggling (`Ctrl+/`), auto-closing quotes/parens, and `to`/`def`/`loop`/`test` → `end` indentation

## Setup

Both the `ease` CLI binary and the prebuilt VS Code extension (`ease-lang-<version>.vsix`) are attached to each [GitHub Release](https://github.com/Akitsutori/ease-lang/releases) (packaged by CI via `go run ./editors/vscode`).

1. **Install the extension (`ease-lang-<version>.vsix`)**:
   - **VS Code UI**: `Ctrl+Shift+X` → **`...`** → **`Install from VSIX...`**
   - **CLI**:
     ```bash
     code --install-extension ease-lang-<version>.vsix
     ```
2. **Provide the `ease` binary**:
   Download `ease` (`ease.exe` on Windows) from [GitHub Releases](https://github.com/Akitsutori/ease-lang/releases) and place it in your `PATH` (or workspace root), or build it locally from the repository root:
   ```bash
   go build -o ease ./cmd/ease
   ```
   *(Windows: `go build -o ease.exe ./cmd/ease`)*

   You can also point VS Code directly to the binary in `settings.json`:
   ```json
   {
     "ease.executablePath": "path/to/ease",
     "ease.serverPath": ""
   }
   ```
   (`ease.serverPath` optionally overrides the binary used for `ease lsp` when `ease.executablePath` is left at its default `"ease"`.)

*(For extension development: open this directory in VS Code and press **F5** to launch an Extension Development Host — no `npm install` required. Package a `.vsix` locally with `go run ./editors/vscode`.)*

## Architecture

- **VS Code Client** ([extension.js](extension.js), [package.json](package.json)): Spawns `ease lsp` and `ease dap` over stdio JSON-RPC / DAP.
- **Language Server** (`internal/ease/lsp.go`, `internal/ease/lsp_nav.go`, `internal/ease/lsp_completion.go`, invoked via `ease lsp` in `cmd/ease/main.go`): Parses, type-checks, and serves diagnostics, hover, navigation, symbols, and completions.
- **Debug Adapter** (`internal/ease/dap.go`, invoked via `ease dap` in `cmd/ease/main.go`): Implements DAP stepping, breakpoints, scopes, and watch evaluation.
- **Grammar, Config & Packager**: [syntaxes/ease.tmLanguage.json](syntaxes/ease.tmLanguage.json), [language-configuration.json](language-configuration.json), and [build_vsix.go](build_vsix.go).
