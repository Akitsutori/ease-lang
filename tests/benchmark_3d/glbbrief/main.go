package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	inPath := flag.String("glb", "", "path to input .glb file")
	outPath := flag.String("out", "", "optional output markdown path (default stdout)")
	flag.Parse()
	if *inPath == "" {
		fmt.Fprintln(os.Stderr, "usage: glbbrief -glb <path.glb> [-out brief.md]")
		os.Exit(2)
	}
	data, err := os.ReadFile(*inPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read glb: %v\n", err)
		os.Exit(1)
	}
	brief, err := BuildBrief(data, filepath.Base(*inPath))
	if err != nil {
		fmt.Fprintf(os.Stderr, "build brief: %v\n", err)
		os.Exit(1)
	}
	if *outPath == "" {
		fmt.Print(brief)
		return
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*outPath, []byte(brief), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write brief: %v\n", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%d bytes, ~%d tokens)\n", *outPath, len(brief), len(brief)/4)
}
