package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/zsz1210/workkeel/internal/jsv"
	"github.com/zsz1210/workkeel/internal/native"
)

// Helpers of contract-risk-paths.txtar (snap is shared).

func init() {
	// set-policy PATTERN: writes policy-u.json, policy.json with risk_paths
	// low = [src/gen/**] and high = [deploy/**, PATTERN].
	setPolicy := func(pattern string) error {
		policy, err := readObject("policy.json")
		if err != nil {
			return err
		}
		policy.Set("risk_paths", jsv.O("low", jsv.A("src/gen/**"), "high", jsv.A("deploy/**", pattern)))
		return writeText("policy-u.json", formatJSON(policy))
	}
	register("risk-paths:set-policy", "set-policy.mjs", func(h *hctx) error { return setPolicy(h.arg(0)) })

	// unsupported PATTERN: one Go-only golden step for PATTERN. The policy
	// with PATTERN is stored as Node 2.x stored it (see standin) and
	// committed; the Go entry, with no Node to fall back on, refuses task new
	// with exit 1, no stdout and every file (and saved CLI request) as it
	// was. Its stderr is copied to this helper's stderr.
	register("risk-paths:unsupported", "unsupported.mjs", func(h *hctx) error {
		pattern, work := h.arg(0), os.Getenv("WORK")
		if err := setPolicy(pattern); err != nil {
			return err
		}
		code, err := riskPathsStandin([]string{"policy", "update", ".", "--policy", "policy-u.json", "--actor", "builder"}, io.Discard, h.stderr)
		if err != nil {
			return err
		}
		if code != 0 {
			return fmt.Errorf("policy update with %s exited %d", pattern, code)
		}
		if err := git("add", "-A"); err != nil {
			return err
		}
		if err := git("commit", "-q", "-m", "policy "+pattern); err != nil {
			return err
		}
		before, err := snapText()
		if err != nil {
			return err
		}
		cmd := execCommand("workkeel", "task", "new", ".", "--goal", "Golden", "--acceptance", "Done", "--write", "tools", "--risk", "standard",
			"--id", "golden", "--actor", "builder")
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
			return fmt.Errorf("Go entry exited %d for %s: %s%s", status, pattern, out.String(), errOut.String())
		}
		if out.Len() != 0 {
			return fmt.Errorf("Go entry wrote stdout for %s: %s", pattern, out.String())
		}
		after, err := snapText()
		if err != nil {
			return err
		}
		if after != before {
			return fmt.Errorf("Go entry wrote files for %s", pattern)
		}
		_, err = h.stderr.Write(errOut.Bytes())
		return err
	})

	// deep-lock [bom]: adds 257 nested arrays to cli.extension in
	// workkeel.lock; with "bom" the file starts with a byte order mark.
	register("risk-paths:deep-lock", "deep-lock.mjs", func(h *hctx) error {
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
		bom := ""
		if h.arg(0) == "bom" {
			bom = "\xef\xbb\xbf"
		}
		return writeText("workkeel.lock", bom+formatJSON(lock))
	})

	// handoff-request ID FILE: writes the request form of a handoff of task
	// ID to FILE.
	register("risk-paths:handoff-request", "handoff-request.mjs", func(h *hctx) error {
		item, err := readObject(".ai-org/work-items/" + h.arg(0) + ".json")
		if err != nil {
			return err
		}
		claim := objectAt(item, "claim")
		if claim == nil {
			return errNotObject("claim")
		}
		head, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		return writeText(h.arg(1), compactJSON(jsv.O("operation_id", "handoff-u", "expected_version", item.Get("version"),
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "claim_id", claim.Get("id"), "revision", head,
			"summary", "Lib", "evidence", jsv.A("lib/a.txt"), "unresolved", []jsv.Value{}))+"\n")
	})

	// review-report ID FILE JUDGMENT: writes the reviewer's report for the
	// candidate at HEAD.
	register("risk-paths:review-report", "review-report.mjs", func(h *hctx) error {
		head, err := gitOutput("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		return writeText(h.arg(1), formatJSON(jsv.O("schema_version", "workkeel.review-report/v1", "task_id", h.arg(0), "stage", "review",
			"revision", head, "judgment", h.arg(2), "reviewer", jsv.O("agent_id", "reviewer", "principal_id", "owner"),
			"summary", "Checked the candidate.")))
	})

	// standin ARGS...: runs workkeel ARGS where Node 2.x ran it on a policy
	// whose risk_paths hold patterns that only Node accepts (the Go entry
	// refuses them). See riskPathsStandin. Not cross-checked: it replaces
	// "node $NODE_ENTRY ARGS", not a Node helper, and Node's run stores its
	// own times and claim IDs.
	registerNoCross("risk-paths:standin", "", func(h *hctx) error {
		code, err := riskPathsStandin(h.args, h.stdout, h.stderr)
		h.code = code
		return err
	})
}

