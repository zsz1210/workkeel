package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-instructions.txtar (write, raw, big, bom, clean,
// lock-path, hold, wait-file, lock-file and pin-lock are shared).

func init() {
	// instructions:fingerprint prints the fingerprint of the instruction
	// preview of the current directory (workkeel instructions preview).
	register("instructions:fingerprint", "fingerprint.mjs", func(h *hctx) error {
		out, err := runWorkkeel("instructions", "preview", ".")
		if err != nil {
			return err
		}
		v, err := parseJSON(out)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(h.stdout, jsString(jsv.Get(v, "fingerprint"))+"\n")
		return err
	})
	// instructions:bom-check FILE fails unless FILE starts with a UTF-8
	// byte order mark.
	register("instructions:bom-check", "bom-check.mjs", func(h *hctx) error {
		data, err := os.ReadFile(h.arg(0))
		if err != nil {
			return err
		}
		if len(data) < 3 || data[0] != 0xef || data[1] != 0xbb || data[2] != 0xbf {
			return errors.New("byte order mark lost")
		}
		return nil
	})
	// instructions:leftover NAME... plants a partial .workkeel-tmp- and
	// .workkeel-durable- file per NAME, as a crash before the rename or
	// link leaves them.
	register("instructions:leftover", "leftover.mjs", func(h *hctx) error {
		for n := 1; n <= len(h.args); n++ {
			for _, name := range []string{fmt.Sprintf(".workkeel-tmp-4242-%010d", n), fmt.Sprintf(".workkeel-durable-4242-%016d", n)} {
				if err := os.WriteFile(name, []byte("# Project instr"), 0o600); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
