package jsv

import (
	"testing"

	"github.com/zsz1210/workkeel/internal/nodeanswer"
)

// nodeAnswer returns Node's stored answer to a snippet; see package
// nodeanswer. A missing answer fails the test.
func nodeAnswer(t *testing.T, script string, stdin []byte, tz string) []byte {
	t.Helper()
	return nodeanswer.Answer(t, script, stdin, tz)
}
