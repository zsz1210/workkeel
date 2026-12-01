package native

// RiskPatternSupported reports whether pattern is a risk_paths pattern
// Workkeel 3 matches itself (the grammar in riskglob.go). It is exported for
// the command tests' script helpers, which stand in for the patterns that
// only Node 2.x accepted when they rebuild what Node stored.
func RiskPatternSupported(pattern string) bool {
	_, err := compileRiskRule("high", pattern)
	return err == nil
}
