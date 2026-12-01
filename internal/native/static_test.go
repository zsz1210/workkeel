package native

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A relative target needs the working directory. When getcwd fails,
// parseCommandLine stops (resolvePath), and Run prints that as the command's
// error. On Linux getcwd fails for a removed directory; on macOS it still
// returns the old path and the command runs (9a-K1).
func TestRunWithoutWorkingDirectoryStops(t *testing.T) {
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
	if _, err := parseCommandLine([]string{"status"}); !isStop(err) {
		t.Fatalf("parseCommandLine error %v, want a stop", err)
	}
	for _, args := range [][]string{{"status"}, {"foo"}, {"context", "bogus"}, {"task", "bogus", "--id", "x"}} {
		var out, errOut bytes.Buffer
		code := Run(args, &out, &errOut)
		if code != 1 || out.Len() > 0 || !strings.HasPrefix(envelopeMessage(t, errOut.String()), "Cannot read the current working directory: ") {
			t.Errorf("%v: code %d stdout %q stderr %q, want the getcwd error", args, code, out.String(), errOut.String())
		}
	}
	// Option errors come before the target is resolved, as in Node.
	var out, errOut bytes.Buffer
	if code := Run([]string{"foo", "--bogus"}, &out, &errOut); code != 1 || out.Len() > 0 || strings.Contains(errOut.String(), "working directory") {
		t.Errorf("foo --bogus: code %d stdout %q stderr %q", code, out.String(), errOut.String())
	}
}
