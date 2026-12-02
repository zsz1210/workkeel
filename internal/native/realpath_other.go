//go:build !darwin

package native

// canonicalCase is the identity where file names are case-sensitive.
func canonicalCase(resolved string) string { return resolved }
