package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Workkeel 3.0.0 accepts a project pinned to 2.x as compatible (WOR-12 9b,
// user decision Option A): no warning, mutations run, and workkeel.lock is
// left as it is until someone runs workkeel upgrade. Every other major
// version is handled as before: a newer pin stops mutations (cli-older), an
// older major other than 2 stops them until upgrade (major-mismatch).
func TestCompatibilityUnder3(t *testing.T) {
	if TemplateVersion != "3.0.0" {
		t.Fatalf("TemplateVersion %s", TemplateVersion)
	}
	type want struct{ status, next string }
	cases := map[string]want{
		"2.1.0":        {"compatible", ""},
		"2.0.0":        {"compatible", ""},
		"2.9.9":        {"compatible", ""},
		"2.1.0-beta.1": {"compatible", ""},
		"v2.1.0":       {"compatible", ""},
		"3.0.0":        {"compatible", ""},
		"3.0.0-rc.1":   {"compatible", ""},
		"3.0.1":        {"cli-older", "Install Workkeel 3.0.1 or a newer 3.x release; the project is pinned to 3.0.1."},
		"3.9.0":        {"cli-older", "Install Workkeel 3.9.0 or a newer 3.x release; the project is pinned to 3.9.0."},
		"4.0.0":        {"cli-older", "Install Workkeel 4.0.0 or a newer 4.x release; the project is pinned to 4.0.0."},
		"1.9.9":        {"major-mismatch", "Run workkeel upgrade to move the project pin from 1.9.9 to 3.0.0."},
		"0.1.0-beta.1": {"major-mismatch", "Run workkeel upgrade to move the project pin from 0.1.0-beta.1 to 3.0.0."},
		"=3.0.0":       {"invalid", ""},
		"2.1":          {"invalid", ""},
	}
	for lock, w := range cases {
		c := cliCompatibility(lock)
		next, _ := c.nextAction.(string)
		if c.status != w.status || next != w.next || c.cli != "3.0.0" || c.lock != lock {
			t.Errorf("cliCompatibility(%q) = %s %q (cli %s), want %s %q", lock, c.status, next, c.cli, w.status, w.next)
		}
	}
	// The 2.x carry is only for a 3.x CLI: a 2.x CLI still treats 1.x as
	// another major, and a 4.x CLI would not carry 2.x.
	if c := compatibilityWith("1.9.9", "2.1.0"); c.status != "major-mismatch" {
		t.Errorf("1.9.9 under 2.1.0: %s", c.status)
	}
	if c := compatibilityWith("2.1.0", "4.0.0"); c.status != "major-mismatch" {
		t.Errorf("2.1.0 under 4.0.0: %s", c.status)
	}
	if c := compatibilityWith("3.0.0", "4.0.0"); c.status != "major-mismatch" {
		t.Errorf("3.0.0 under 4.0.0: %s", c.status)
	}
}

// pinProject rewrites the CLI pin of the project at dir and commits it.
func pinProject(t *testing.T, dir, pin string) string {
	t.Helper()
	lock := filepath.Join(dir, "workkeel.lock")
	text := readText(t, lock)
	next := strings.Replace(text, `"version": "`+TemplateVersion+`"`, `"version": "`+pin+`"`, 1)
	if next == text && pin != TemplateVersion {
		t.Fatalf("no pin to replace in %s", text)
	}
	if err := os.WriteFile(lock, []byte(next), 0o600); err != nil {
		t.Fatal(err)
	}
	commitProject(t, dir)
	return next
}

// A project that Workkeel 2.1.0 set up works under 3.0.0 as it did under
// 2.1.0: reads and writes print no compatibility warning, the writes are
// applied, and workkeel.lock keeps its 2.1.0 pin until workkeel upgrade
// moves it to 3.0.0.
func TestProjectPinned2xUnder3(t *testing.T) {
	for _, pin := range []string{"2.1.0", "2.0.0"} {
		t.Run(pin, func(t *testing.T) {
			dir := runProject(t)
			lockText := pinProject(t, dir, pin)
			lock := filepath.Join(dir, "workkeel.lock")
			for _, args := range [][]string{
				{"status", dir},
				{"doctor", dir},
				{"task", "new", dir, "--goal", "Add a guide", "--acceptance", "The guide exists", "--write", "docs", "--id", "t-2x", "--actor", "builder"},
				{"task", "claim", dir, "--id", "t-2x", "--actor", "builder"},
			} {
				code, out, errOut := runNative(t, args...)
				if code != 0 || errOut != "" {
					t.Fatalf("%v: code %d stdout %s stderr %s", args, code, out, errOut)
				}
				if strings.Contains(out, "cli-") || strings.Contains(out, "major-mismatch") {
					t.Fatalf("%v: compatibility warning in %s", args, out)
				}
			}
			if got := readText(t, lock); got != lockText {
				t.Fatalf("workkeel.lock changed without upgrade:\n%s", got)
			}
			if _, err := os.Stat(filepath.Join(dir, ".ai-org", "work-items", "t-2x.json")); err != nil {
				t.Fatalf("task new wrote no task: %v", err)
			}
			code, out, errOut := runNative(t, "upgrade", dir, "--actor", "builder")
			if code != 0 || errOut != "" || !strings.Contains(out, `"from": "`+pin+`"`) || !strings.Contains(out, `"to": "3.0.0"`) ||
				!strings.Contains(out, `"mutation_status": "applied"`) {
				t.Fatalf("upgrade: code %d stdout %s stderr %s", code, out, errOut)
			}
			if got := readText(t, lock); got != strings.Replace(lockText, `"version": "`+pin+`"`, `"version": "3.0.0"`, 1) {
				t.Fatalf("upgrade wrote:\n%s", got)
			}
		})
	}
}

// Pins of another major version, or newer than this CLI, still warn on
// reads and stop writes, and the lock stays as it is.
func TestProjectPinnedOtherMajorUnder3(t *testing.T) {
	for pin, code := range map[string]string{"1.9.9": "cli-major-mismatch", "0.1.0-beta.1": "cli-major-mismatch", "3.9.0": "cli-cli-older", "4.0.0": "cli-cli-older"} {
		t.Run(pin, func(t *testing.T) {
			dir := runProject(t)
			lockText := pinProject(t, dir, pin)
			status, _, errOut := runNative(t, "status", dir)
			if status != 0 || !strings.Contains(errOut, `"code":"`+code+`"`) || !strings.Contains(errOut, `"cli_version":"3.0.0"`) {
				t.Fatalf("status: code %d stderr %s", status, errOut)
			}
			status, out, errOut := runNative(t, "task", "new", dir, "--goal", "Blocked", "--acceptance", "Blocked", "--id", "t-blocked", "--actor", "builder")
			if status != 1 || out != "" || !strings.Contains(errOut, "Workkeel 3.0.0 cannot change a project pinned to "+pin+".") {
				t.Fatalf("task new: code %d stdout %s stderr %s", status, out, errOut)
			}
			if got := readText(t, filepath.Join(dir, "workkeel.lock")); got != lockText {
				t.Fatalf("workkeel.lock changed:\n%s", got)
			}
			if _, err := os.Stat(filepath.Join(dir, ".ai-org", "work-items", "t-blocked.json")); !os.IsNotExist(err) {
				t.Fatalf("a blocked write left a task: %v", err)
			}
		})
	}
}
