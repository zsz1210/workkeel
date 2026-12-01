package main

import (
	"bytes"
	"fmt"
	"strings"
)

// Helpers of contract-utf8.txtar.

// utf8GitInput runs git with stdin and returns its trimmed stdout
// (execFileSync("git", args, { input }).toString().trim()).
func utf8GitInput(stdin []byte, args ...string) (string, error) {
	cmd := execCommand("git", args...)
	var out, errOut bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, errOut.String())
	}
	return strings.TrimSpace(out.String()), nil
}

func init() {
	// utf8:raw-name stages a blob under the raw file name ff fe ".txt"
	// (not UTF-8).
	register("utf8:raw-name", "raw-name.mjs", func(h *hctx) error {
		blob, err := utf8GitInput([]byte("raw\n"), "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		_, err = utf8GitInput([]byte("100644 blob "+blob+"\t\xff\xfe.txt\n"), "update-index", "--index-info")
		return err
	})
	// utf8:raw-list FILE writes a projects file naming the project and a
	// path with the raw bytes ff fe.
	register("utf8:raw-list", "raw-list.mjs", func(h *hctx) error {
		return writeText(h.arg(0), "project\n\xff\xfe-missing\n")
	})
}
