package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-observe.txtar.

// observeBase is the observation of task id at version the obs helpers of
// contract-observe and contract-observation-summary start from.
func observeBase(id string, version jsv.Value) *jsv.Object {
	return jsv.O("schema_version", "workkeel.task-observation/v1", "task_id", id, "task_version", version,
		"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "candidate_revision", nil,
		"observed_at", "2026-01-01T00:00:00.000Z", "source", "fixture", "sample_kind", "fixture", "comparison_group", nil,
		"checks", jsv.A(), "links", jsv.O("conversation", nil, "pull_request", nil), "note", "Observed.")
}

// observeCopyFile is fs.copyFileSync(src, dst): the bytes and the mode of src.
func observeCopyFile(src, dst string) error {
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

// observeTamper is tamper ID [undo] (also used by contract-observation-
// summary): it changes the note of the first stored observation of task ID
// in place, keeping its name and digest (the original is saved to
// $WORK/tampered.json), or restores it with "undo".
func observeTamper(h *hctx) error {
	dir := ".ai-org/observations/" + h.arg(0)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sortJS(names)
	name := ""
	found := false
	for _, n := range names {
		if strings.HasSuffix(n, ".json") {
			name, found = n, true
			break
		}
	}
	if !found {
		// `${dir}/${undefined}`
		name = "undefined"
	}
	file := dir + "/" + name
	saved := os.Getenv("WORK") + "/tampered.json"
	if h.arg(1) == "undo" {
		return observeCopyFile(saved, file)
	}
	if err := observeCopyFile(file, saved); err != nil {
		return err
	}
	doc, err := readObject(file)
	if err != nil {
		return err
	}
	value := objectAt(objectAt(doc, "record"), "value")
	if value == nil {
		return errNotObject("record.value")
	}
	value.Set("note", "Tampered.")
	return writeText(file, formatJSON(doc))
}

func init() {
	// obs OUT JSON: writes an observation of t-obs at its current version to
	// OUT, with JSON merged in. "@HEAD@" is $HEAD, "@SHA64@" a fixed digest
	// and "@SHA24@" 24 more hex digits.
	register("observe:obs", "obs.mjs", func(h *hctx) error {
		item, err := readObject(".ai-org/work-items/t-obs.json")
		if err != nil {
			return err
		}
		head, ok := os.LookupEnv("HEAD")
		if !ok {
			head = "undefined"
		}
		text := strings.ReplaceAll(h.arg(1), "@HEAD@", head)
		text = strings.ReplaceAll(text, "@SHA64@", strings.Repeat("a", 64))
		text = strings.ReplaceAll(text, "@SHA24@", strings.Repeat("b", 24))
		over, err := parseJSON(text)
		if err != nil {
			return err
		}
		return writeText(h.arg(0), compactJSON(mergeObject(observeBase("t-obs", item.Get("version")), jsv.Obj(over))))
	})
	// sized OUT FIELD N: writes an observation of t-obs to OUT whose FIELD
	// has size N: characters for source and note, entries for checks.
	register("observe:sized", "sized.mjs", func(h *hctx) error {
		item, err := readObject(".ai-org/work-items/t-obs.json")
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(h.arg(2))
		if err != nil {
			return err
		}
		value := observeBase("t-obs", item.Get("version"))
		if h.arg(1) == "checks" {
			checks := make([]jsv.Value, n)
			for i := range checks {
				checks[i] = jsv.O("name", fmt.Sprintf("c%d", i), "status", "pass", "evidence_ref", nil)
			}
			value.Set("checks", checks)
		} else {
			value.Set(h.arg(1), strings.Repeat("x", n))
		}
		return writeText(h.arg(0), compactJSON(value))
	})
	register("observe:tamper", "tamper.mjs", observeTamper)
}
