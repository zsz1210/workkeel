package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-loop-ledger.txtar.

func init() {
	// loop-ledger:ledger SHAPE puts a leftover 2.x Workkeel Loop ledger of
	// the named shape in place.
	register("loop-ledger:ledger", "ledger.mjs", func(h *hctx) error {
		shape, dir := h.arg(0), ".ai-org/loop"
		file := dir + "/run.json"
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := os.RemoveAll("elsewhere"); err != nil {
			return err
		}
		work := os.Getenv("WORK")
		// copyFile is fs.copyFileSync: the copy keeps the source's mode.
		copyFile := func(src, dst string) error {
			info, err := os.Stat(src)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(src)
			if err != nil {
				return err
			}
			if err := os.WriteFile(dst, data, info.Mode().Perm()); err != nil {
				return err
			}
			return os.Chmod(dst, info.Mode().Perm())
		}
		switch shape {
		case "valid", "running", "malformed":
			if err := os.Mkdir(dir, 0o777); err != nil {
				return err
			}
			src := map[string]string{"valid": "run.json", "running": "running.json", "malformed": "malformed.json"}[shape]
			return copyFile(filepath.Join(work, src), file)
		case "empty":
			if err := os.Mkdir(dir, 0o777); err != nil {
				return err
			}
			return writeText(file, "")
		case "symlink":
			if err := os.Mkdir(dir, 0o777); err != nil {
				return err
			}
			return os.Symlink("../../README.md", file)
		case "dangling":
			if err := os.Mkdir(dir, 0o777); err != nil {
				return err
			}
			return os.Symlink("missing.json", file)
		case "directory":
			if err := os.MkdirAll(file, 0o777); err != nil {
				return err
			}
			return writeText(file+"/kept", "x")
		case "loop-file":
			return writeText(dir, "x")
		case "loop-symlink":
			if err := os.Mkdir("elsewhere", 0o777); err != nil {
				return err
			}
			if err := writeText("elsewhere/run.json", "{}"); err != nil {
				return err
			}
			return os.Symlink("../elsewhere", dir)
		case "empty-directory":
			return os.Mkdir(dir, 0o777)
		case "clear":
			return nil
		}
		return fmt.Errorf("unknown shape %s", shape)
	})
	// loop-ledger:snapshot save|check saves the task records, or checks that
	// they are byte-identical to the saved copy.
	register("loop-ledger:snapshot", "snapshot.mjs", func(h *hctx) error {
		dir, saved := ".ai-org/work-items", os.Getenv("WORK")+"/saved-records"
		if h.arg(0) == "save" {
			if err := os.RemoveAll(saved); err != nil {
				return err
			}
			return copyInto(dir, saved)
		}
		names := func(d string) ([]string, error) {
			entries, err := os.ReadDir(d)
			if err != nil {
				return nil, err
			}
			out := make([]string, len(entries))
			for i, e := range entries {
				out[i] = e.Name()
			}
			sortJS(out)
			return out, nil
		}
		have, err := names(dir)
		if err != nil {
			return err
		}
		want, err := names(saved)
		if err != nil {
			return err
		}
		if compactJSON(jsv.Norm(have)) != compactJSON(jsv.Norm(want)) {
			return fmt.Errorf("task records added or removed: %v", have)
		}
		for _, name := range have {
			a, err := os.ReadFile(dir + "/" + name)
			if err != nil {
				return err
			}
			b, err := os.ReadFile(saved + "/" + name)
			if err != nil {
				return err
			}
			if !bytes.Equal(a, b) {
				return fmt.Errorf("changed: %s", name)
			}
		}
		return nil
	})
	// loop-ledger:claim-request ID FILE writes a claim request at HEAD to FILE.
	register("loop-ledger:claim-request", "claim-request.mjs", func(h *hctx) error {
		base, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		return writeText(h.arg(1), compactJSON(jsv.O("operation_id", "op-claim-1", "expected_version", 1,
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "base_revision", base))+"\n")
	})
	// loop-ledger:create-request FILE writes a task create source whose task
	// ID the create check rejects.
	register("loop-ledger:create-request", "create-request.mjs", func(h *hctx) error {
		return writeText(h.arg(0), compactJSON(jsv.O("id", "../bad", "goal", "Bad ID",
			"scope", jsv.O("include", jsv.A("Bad ID"), "exclude", jsv.A()),
			"acceptance", jsv.O("criteria", jsv.A("Never created")),
			"environment", jsv.O("write_paths", jsv.A("lib"))))+"\n")
	})
}
