package native

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Workkeel 3 writes no workkeelw.mjs launcher (WOR-12 9a-6b2, D8): init does
// not create one, start does not need one, and upgrade leaves one that
// Workkeel 2.x wrote as it is and reports it as stale.
func TestInitWritesNoLauncher(t *testing.T) {
	dir := runProject(t)
	if _, err := os.Lstat(filepath.Join(dir, "workkeelw.mjs")); !os.IsNotExist(err) {
		t.Fatalf("init wrote workkeelw.mjs: %v", err)
	}
	if text := readText(t, filepath.Join(dir, "WORKKEEL.md")); text != projectInstructions || strings.Contains(text, "workkeelw") {
		t.Fatalf("WORKKEEL.md %q", text)
	}
	commitProject(t, dir)
	code, out, errOut := runNative(t, "start", dir)
	if code != 0 || errOut != "" || !strings.Contains(out, `"schema_version": "workkeel.start/v1"`) || strings.Contains(out, "workkeelw") {
		t.Fatalf("start without a launcher: code %d stdout %s stderr %s", code, out, errOut)
	}
	code, out, errOut = runNative(t, "upgrade", dir, "--actor", "builder")
	if code != 0 || errOut != "" || !strings.Contains(out, `"updated": []`) {
		t.Fatalf("upgrade without a launcher: code %d stdout %s stderr %s", code, out, errOut)
	}
}

func TestUpgradeLeavesAStaleLauncher(t *testing.T) {
	dir := runProject(t)
	lock := filepath.Join(dir, "workkeel.lock")
	launcher := filepath.Join(dir, "workkeelw.mjs")
	const old = "// a launcher Workkeel 2.x wrote\n"
	if err := os.WriteFile(launcher, []byte(old), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, pin := range []string{TemplateVersion, "2.0.0"} {
		text := strings.Replace(readText(t, lock), `"version": "`+TemplateVersion+`"`, `"version": "`+pin+`"`, 1)
		if err := os.WriteFile(lock, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, errOut := runNative(t, "upgrade", dir, "--actor", "builder")
		if code != 0 || strings.Contains(out, "workkeelw.mjs") {
			t.Fatalf("pin %s: code %d stdout %s stderr %s", pin, code, out, errOut)
		}
		want := `{"schema_version":"workkeel.warning/v1","code":"stale-launcher","path":"workkeelw.mjs",` +
			`"effect":"Workkeel 3 does not use or update the Workkeel 2.x launcher; it was left unchanged.",` +
			`"next_action":"Run the workkeel command directly, then remove workkeelw.mjs and commit the removal."}` + "\n"
		if errOut != want {
			t.Fatalf("pin %s: stderr %q, want %q", pin, errOut, want)
		}
		info, err := os.Stat(launcher)
		if err != nil || readText(t, launcher) != old || info.Mode().Perm() != 0o640 {
			t.Fatalf("pin %s: the launcher changed: %v", pin, err)
		}
	}
}
