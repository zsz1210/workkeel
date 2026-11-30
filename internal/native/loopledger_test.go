package native

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// The loop ledger stop: ENOENT anywhere on .ai-org/loop/run.json means no
// ledger; every other shape stops, with the message Node prints.
func TestAssertNoLoopLedger(t *testing.T) {
	write := func(t *testing.T, p string, data string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name  string
		setup func(t *testing.T, root string)
		stop  bool
	}{
		{"no .ai-org", func(t *testing.T, root string) {}, false},
		{"no loop directory", func(t *testing.T, root string) {
			write(t, filepath.Join(root, ".ai-org/work-items/x.json"), "{}", 0o644)
		}, false},
		{"an empty loop directory", func(t *testing.T, root string) {
			write(t, filepath.Join(root, ".ai-org/loop/run.json.tmp"), "x", 0o644)
		}, false},
		{"a valid ledger", func(t *testing.T, root string) {
			write(t, filepath.Join(root, ".ai-org/loop/run.json"), `{"value":{"schema_version":"workkeel.loop-run/v1"},"sha256":"0"}`, 0o644)
		}, true},
		{"malformed JSON", func(t *testing.T, root string) { write(t, filepath.Join(root, ".ai-org/loop/run.json"), "{", 0o644) }, true},
		{"not UTF-8", func(t *testing.T, root string) { write(t, filepath.Join(root, ".ai-org/loop/run.json"), "\xff", 0o644) }, true},
		{"a symlink", func(t *testing.T, root string) {
			write(t, filepath.Join(root, "target.json"), "{}", 0o644)
			if err := os.MkdirAll(filepath.Join(root, ".ai-org/loop"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../../target.json", filepath.Join(root, ".ai-org/loop/run.json")); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"a dangling symlink", func(t *testing.T, root string) {
			if err := os.MkdirAll(filepath.Join(root, ".ai-org/loop"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("missing.json", filepath.Join(root, ".ai-org/loop/run.json")); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"a directory", func(t *testing.T, root string) {
			if err := os.MkdirAll(filepath.Join(root, ".ai-org/loop/run.json"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"the loop path as a file", func(t *testing.T, root string) { write(t, filepath.Join(root, ".ai-org/loop"), "x", 0o644) }, true},
		{"the loop path as a symlink", func(t *testing.T, root string) {
			if err := os.MkdirAll(filepath.Join(root, "elsewhere"), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(root, ".ai-org/x"), "", 0o644)
			if err := os.Symlink("../elsewhere", filepath.Join(root, ".ai-org/loop")); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"an oversized file", func(t *testing.T, root string) {
			write(t, filepath.Join(root, ".ai-org/loop/run.json"), string(make([]byte, maxContractBytes+1)), 0o644)
		}, true},
	}
	if os.Getuid() != 0 {
		cases = append(cases,
			struct {
				name  string
				setup func(t *testing.T, root string)
				stop  bool
			}{"an unreadable file", func(t *testing.T, root string) {
				write(t, filepath.Join(root, ".ai-org/loop/run.json"), "{}", 0o000)
			}, true},
			struct {
				name  string
				setup func(t *testing.T, root string)
				stop  bool
			}{"an unsearchable loop directory", func(t *testing.T, root string) {
				if err := os.MkdirAll(filepath.Join(root, ".ai-org/loop"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(filepath.Join(root, ".ai-org/loop"), 0o000); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, ".ai-org/loop"), 0o755) })
			}, true})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			c.setup(t, root)
			err = assertNoLoopLedger(root)
			switch {
			case !c.stop && err != nil:
				t.Errorf("want no stop, got %v", err)
			case c.stop && (err == nil || err.Error() != loopLedgerStop || isNeedNode(err)):
				t.Errorf("want the ledger stop, got %v", err)
			}
		})
	}
}

// The Go message is LOOP_LEDGER_STOP in src/workkeel-tasks.mjs, byte for byte.
func TestLoopLedgerStopMatchesNode(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "src", "workkeel-tasks.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^export const LOOP_LEDGER_STOP = ("[^"\n]*");$`).FindSubmatch(src)
	if m == nil {
		t.Fatal("LOOP_LEDGER_STOP not found")
	}
	node, err := strconv.Unquote(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	if node != loopLedgerStop {
		t.Errorf("go %q, node %q", loopLedgerStop, node)
	}
}
