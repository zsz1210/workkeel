package main

import (
	"os"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-observation-summary.txtar.

// observationSummaryCand is process.env.CAND ?? "".
func observationSummaryCand() string {
	cand, _ := os.LookupEnv("CAND")
	return cand
}

func init() {
	// obs OUT ID JSON: writes an observation of task ID at its current
	// version to OUT, with JSON merged in. "@CAND@" is $CAND.
	register("observation-summary:obs", "obs.mjs", func(h *hctx) error {
		id := h.arg(1)
		item, err := readObject(".ai-org/work-items/" + id + ".json")
		if err != nil {
			return err
		}
		over, err := parseJSON(strings.ReplaceAll(h.arg(2), "@CAND@", observationSummaryCand()))
		if err != nil {
			return err
		}
		return writeText(h.arg(0), compactJSON(mergeObject(observeBase(id, item.Get("version")), jsv.Obj(over))))
	})
	// iter OUT ID DAY ITERATION KIND GROUP FAILURE METRICS: writes an
	// iteration observation of task ID on $CAND to OUT.
	register("observation-summary:iter", "iter.mjs", func(h *hctx) error {
		id, day, iteration := h.arg(1), h.arg(2), h.arg(3)
		item, err := readObject(".ai-org/work-items/" + id + ".json")
		if err != nil {
			return err
		}
		metrics, err := parseJSON(h.arg(7))
		if err != nil {
			return err
		}
		var cand jsv.Value = jsv.Undefined
		if v, ok := os.LookupEnv("CAND"); ok {
			cand = v
		}
		value := observeBase(id, item.Get("version"))
		value.Set("candidate_revision", cand)
		value.Set("observed_at", day+"T00:00:00.000Z")
		value.Set("sample_kind", h.arg(4))
		value.Set("comparison_group", h.arg(5))
		value.Set("note", "Iteration "+iteration+".")
		value.Set("iteration", jsv.O("id", iteration, "issue_id", "bug-1", "hypothesis", "Cache", "change", "Clear it",
			"conditions_sha256", strings.Repeat("a", 64), "baseline_ref", "notes/log.md", "result_ref", "notes/review.md",
			"resolution", "improved", "failure_kind", h.arg(6), "metrics", metrics))
		return writeText(h.arg(0), compactJSON(value))
	})
	// rec ID JSON [nopins|rename]: stores an observation record of task ID
	// directly, bypassing task observe: the base observation (version 1)
	// with JSON merged in ("@file" reads it from a file), its evidence pins
	// computed from the check files ("nopins" stores none) and its correct
	// digest name ("rename" stores it under another valid name). "clear"
	// removes every record stored this way.
	register("observation-summary:rec", "rec.mjs", func(h *hctx) error {
		id, arg, mode := h.arg(0), h.arg(1), h.arg(2)
		dir := ".ai-org/observations/" + id
		marker := os.Getenv("WORK") + "/records-" + id + ".json"
		stored := []jsv.Value{}
		if text, err := readText(marker); err == nil {
			v, err := parseJSON(text)
			if err != nil {
				return err
			}
			var ok bool
			if stored, ok = jsv.Arr(v); !ok {
				return errNotArray(marker)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if arg == "clear" {
			for _, n := range stored {
				if err := os.Remove(dir + "/" + jsString(n)); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
			if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		text := arg
		if strings.HasPrefix(arg, "@") {
			t, err := readText(arg[1:])
			if err != nil {
				return err
			}
			text = t
		}
		over, err := parseJSON(strings.ReplaceAll(text, "@CAND@", observationSummaryCand()))
		if err != nil {
			return err
		}
		base := observeBase(id, float64(1))
		base.Set("note", "Stored.")
		value := mergeObject(base, jsv.Obj(over))
		var refs []string
		if checks, ok := arrayAt(value, "checks"); ok {
			for _, c := range checks {
				if s, ok := jsv.Str(jsv.Get(c, "evidence_ref")); ok {
					refs = append(refs, s)
				}
			}
		}
		for _, ref := range []jsv.Value{jsv.Get(value.Get("pre_delivery_review"), "evidence_ref"),
			jsv.Get(value.Get("iteration"), "baseline_ref"), jsv.Get(value.Get("iteration"), "result_ref")} {
			if s, ok := jsv.Str(ref); ok {
				refs = append(refs, s)
			}
		}
		evidence := []jsv.Value{}
		if mode != "nopins" {
			for _, path := range refs {
				sum, err := fileSHA256(path)
				if err != nil {
					return err
				}
				evidence = append(evidence, jsv.O("path", path, "sha256", sum))
			}
		}
		record := jsv.O("value", value, "evidence", evidence)
		sum := sha256Hex([]byte(formatJSON(record)))
		name := sum + ".json"
		if mode == "rename" {
			name = strings.Repeat("f", 64) + ".json"
		}
		if err := os.MkdirAll(dir, 0o777); err != nil {
			return err
		}
		if err := writeText(dir+"/"+name, formatJSON(jsv.O("record", record, "sha256", sum))); err != nil {
			return err
		}
		return writeText(marker, compactJSON(append(stored, name)))
	})
	register("observation-summary:tamper", "tamper.mjs", observeTamper)
	// drop-agent AGENT: removes AGENT from the project policy in
	// workkeel.lock.
	register("observation-summary:drop-agent", "drop-agent.mjs", func(h *hctx) error {
		lock, err := readObject("workkeel.lock")
		if err != nil {
			return err
		}
		policy := objectAt(lock, "policy")
		agents, ok := arrayAt(policy, "agents")
		if !ok {
			return errNotArray("policy.agents")
		}
		kept := []jsv.Value{}
		for _, a := range agents {
			if !jsv.StrictEqual(jsv.Get(a, "agent_id"), h.arg(0)) {
				kept = append(kept, a)
			}
		}
		policy.Set("agents", kept)
		return writeText("workkeel.lock", formatJSON(lock))
	})
}
