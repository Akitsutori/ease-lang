package ease

import _ "embed"

//go:embed wasm_assets/index.html
var wasmIndexHTML string

//go:embed wasm_assets/ease_host.js
var wasmHostJS string
