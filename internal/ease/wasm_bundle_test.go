package ease

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func TestWasmHostStubGunzip(t *testing.T) {
	want := []byte("ease-wasm-host-stub-payload-0123456789")
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		t.Fatalf("gzip.NewWriterLevel: %v", err)
	}
	if _, wErr := gw.Write(want); wErr != nil {
		t.Fatalf("gzip write: %v", wErr)
	}
	if cErr := gw.Close(); cErr != nil {
		t.Fatalf("gzip close: %v", cErr)
	}

	got, err := gunzipBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("gunzipBytes valid input: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("gunzipBytes mismatch: got %q, want %q", got, want)
	}

	if _, err := gunzipBytes([]byte("not-gzip-data")); err == nil {
		t.Fatalf("expected error for corrupt/uncompressed data, got nil")
	}

	if _, err := gunzipBytes(nil); err == nil {
		t.Fatalf("expected error for empty input, got nil")
	}
	if _, err := gunzipBytes([]byte{}); err == nil {
		t.Fatalf("expected error for empty slice input, got nil")
	}

	if len(embeddedWasmHost) > 0 {
		if len(embeddedWasmHost) < 2 || embeddedWasmHost[0] != 0x1f || embeddedWasmHost[1] != 0x8b {
			t.Fatalf("expected embeddedWasmHost to start with gzip magic bytes 0x1f 0x8b, got %x", embeddedWasmHost[:min(len(embeddedWasmHost), 4)])
		}
		unpacked, err := gunzipBytes(embeddedWasmHost)
		if err != nil {
			t.Fatalf("gunzipBytes(embeddedWasmHost) error: %v", err)
		}
		if len(unpacked) == 0 {
			t.Fatalf("expected non-empty unpacked embeddedWasmHost")
		}
	}
}
