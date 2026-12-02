package native

// Exported hooks for the command tests' script helpers
// (cmd/workkeel/helpers_*_test.go). The workkeel command does not use them.

// MutationLockPath is the project mutation lock file of the project at
// target, the path every Workkeel write locks. It is exported for the
// command tests, whose script helpers locate and hold the lock.
func MutationLockPath(target string) (string, error) { return projectMutationLockPath(target) }

// HoldMutationLock runs fn while it holds the project mutation lock of the
// project at target, as a Workkeel write does. It is exported for the
// command tests, whose script helpers hold the lock while a command runs.
func HoldMutationLock(target string, fn func() error) error {
	_, err := withProjectMutationLock(target, func() (struct{}, error) { return struct{}{}, fn() })
	return err
}

// RiskPatternSupported reports whether pattern is a risk_paths pattern
// Workkeel 3 matches itself (the grammar in riskglob.go). It is exported for
// the command tests' script helpers, which stand in for the patterns that
// only Node 2.x accepted when they rebuild what Node stored.
func RiskPatternSupported(pattern string) bool {
	_, err := compileRiskRule("high", pattern)
	return err == nil
}
