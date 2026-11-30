package native

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A relative target needs the working directory. When getcwd fails,
// parseCommandLine asks for Node (resolvePath), so the parse-error hand-off in
// Run is reachable and stays: Node meets the same missing directory in
// path.resolve and answers with its own error. On Linux getcwd fails for a
// removed directory; on macOS it still returns the old path.
func TestRunWithoutWorkingDirectoryGoesToNode(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("getcwd still succeeds in a removed directory on " + runtime.GOOS)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(gone)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if _, err := parseCommandLine([]string{"status"}); !isNeedNode(err) {
		t.Fatalf("parseCommandLine error %v, want a request for Node", err)
	}
	for _, args := range [][]string{{"status"}, {"foo"}, {"context", "bogus"}, {"task", "bogus", "--id", "x"}} {
		var out, errOut bytes.Buffer
		if code, handled := Run(args, &out, &errOut); handled || out.Len() > 0 || errOut.Len() > 0 {
			t.Errorf("%v: code %d handled %v stdout %q stderr %q, want a silent hand-off", args, code, handled, out.String(), errOut.String())
		}
	}
	// Option errors come before the target is resolved, as in Node.
	var out, errOut bytes.Buffer
	if code, handled := Run([]string{"foo", "--bogus"}, &out, &errOut); !handled || code != 1 || out.Len() > 0 {
		t.Errorf("foo --bogus: code %d handled %v stdout %q", code, handled, out.String())
	}
}
