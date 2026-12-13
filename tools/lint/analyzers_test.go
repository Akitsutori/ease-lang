package main

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

func TestIfElseAnalyzer(t *testing.T) {
	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, ifelseAnalyzer, "ifelsepkg")
}

func TestCogAnalyzerLimitsAndFlatSwitch(t *testing.T) {
	testdata := analysistest.TestData()
	analyzer := newCogAnalyzer(map[string]cogBaseline{})
	analysistest.Run(t, testdata, analyzer, "coglimitspkg")
}

func TestCogAnalyzerBaselinesAndRatchet(t *testing.T) {
	testdata := analysistest.TestData()
	baselines := map[string]cogBaseline{
		"cogbasepkg/cogbase.go:pinnedOK":          {cog: 21, nest: 6},
		"cogbasepkg/cogbase.go:pinnedExceeded":    {cog: 21, nest: 6},
		"cogbasepkg/cogbase.go:pinnedNowFits":     {cog: 21, nest: 6},
		"cogbasepkg/cogbase.go:pinnedImprovedCog": {cog: 75, nest: 4},
		"cogbasepkg/cogbase.go:removedFunc":       {cog: 60, nest: 4},
	}
	analyzer := newCogAnalyzer(baselines)
	analysistest.Run(t, testdata, analyzer, "cogbasepkg")
}
