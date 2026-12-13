package main

import (
	"fmt"
	"os"
	"strings"

	"ease-lang/internal/ease"
)

func (c *ciContext) stepLlmsGate() error {
	llmsBytes, err := os.ReadFile("llms.txt")
	if err != nil {
		return fmt.Errorf("read llms.txt: %w", err)
	}
	res := ease.AuditLlmsTxt(string(llmsBytes))
	if res.Chars >= ease.MaxLlmsChars {
		return fmt.Errorf("llms.txt exceeds character budget: %d chars (must be < %d)", res.Chars, ease.MaxLlmsChars)
	}
	if len(res.MissingSymbols) > 0 {
		return fmt.Errorf("llms.txt missing keywords/builtins: %s", strings.Join(res.MissingSymbols, ", "))
	}
	if res.ExampleErr != nil {
		return fmt.Errorf("llms.txt VERIFIED EXAMPLE failed: %w", res.ExampleErr)
	}
	fmt.Printf("  %d/%d chars (< %d); %d/%d keywords/builtins covered; VERIFIED EXAMPLE passed (%d assertions)\n",
		res.Chars, ease.MaxLlmsChars, ease.MaxLlmsChars, res.CoveredCount, res.RequiredCount, res.Assertions)
	return nil
}
