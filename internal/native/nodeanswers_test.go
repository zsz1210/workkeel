package native

import (
	"path/filepath"
	"testing"

	"github.com/zsz1210/workkeel/internal/nodeanswer"
)

// hiddenDir is a directory hidden in the stored Node answers; see
// nodeanswer.Dir.
type hiddenDir = nodeanswer.Dir

// nodeAnswer returns Node's stored answer to a snippet, with the directories
// in dirs and the package directory hidden; see package nodeanswer. A missing
// answer fails the test.
func nodeAnswer(t *testing.T, script string, stdin []byte, tz string, dirs ...hiddenDir) []byte {
	t.Helper()
	return nodeanswer.Answer(t, script, stdin, tz, dirs...)
}

// hasNodeAnswer tells whether an answer is stored for the snippet, input and
// TZ key.
func hasNodeAnswer(t *testing.T, script string, stdin []byte, tz string) bool {
	t.Helper()
	return nodeanswer.Has(t, script, stdin, tz)
}

// A stored answer may name $TEMP_REAL (recorded where the temporary directory
// is a symbolic link, as on macOS); where the path is real already, it shows
// as that path.
func TestDirHiderShowsRealNameForRealPath(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hide, show := nodeanswer.Hider(t, []hiddenDir{{Path: real, Name: "$TEMP"}})
	if got := show.Replace("$TEMP_REAL/a and $TEMP/b"); got != real+"/a and "+real+"/b" {
		t.Fatalf("shown %q", got)
	}
	if got := hide.Replace(real + "/a"); got != "$TEMP/a" {
		t.Fatalf("hidden %q", got)
	}
}
