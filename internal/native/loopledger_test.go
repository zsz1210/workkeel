package native

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// Ledgers Workkeel 2.1.0's readLoopRun accepts: an ended run and a running one.
const (
	endedLedger   = `{"value":{"schema_version":"workkeel.loop-run/v1","id":"synthetic-trial","goal_id":"synthetic-goal","proposal_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","baseline_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","cost_path":{"path":"synthetic-local-host","billing":"local"},"started_at":"2026-01-01T00:00:00.000Z","deadline":"2026-01-01T02:00:00.000Z","operations":1,"attempts":[{"number":1,"operation":"native-task-claim","at":"2026-01-01T00:00:01.000Z"}],"status":"completed","stop":{"requested":false,"confirmed":false,"unknown":[],"reason":null},"user_clearances":0,"completion_reason":"success"},"sha256":"7de21a5d5d34e4fe9d31e42975383d4bac1e783bdf9e2ba574784081bcabd740"}`
	runningLedger = `{"value":{"schema_version":"workkeel.loop-run/v1","id":"synthetic-trial","goal_id":"synthetic-goal","proposal_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","baseline_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","cost_path":{"path":"synthetic-local-host","billing":"local"},"started_at":"2026-01-01T00:00:00.000Z","deadline":"2026-01-01T02:00:00.000Z","operations":1,"attempts":[{"number":1,"operation":"native-task-claim","at":"2026-01-01T00:00:01.000Z"}],"status":"running","stop":{"requested":false,"confirmed":false,"unknown":[],"reason":null},"user_clearances":0},"sha256":"8a2702c61658e8779e4c9ac741ef43637f15c4ef088b5892ecd7d0f0dc18fd46"}`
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
		{"a valid ended 2.x run", func(t *testing.T, root string) {
			write(t, filepath.Join(root, ".ai-org/loop/run.json"), endedLedger, 0o644)
		}, true},
		{"a valid running 2.x run", func(t *testing.T, root string) {
			write(t, filepath.Join(root, ".ai-org/loop/run.json"), runningLedger, 0o644)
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
// Node's value is a stored answer (see nodeAnswer); check and record mode
// read it from src/.
func TestLoopLedgerStopMatchesNode(t *testing.T) {
	node := string(nodeAnswer(t, "LOOP_LEDGER_STOP in src/workkeel-tasks.mjs", nil, "", func() []byte {
		src, err := os.ReadFile(filepath.Join("..", "..", "src", "workkeel-tasks.mjs"))
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(`(?m)^export const LOOP_LEDGER_STOP = ("[^"\n]*");$`).FindSubmatch(src)
		if m == nil {
			t.Fatal("LOOP_LEDGER_STOP not found")
		}
		value, err := strconv.Unquote(string(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		return []byte(value)
	}))
	if node != loopLedgerStop {
		t.Errorf("go %q, node %q", loopLedgerStop, node)
	}
}
