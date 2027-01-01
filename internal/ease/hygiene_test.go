package ease

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHygiene(t *testing.T) {
	f64Files := []string{
		filepath.Join("..", "..", "cmd", "ease-wasm-host", "main.go"),
		filepath.Join("wasm_assets", "ease_host.js"),
		filepath.Join("parity_fuzz_test.go"),
	}
	for _, path := range f64Files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		count := strings.Count(string(data), "f64_to_text")
		if count != 1 {
			t.Fatalf("%s: expected f64_to_text exactly 1 time, found %d", path, count)
		}
	}

	rtData, err := os.ReadFile("wasm_rt.go")
	if err != nil {
		t.Fatalf("read wasm_rt.go: %v", err)
	}
	if strings.Contains(string(rtData), "tryBindAndRecurse") {
		t.Fatalf("wasm_rt.go: expected dead closure tryBindAndRecurse to be removed")
	}
}