// riskPathsStandin runs "workkeel ARGS" and leaves the files as Node 2.x left
// them for the same command. Node accepts risk_paths patterns outside the
// grammar the Go entry matches (riskglob.go); the Go entry refuses them, so:
//
//  1. Each unsupported pattern in workkeel.lock and in the --policy file
//     becomes a supported stand-in, workkeel-standin-N/**, which matches no
//     path the script's commands name. Records approved under the stored
//     policy get the stand-in policy's digest (last event rehashed).
//  2. The Go entry runs the command.
//  3. The real patterns go back: the --policy file and the records the
//     command did not change are restored byte for byte, the stand-ins in a
//     rewritten workkeel.lock become the patterns again, and a record the
//     command created or extended by one event gets the real policy digest,
//     its earlier events as they were and the new event chained and hashed
//     on them, as Node would have written it.
//
// It returns the command's exit status; its stdout and stderr go to stdout
// and stderr.
func riskPathsStandin(args []string, stdout, stderr io.Writer) (int, error) {
	stand := map[string]string{} // pattern -> stand-in
	back := map[string]string{}  // stand-in -> pattern
	swap := func(policy jsv.Value, m map[string]string, add bool) {
		paths := jsv.Obj(jsv.Get(policy, "risk_paths"))
		if paths == nil {
			return
		}
		for _, tier := range paths.Keys() {
			items, _ := jsv.Arr(paths.Get(tier))
			for i, item := range items {
				s, ok := item.(string)
				if !ok {
					continue
				}
				if add && !native.RiskPatternSupported(s) {
					if _, ok := stand[s]; !ok {
						standin := fmt.Sprintf("workkeel-standin-%d/**", len(stand)+1)
						stand[s], back[standin] = standin, s
					}
				}
				if r, ok := m[s]; ok {
					items[i] = r
				}
			}
		}
	}
	// canonical parses a file the CLI wrote with JSON.stringify(v, null, 2)
	// + "\n" and fails if it was written any other way.
	canonical := func(path string, data []byte) (*jsv.Object, error) {
		v, err := parseJSON(string(data))
		if err != nil {
			return nil, err
		}
		o := jsv.Obj(v)
		if o == nil || formatJSON(o) != string(data) {
			return nil, fmt.Errorf("%s is not a formatted JSON object", path)
		}
		return o, nil
	}

	// 1. Stand-ins in the lock and the --policy file.
	lockText, err := os.ReadFile("workkeel.lock")
	if err != nil {
		return 0, err
	}
	lock, err := canonical("workkeel.lock", lockText)
	if err != nil {
		return 0, err
	}
	realDigest := sha256Hex([]byte(formatJSON(lock.Get("policy"))))
	swap(lock.Get("policy"), stand, true)
	standDigest := sha256Hex([]byte(formatJSON(lock.Get("policy"))))
	policyFile := ""
	for i, a := range args {
		if a == "--policy" && i+1 < len(args) {
			policyFile = args[i+1]
		}
	}
	var policyText []byte
	if policyFile != "" {
		if policyText, err = os.ReadFile(policyFile); err != nil {
			return 0, err
		}
		policy, err := parseJSON(string(policyText))
		if err != nil {
			return 0, err
		}
		swap(policy, stand, true)
		if err := writeText(policyFile, formatJSON(policy)); err != nil {
			return 0, err
		}
	}
	standLock := formatJSON(lock)
	if err := writeText("workkeel.lock", standLock); err != nil {
		return 0, err
	}
	type saved struct{ real, stand string }
	records := map[string]saved{}
	names, err := filepath.Glob(".ai-org/work-items/*.json")
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			return 0, err
		}
		item, err := canonical(name, data)
		if err != nil {
			return 0, err
		}
		if item.Get("policy_sha256") != realDigest {
			continue
		}
		item.Set("policy_sha256", standDigest)
		if err := riskPathsRehashLast(item, nil); err != nil {
			return 0, err
		}
		records[name] = saved{real: string(data), stand: formatJSON(item)}
		if err := writeText(name, records[name].stand); err != nil {
			return 0, err
		}
	}

	// 2. The command.
	cmd := execCommand("workkeel", args...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			return 0, err
		}
		code = exitErr.ExitCode()
	}

	// 3. The real patterns back.
	if policyFile != "" {
		if err := writeText(policyFile, string(policyText)); err != nil {
			return 0, err
		}
	}
	newLockText, err := os.ReadFile("workkeel.lock")
	if err != nil {
		return 0, err
	}
	finalStand, finalReal := standDigest, realDigest
	if string(newLockText) == standLock {
		err = writeText("workkeel.lock", string(lockText))
	} else {
		var newLock *jsv.Object
		if newLock, err = canonical("workkeel.lock", newLockText); err != nil {
			return 0, err
		}
		finalStand = sha256Hex([]byte(formatJSON(newLock.Get("policy"))))
		swap(newLock.Get("policy"), back, false)
		finalReal = sha256Hex([]byte(formatJSON(newLock.Get("policy"))))
		err = writeText("workkeel.lock", formatJSON(newLock))
	}
	if err != nil {
		return 0, err
	}
	digests := map[string]string{standDigest: realDigest, finalStand: finalReal}
	if names, err = filepath.Glob(".ai-org/work-items/*.json"); err != nil {
		return 0, err
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			return 0, err
		}
		old, had := records[name]
		if had && string(data) == old.stand {
			if err := writeText(name, old.real); err != nil {
				return 0, err
			}
			continue
		}
		item, err := canonical(name, data)
		if err != nil {
			return 0, err
		}
		stored, _ := item.Get("policy_sha256").(string)
		real, ok := digests[stored]
		if !ok || stored == real {
			continue
		}
		var earlier []jsv.Value
		if !had {
			if history, _ := arrayAt(item, "history"); len(history) != 1 {
				return 0, fmt.Errorf("%s: the command created a record with %d events, want 1", name, len(history))
			}
		} else {
			oldItem, err := parseJSON(old.real)
			if err != nil {
				return 0, err
			}
			earlier, _ = arrayAt(jsv.Obj(oldItem), "history")
		}
		item.Set("policy_sha256", real)
		if err := riskPathsRehashLast(item, earlier); err != nil {
			return 0, fmt.Errorf("%s: %w", name, err)
		}
		if err := writeText(name, formatJSON(item)); err != nil {
			return 0, err
		}
	}
	return code, nil
}

// riskPathsRehashLast recomputes the record digest and hash of the record's
// last event. With earlier (the events the record had before the command),
// the record must have exactly one more event: the earlier ones are put
// back as they were and the last one's previous_hash follows them.
func riskPathsRehashLast(item *jsv.Object, earlier []jsv.Value) error {
	history, ok := arrayAt(item, "history")
	if !ok || len(history) == 0 {
		return errNotArray("history")
	}
	if earlier != nil {
		if len(history) != len(earlier)+1 {
			return fmt.Errorf("the command added %d events, want 1", len(history)-len(earlier))
		}
		copy(history, earlier)
	}
	last := jsv.Obj(history[len(history)-1])
	if last == nil {
		return errNotObject("history.at(-1)")
	}
	last = last.Clone()
	last.Delete("hash")
	if len(history) > 1 {
		last.Set("previous_hash", jsv.Get(history[len(history)-2], "hash"))
	}
	body := item.Clone()
	body.Delete("history")
	last.Set("record_sha256", sha256Hex([]byte(formatJSON(body))))
	last.Set("hash", sha256Hex([]byte(formatJSON(last))))
	history[len(history)-1] = last
	item.Set("history", history)
	return nil
}
