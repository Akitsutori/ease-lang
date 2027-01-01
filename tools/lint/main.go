package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kisielk/errcheck/errcheck"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/multichecker"
	"golang.org/x/tools/go/analysis/passes/copylock"
	"golang.org/x/tools/go/analysis/passes/lostcancel"
	"golang.org/x/tools/go/analysis/passes/modernize"
	"golang.org/x/tools/go/analysis/passes/nilness"
	"golang.org/x/tools/go/analysis/passes/scannererr"
	"golang.org/x/tools/go/analysis/passes/shadow"
	"golang.org/x/tools/go/analysis/passes/unusedresult"
	"honnef.co/go/tools/quickfix"
	"honnef.co/go/tools/simple"
	"honnef.co/go/tools/staticcheck"
	"mvdan.cc/unparam/check"
)

func main() {
	var pkgArgs []string
	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]
		if arg == "-tags" && i+1 < len(os.Args) {
			i++
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			pkgArgs = append(pkgArgs, arg)
		}
	}
	if len(pkgArgs) > 0 {
		issues, err := check.UnusedParams(false, false, false, pkgArgs...)
		if err != nil {
			fmt.Fprintf(os.Stderr, "unparam error: %v\n", err)
			os.Exit(1)
		}
		if len(issues) > 0 {
			for _, iss := range issues {
				fmt.Fprintln(os.Stderr, iss)
			}
			os.Exit(1)
		}
	}

	var analyzers []*analysis.Analyzer

	for _, a := range staticcheck.Analyzers {
		analyzers = append(analyzers, a.Analyzer)
	}
	for _, a := range simple.Analyzers {
		analyzers = append(analyzers, a.Analyzer)
	}
	for _, a := range quickfix.Analyzers {
		analyzers = append(analyzers, a.Analyzer)
	}
	for _, a := range modernize.Suite {
		if a.Name == "newexpr" {
			continue
		}
		analyzers = append(analyzers, a)
	}

	analyzers = append(analyzers,
		configureErrcheck(),
		nilness.Analyzer,
		shadow.Analyzer,
		scannererr.Analyzer,
		copylock.Analyzer,
		lostcancel.Analyzer,
		unusedresult.Analyzer,
		cogAnalyzer,
		ifelseAnalyzer,
		softAnalyzer,
		stubAnalyzer,
	)

	multichecker.Main(analyzers...)
}

func configureErrcheck() *analysis.Analyzer {
	const excludes = `fmt.Print
fmt.Printf
fmt.Println
fmt.Fprint
fmt.Fprintf
fmt.Fprintln
(*bytes.Buffer).Write
(*bytes.Buffer).WriteByte
(*bytes.Buffer).WriteRune
(*bytes.Buffer).WriteString
(*strings.Builder).Write
(*strings.Builder).WriteByte
(*strings.Builder).WriteRune
(*strings.Builder).WriteString
`
	exclPath := filepath.Join(os.TempDir(), "ease-errcheck-excludes.txt")
	if err := os.WriteFile(exclPath, []byte(excludes), 0o600); err == nil {
		_ = errcheck.Analyzer.Flags.Set("exclude", exclPath)
	}
	return errcheck.Analyzer
}
