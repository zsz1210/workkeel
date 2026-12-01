package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zsz1210/workkeel/internal/jsv"
	"github.com/zsz1210/workkeel/internal/native"
)

// Helpers that several scripts share unchanged. Each is registered once per
// script as "SCRIPT:NAME", SCRIPT being the script name without "contract-".

// registerFor registers run as name in every listed script.
func registerFor(scripts []string, name, mjs string, run func(h *hctx) error) {
	for _, s := range scripts {
		register(s+":"+name, mjs, run)
	}
}

// registerNoCrossFor is registerFor for helpers the cross-check skips.
func registerNoCrossFor(scripts []string, name, mjs string, run func(h *hctx) error) {
	for _, s := range scripts {
		registerNoCross(s+":"+name, mjs, run)
	}
}

func init() {
	// field FIELD ARGS...: runs workkeel ARGS and prints the top-level field
	// FIELD of its JSON output (String(value)).
	registerFor([]string{"intake", "lifecycle-request", "material", "parity-5c", "schema-errors"}, "field", "field.mjs", func(h *hctx) error {
		out, err := runWorkkeel(h.args[1:]...)
		if err != nil {
			return err
		}
		v, err := parseJSON(out)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(h.stdout, jsString(jsv.Get(v, h.arg(0)))+"\n")
		return err
	})
	// tree SRC DST: copies the directory tree SRC into DST.
	registerFor([]string{"assess", "evidence-check", "lifecycle-request", "material", "observation-summary", "observe",
		"parity-5c", "requirement-outcomes", "runtime-skills"}, "tree", "tree.mjs", func(h *hctx) error {
		return copyInto(h.arg(0), h.arg(1))
	})
	// wait-file PATH: waits up to 20 seconds for PATH to exist.
	registerNoCrossFor([]string{"instructions", "lifecycle-request", "lock", "observe", "rawbytes"}, "wait-file", "wait-file.mjs", func(h *hctx) error {
		until := time.Now().Add(20 * time.Second)
		for {
			if _, err := os.Stat(h.arg(0)); err == nil {
				return nil
			}
			if time.Now().After(until) {
				return fmt.Errorf("timed out waiting for %s", h.arg(0))
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	// lock-path: prints the mutation lock path of the current directory.
	registerFor([]string{"instructions", "lifecycle-request", "lock", "observe"}, "lock-path", "lock-path.mjs", func(h *hctx) error {
		dir, err := filepath.EvalSymlinks(".")
		if err != nil {
			return err
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		path, err := native.MutationLockPath(abs)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(h.stdout, path+"\n")
		return err
	})
	// lock-file PATH SECONDS: writes a lock file as a writer would and
	// backdates it by SECONDS.
	registerNoCrossFor([]string{"instructions", "lock"}, "lock-file", "lock-file.mjs", func(h *hctx) error {
		if err := writeText(h.arg(0), compactJSON(jsv.O("pid", float64(99999), "created_at", "2026-01-01T00:00:00.000Z"))+"\n"); err != nil {
			return err
		}
		seconds, err := strconv.ParseFloat(h.arg(1), 64)
		if err != nil {
			return err
		}
		at := time.Now().Add(-time.Duration(seconds * float64(time.Second)))
		return os.Chtimes(h.arg(0), at, at)
	})
	// clean DIR: removes the planted .workkeel-tmp-* and .workkeel-durable-*
	// leftovers from DIR.
	leftover := regexp.MustCompile(`^\.workkeel-(?:tmp|durable)-`)
	registerFor([]string{"crash", "instructions", "lifecycle-request"}, "clean", "clean.mjs", func(h *hctx) error {
		entries, err := os.ReadDir(h.arg(0))
		if err != nil {
			return err
		}
		for _, e := range entries {
			if leftover.MatchString(e.Name()) {
				if err := os.Remove(filepath.Join(h.arg(0), e.Name())); err != nil {
					return err
				}
			}
		}
		return nil
	})
	// fill ID N: keeps the real observations of task ID and adds valid
	// filler records until N files exist; 0 removes the fillers again.
	registerFor([]string{"observation-summary", "observe"}, "fill", "fill.mjs", func(h *hctx) error {
		dir := ".ai-org/observations/" + h.arg(0)
		want, err := strconv.Atoi(h.arg(1))
		if err != nil {
			return err
		}
		marker := filepath.Join(os.Getenv("WORK"), "fillers.json")
		if text, err := readText(marker); err == nil {
			old, err := parseJSON(text)
			if err != nil {
				return err
			}
			names, _ := jsv.Arr(old)
			for _, n := range names {
				name, _ := jsv.Str(n)
				if err := os.Remove(dir + "/" + name); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
		}
		item, err := readObject(".ai-org/work-items/" + h.arg(0) + ".json")
		if err != nil {
			return err
		}
		added := []jsv.Value{}
		for i := 0; want != 0; i++ {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			if len(entries) >= want {
				break
			}
			value := jsv.O("schema_version", "workkeel.task-observation/v1", "task_id", item.Get("id"), "task_version", float64(1),
				"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "candidate_revision", nil,
				"observed_at", "2026-01-01T00:00:00.000Z", "source", "filler", "sample_kind", "fixture", "comparison_group", nil,
				"checks", []jsv.Value{}, "links", jsv.O("conversation", nil, "pull_request", nil), "note", fmt.Sprintf("Filler %d.", i))
			record := jsv.O("value", value, "evidence", []jsv.Value{})
			sum := sha256Hex([]byte(formatJSON(record)))
			if err := writeText(dir+"/"+sum+".json", formatJSON(jsv.O("record", record, "sha256", sum))); err != nil {
				return err
			}
			added = append(added, sum+".json")
		}
		return writeText(marker, compactJSON(added))
	})
	// quote-requirements TEXT QUOTE: writes TEXT to decision.md and a
	// requirements bundle whose single requirement quotes the JSON string
	// QUOTE.
	registerFor([]string{"intake", "material"}, "quote-requirements", "quote-requirements.mjs", func(h *hctx) error {
		if err := writeText("decision.md", h.arg(0)+"\n"); err != nil {
			return err
		}
		sum, err := fileSHA256("decision.md")
		if err != nil {
			return err
		}
		quote, err := parseJSON(h.arg(1))
		if err != nil {
			return err
		}
		doc := jsv.O("schema_version", "workkeel.requirements/v1", "id", "guide-doc", "requirements", jsv.A(
			jsv.O("id", "R1", "criterion", "The guide exists", "paths", jsv.A("docs"),
				"sources", jsv.A(jsv.O("path", "decision.md", "sha256", sum, "quote", quote)), "superseded_by", nil, "visual", false)))
		return writeText("requirements.json", formatJSON(doc))
	})
	// rehash ID JSON: merges JSON into task ID's record and recomputes the
	// last event's record digest and hash.
	registerFor([]string{"lifecycle-request", "parity-5c"}, "rehash", "rehash.mjs", func(h *hctx) error {
		file := ".ai-org/work-items/" + h.arg(0) + ".json"
		item, err := readObject(file)
		if err != nil {
			return err
		}
		overV, err := parseJSON(h.arg(1))
		if err != nil {
			return err
		}
		item = mergeObject(item, jsv.Obj(overV))
		history, ok := arrayAt(item, "history")
		if !ok || len(history) == 0 {
			return errNotArray("history")
		}
		body := item.Clone()
		body.Delete("history")
		last := jsv.Obj(history[len(history)-1]).Clone()
		last.Delete("hash")
		last.Set("record_sha256", sha256Hex([]byte(formatJSON(body))))
		hash := sha256Hex([]byte(formatJSON(last)))
		last.Set("hash", hash)
		history[len(history)-1] = last
		item.Set("history", history)
		return writeText(file, formatJSON(item))
	})
	// snap OUT: writes every file outside .git and every file under
	// .git/workkeel with its SHA-256, sorted, to OUT ("-" for stdout).
	registerFor([]string{"old-data", "policy-risk-paths", "risk-paths"}, "snap", "snap.mjs", func(h *hctx) error {
		text, err := snapText()
		if err != nil {
			return err
		}
		if h.arg(0) == "-" {
			_, err = fmt.Fprint(h.stdout, text)
			return err
		}
		return writeText(h.arg(0), text)
	})
	// whole FILE: fails unless FILE is complete JSON.
	registerFor([]string{"crash", "lifecycle-request"}, "whole", "whole.mjs", func(h *hctx) error {
		_, err := readJSON(h.arg(0))
		return err
	})
	// hold READY MS: holds the current project's mutation lock for MS
	// milliseconds with Workkeel's lock code, after writing READY.
	holdLock := func(removeFirst bool) func(h *hctx) error {
		return func(h *hctx) error {
			if removeFirst {
				if err := os.Remove(h.arg(0)); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
			ms, err := strconv.ParseFloat(h.arg(1), 64)
			if err != nil {
				return err
			}
			dir, err := filepath.EvalSymlinks(".")
			if err != nil {
				return err
			}
			abs, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			return native.HoldMutationLock(abs, func() error {
				if err := writeText(h.arg(0), "held\n"); err != nil {
					return err
				}
				time.Sleep(time.Duration(ms * float64(time.Millisecond)))
				return nil
			})
		}
	}
	registerNoCrossFor([]string{"instructions", "lock", "rawbytes"}, "hold", "hold.mjs", holdLock(false))
	registerNoCrossFor([]string{"lifecycle-request", "observe"}, "hold", "hold.mjs", holdLock(true))
	// write FILE TEXT: writes TEXT to FILE with no final newline.
	registerFor([]string{"assess", "evidence-check", "instructions", "intake", "lifecycle-request", "parity-5c", "runtime-skills"},
		"write", "write.mjs", func(h *hctx) error { return writeText(h.arg(0), h.arg(1)) })
	// write FILE TEXT: as above, with each \n (backslash, n) a newline.
	registerFor([]string{"observation-summary", "observe", "requirement-outcomes"}, "write", "write.mjs", func(h *hctx) error {
		return writeText(h.arg(0), strings.ReplaceAll(h.arg(1), `\n`, "\n"))
	})
	// write FILE TEXT: as above, with \n and \t unescaped.
	registerFor([]string{"material"}, "write", "write.mjs", func(h *hctx) error {
		return writeText(h.arg(0), strings.ReplaceAll(strings.ReplaceAll(h.arg(1), `\n`, "\n"), `\t`, "\t"))
	})
	// raw FILE: writes a file that is not UTF-8.
	registerFor([]string{"assess", "evidence-check", "intake", "lifecycle-request", "material", "observe", "runtime-skills"},
		"raw", "raw.mjs", func(h *hctx) error { return writeText(h.arg(0), "{\"\xff\xfe\"}") })
	registerFor([]string{"instructions"}, "raw", "raw.mjs", func(h *hctx) error { return writeText(h.arg(0), "# \xff\xfe\n") })
	// pin-lock VERSION: pins workkeel.lock to CLI version VERSION.
	pinLock := func(note bool) func(h *hctx) error {
		return func(h *hctx) error {
			lock, err := readObject("workkeel.lock")
			if err != nil {
				return err
			}
			cli := objectAt(lock, "cli")
			if cli == nil {
				return errNotObject("cli")
			}
			cli.Set("version", h.arg(0))
			if note {
				lock.Set("note", "added by the fixture")
			}
			return writeText("workkeel.lock", formatJSON(lock))
		}
	}
	registerFor([]string{"assess", "evidence-check", "instructions", "lifecycle-request", "material", "observe", "runtime-skills",
		"static", "writes"}, "pin-lock", "pin-lock.mjs", pinLock(false))
	// contract:pin-lock VERSION also adds a field this CLI ignores.
	registerFor([]string{"contract"}, "pin-lock", "pin-lock.mjs", pinLock(true))
	// big FILE N: writes N bytes of text to FILE.
	registerFor([]string{"evidence-check", "material", "requirement-outcomes"}, "big", "big.mjs", func(h *hctx) error {
		n, err := strconv.Atoi(h.arg(1))
		if err != nil {
			return err
		}
		return writeText(h.arg(0), strings.Repeat("a", n))
	})
	// instructions:big FILE writes 1 MiB plus one byte.
	registerFor([]string{"instructions"}, "big", "big.mjs", func(h *hctx) error {
		return writeText(h.arg(0), strings.Repeat("a", 1024*1024+1))
	})
	// bom FILE: writes only a UTF-8 byte order mark and a newline.
	registerFor([]string{"material", "runtime-skills"}, "bom", "bom.mjs", func(h *hctx) error {
		return writeText(h.arg(0), "\xef\xbb\xbf\n")
	})
	// bom FILE SRC: writes SRC's bytes to FILE with a byte order mark in front.
	registerFor([]string{"instructions", "intake"}, "bom", "bom.mjs", func(h *hctx) error {
		data, err := os.ReadFile(h.arg(1))
		if err != nil {
			return err
		}
		return writeText(h.arg(0), "\xef\xbb\xbf"+string(data))
	})
}

// runWorkkeel runs the workkeel command under test (from the script's PATH)
// and returns its stdout; a non-zero exit is an error
// (execFileSync(..., { encoding: "utf8" })).
func runWorkkeel(args ...string) (string, error) {
	cmd := execCommand("workkeel", args...)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("workkeel %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

// jsString is String(value) for a JSON value: strings as they are, other
// values as JSON, undefined as "undefined".
func jsString(v jsv.Value) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return "null"
	case *jsv.Object:
		return "[object Object]"
	case []jsv.Value:
		parts := make([]string, len(x))
		for i, e := range x {
			if !jsv.IsNullish(e) {
				parts[i] = jsString(e)
			}
		}
		return strings.Join(parts, ",")
	}
	if jsv.IsUndefined(v) {
		return "undefined"
	}
	return compactJSON(v)
}

// copyInto is fs.cpSync(src, dst, { recursive: true }): it copies the tree
// src into dst, merging with what dst holds, keeping file modes.
func copyInto(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(target, info.Mode().Perm())
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			_ = os.Remove(target)
			return os.Symlink(link, target)
		default:
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, data, info.Mode().Perm()); err != nil {
				return err
			}
			return os.Chmod(target, info.Mode().Perm())
		}
	})
}

// snapText lists every file outside .git, and every file under
// .git/workkeel, with its SHA-256, sorted, one "path sha" per line.
func snapText() (string, error) {
	var lines []string
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if p == ".git" {
				if _, err := os.Stat(".git/workkeel"); err == nil {
					if err := walk(".git/workkeel"); err != nil {
						return err
					}
				}
				continue
			}
			if e.IsDir() {
				if err := walk(p); err != nil {
					return err
				}
				continue
			}
			sum, err := fileSHA256(p)
			if err != nil {
				return err
			}
			lines = append(lines, p+" "+sum)
		}
		return nil
	}
	if err := walk("."); err != nil {
		return "", err
	}
	sortJS(lines)
	return strings.Join(lines, "\n") + "\n", nil
}
