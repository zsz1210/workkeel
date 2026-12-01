package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-policy-risk-paths.txtar (snap is shared).

func init() {
	// set-policy PATTERN [extra|non-string]: writes policy-u.json in the
	// current directory, $WORK/policy.json with risk_paths high = [deploy/**,
	// PATTERN]; "extra" adds a member the schema does not allow, "non-string"
	// a number in the low tier.
	setPolicy := func(pattern, variant string) error {
		policy, err := readObject(filepath.Join(os.Getenv("WORK"), "policy.json"))
		if err != nil {
			return err
		}
		paths := objectAt(policy, "risk_paths")
		if paths == nil {
			return errNotObject("risk_paths")
		}
		paths.Set("high", jsv.A("deploy/**", pattern))
		switch variant {
		case "extra":
			policy.Set("extra", true)
		case "non-string":
			paths.Set("low", jsv.A("src/gen/**", float64(7)))
		}
		return writeText("policy-u.json", formatJSON(policy))
	}
	register("policy-risk-paths:set-policy", "set-policy.mjs", func(h *hctx) error { return setPolicy(h.arg(0), h.arg(1)) })

	// refuse PATTERN: one Go-only golden step for the risk_paths pattern
	// PATTERN in both entries, init --policy in a new repository and policy
	// update in the current project. The Go entry, with no Node to fall back
	// on, refuses each with exit 1 and no stdout, and leaves every file (and
	// saved CLI request) and the mutation locks in $TMPDIR as they were. Its
	// stderr is copied to this helper's stderr.
	register("policy-risk-paths:refuse", "refuse.mjs", func(h *hctx) error {
		pattern, work, tmp := h.arg(0), os.Getenv("WORK"), os.Getenv("TMPDIR")
		locks := func() (string, error) {
			entries, err := os.ReadDir(tmp)
			if err != nil {
				return "", err
			}
			var names []string
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), "workkeel-mutation-") {
					names = append(names, e.Name())
				}
			}
			sortJS(names)
			return strings.Join(names, "\n"), nil
		}
		home, err := os.Getwd()
		if err != nil {
			return err
		}
		defer func() { _ = os.Chdir(home) }()
		// inDir runs fn in dir.
		inDir := func(dir string, fn func() error) error {
			if err := os.Chdir(dir); err != nil {
				return err
			}
			defer func() { _ = os.Chdir(home) }()
			return fn()
		}
		fresh := work + "/fresh-refuse"
		if err := os.RemoveAll(fresh); err != nil {
			return err
		}
		if err := os.Mkdir(fresh, 0o777); err != nil {
			return err
		}
		if err := inDir(fresh, func() error { return git("init", "-q", "-b", "main") }); err != nil {
			return err
		}
		for _, dir := range []string{fresh, "."} {
			if err := inDir(dir, func() error { return setPolicy(pattern, "") }); err != nil {
				return err
			}
		}
		cases := []struct {
			name, dir string
			args      []string
		}{
			{"init", fresh, []string{"init", ".", "--policy", "policy-u.json"}},
			{"policy update", ".", []string{"policy", "update", ".", "--policy", "policy-u.json", "--actor", "builder"}},
		}
		for _, c := range cases {
			err := inDir(c.dir, func() error {
				before, err := snapText()
				if err != nil {
					return err
				}
				lockFiles, err := locks()
				if err != nil {
					return err
				}
				cmd := execCommand("workkeel", c.args...)
				cmd.Env = append(os.Environ(), "WORKKEEL_NODE_ENTRY="+work+"/no-node-entry.mjs", "WORKKEEL_NODE="+work+"/no-node")
				var out, errOut bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &errOut
				status := 0
				if err := cmd.Run(); err != nil {
					var exitErr *exec.ExitError
					if !errors.As(err, &exitErr) {
						return err
					}
					status = exitErr.ExitCode()
				}
				if status != 1 {
					return fmt.Errorf("Go %s exited %d for %s: %s%s", c.name, status, pattern, out.String(), errOut.String())
				}
				if out.Len() != 0 {
					return fmt.Errorf("Go %s wrote stdout for %s: %s", c.name, pattern, out.String())
				}
				after, err := snapText()
				if err != nil {
					return err
				}
				if after != before {
					return fmt.Errorf("Go %s wrote files for %s", c.name, pattern)
				}
				if now, err := locks(); err != nil {
					return err
				} else if now != lockFiles {
					return fmt.Errorf("Go %s left a mutation lock for %s", c.name, pattern)
				}
				_, err = h.stderr.Write(errOut.Bytes())
				return err
			})
			if err != nil {
				return err
			}
		}
		return os.RemoveAll(fresh)
	})

	// deep-lock: adds 257 nested arrays to cli.extension in workkeel.lock.
	register("policy-risk-paths:deep-lock", "deep-lock.mjs", func(h *hctx) error {
		lock, err := readObject("workkeel.lock")
		if err != nil {
			return err
		}
		cli := objectAt(lock, "cli")
		if cli == nil {
			return errNotObject("cli")
		}
		deep := []jsv.Value{}
		for i := 0; i < 256; i++ {
			deep = []jsv.Value{deep}
		}
		cli.Set("extension", deep)
		return writeText("workkeel.lock", formatJSON(lock))
	})
}
