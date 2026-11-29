//go:build !unix

package cli

// terminalForeground keeps SIGINT unforwarded where Unix process groups do
// not exist; os.Process.Signal cannot deliver os.Interrupt there.
func terminalForeground() bool { return true }
