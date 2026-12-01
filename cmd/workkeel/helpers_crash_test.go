package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-crash.txtar (whole and clean are shared).

func init() {
	// crash:leftover ROOT NAME... plants what a crash before the rename
	// leaves: one .workkeel-tmp- and one .workkeel-durable- file per NAME,
	// each holding the first 20 characters of a JSON document, in ROOT and,
	// unless it is ".", in every directory below it.
	register("crash:leftover", "leftover.mjs", func(h *hctx) error {
		root, names := h.arg(0), h.args[min(1, len(h.args)):]
		dirs := []string{root}
		for i := 0; root != "." && i < len(dirs); i++ {
			entries, err := os.ReadDir(dirs[i])
			if err != nil {
				return err
			}
			for _, e := range entries {
				if e.IsDir() {
					dirs = append(dirs, filepath.Join(dirs[i], e.Name()))
				}
			}
		}
		n := 0
		for _, dir := range dirs {
			for _, name := range names {
				n++
				units := jsv.UTF16(prettyJSON(jsv.O("schema_version", "partial", "name", name)))
				part := jsv.FromUTF16(units[:min(20, len(units))])
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf(".workkeel-tmp-4242-%010d", n)), []byte(part), 0o600); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf(".workkeel-durable-4242-%016d", n)), []byte(part), 0o600); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
