//go:build embedwasmhost

package ease

import _ "embed"

//go:embed wasm_host_stub.bin.gz
var embeddedWasmHost []byte
