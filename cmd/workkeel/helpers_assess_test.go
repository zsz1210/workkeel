package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-assess.txtar.

// assessContract is the complete task contract make-task starts from.
func assessContract(id string) *jsv.Object {
	return jsv.O(
		"schema_version", "workkeel.task-contract/v2", "id", id, "goal", "Assess the work",
		"scope", jsv.O("include", jsv.A("Assess the work"), "exclude", jsv.A()),
		"actor", jsv.O("agent_id", "builder", "principal_id", "owner"), "state", "intake", "dependencies", jsv.A(),
		"acceptance", jsv.O("criteria", jsv.A("The guide exists"), "evidence", jsv.A()),
		"verification", jsv.O("risk_tier", "standard", "separation", "distinct-agent", "implementer", nil, "reviewer", nil, "candidate_revision", nil),
		"handoff", nil,
		"environment", jsv.O("cwd", ".", "read_paths", jsv.A("."), "write_paths", jsv.A("docs"), "tools", jsv.A(), "resources", jsv.A(),
			"network", jsv.O("mode", "none", "hosts", jsv.A()), "external_actions", jsv.A(),
			"data", jsv.O("classification", "internal", "model_access", "none", "policy_refs", jsv.A())),
		"authorization", jsv.O("approved_by", "owner", "approval_ref", nil, "operations", jsv.A("read", "write"), "expires_at", nil),
		"skills", jsv.A(),
		"execution", jsv.O("runtime", jsv.O("kind", "host-owned", "adapter_id", nil, "required_features", jsv.A()), "model_connection", jsv.O("kind", "native")),
	)
}

// assessShaRef is the file named by "@sha:FILE@" (value.replace(/^@sha:(.+)@$/, ...)):
// FILE is at least one character with no line terminator.
func assessShaRef(s string) (string, bool) {
	if len(s) < 7 || !strings.HasPrefix(s, "@sha:") || !strings.HasSuffix(s, "@") {
		return "", false
	}
	file := s[5 : len(s)-1]
	if strings.ContainsAny(file, "\n\r  ") {
		return "", false
	}
	return file, true
}

// assessEnvValue is process.env[name] as a String.replace replacement:
// "undefined" when unset.
func assessEnvValue(name string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return "undefined"
}

// assessInput builds the assessment input of assess-input: id is the task,
// template the JSON template.
func assessInput(h *hctx, id, template string) (string, error) {
	sha := func(file string) (string, error) { return fileSHA256(file) }
	cmd := execCommand("workkeel", "task", "assess", ".", "--id", id)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, h.stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("workkeel task assess: %w", err)
	}
	assessed, err := parseJSON(out.String())
	if err != nil {
		return "", err
	}
	repo := jsv.Get(assessed, "repository_observed")
	if jsv.IsNullish(repo) {
		return "", fmt.Errorf("no repository_observed")
	}
	observed := jsv.Obj(jsv.Get(repo, "dimensions"))
	if observed == nil {
		observed = jsv.NewObject()
	}
	pin := func(path string) (jsv.Value, error) {
		sum, err := sha(path)
		if err != nil {
			return nil, err
		}
		return jsv.O("path", path, "sha256", sum), nil
	}
	env := func() (*jsv.Object, error) {
		var pins [4]jsv.Value
		for i, p := range []string{"tests/a.test.js", "oracle/o.json", "inputs/i.json", "config/c.json"} {
			v, err := pin(p)
			if err != nil {
				return nil, err
			}
			pins[i] = v
		}
		return jsv.O("tests", jsv.A(pins[0]), "oracles", jsv.A(pins[1]), "inputs", jsv.A(pins[2]),
			"runtime", jsv.A(jsv.O("name", "node", "version", "24")), "tools", jsv.A(jsv.O("name", "git", "version", "2")),
			"packages", jsv.A(), "command", "npm test", "configuration", jsv.A(pins[3])), nil
	}
	record, err := readObject(".ai-org/work-items/" + id + ".json")
	if err != nil {
		return "", err
	}
	measurement := func(mid jsv.Value) (*jsv.Object, error) {
		e, err := env()
		if err != nil {
			return nil, err
		}
		criteria, ok := arrayAt(objectAt(objectAt(record, "contract"), "acceptance"), "criteria")
		if !ok {
			return nil, errNotArray("contract.acceptance.criteria")
		}
		coverage := make([]jsv.Value, len(criteria))
		for i, c := range criteria {
			coverage[i] = jsv.O("criterion", c, "extent", "complete")
		}
		logSum, err := sha("capture/log.txt")
		if err != nil {
			return nil, err
		}
		return jsv.O("id", mid, "dimensions", mergeObject(observed, e), "coverage", coverage, "status", "pass",
			"provenance", jsv.O("kind", "captured", "source", "npm test", "actor", jsv.O("agent_id", "builder", "principal_id", "owner"),
				"files", jsv.A(jsv.O("path", "capture/log.txt", "sha256", logSum)), "completed", true, "exit_code", float64(0))), nil
	}
	var expand func(v jsv.Value) (jsv.Value, error)
	expand = func(v jsv.Value) (jsv.Value, error) {
		if s, ok := v.(string); ok {
			if s == "@ENV@" {
				return env()
			}
			if file, ok := assessShaRef(s); ok {
				sum, err := sha(file)
				if err != nil {
					return nil, err
				}
				s = sum
			}
			s = strings.Replace(s, "@HEAD@", assessEnvValue("HEAD"), 1)
			return strings.Replace(s, "@BASE@", assessEnvValue("BASE"), 1), nil
		}
		if a, ok := jsv.Arr(v); ok {
			out := make([]jsv.Value, len(a))
			for i, e := range a {
				x, err := expand(e)
				if err != nil {
					return nil, err
				}
				out[i] = x
			}
			return out, nil
		}
		if o := jsv.Obj(v); o != nil {
			fields := jsv.NewObject()
			for _, k := range o.Keys() {
				x, err := expand(o.Get(k))
				if err != nil {
					return nil, err
				}
				fields.Set(k, x)
			}
			if o.Has("$meas") {
				rest := fields.Clone()
				rest.Delete("$meas")
				m, err := measurement(fields.Get("$meas"))
				if err != nil {
					return nil, err
				}
				return deepMerge(m, rest), nil
			}
			if o.Has("$env") {
				rest := fields.Clone()
				rest.Delete("$env")
				e, err := env()
				if err != nil {
					return nil, err
				}
				return mergeObject(e, rest), nil
			}
			return fields, nil
		}
		return v, nil
	}
	text := strings.ReplaceAll(strings.ReplaceAll(template, "1e400", `"@INF@"`), "1E2", `"@HUNDRED@"`)
	parsed, err := parseJSON(text)
	if err != nil {
		return "", err
	}
	expanded, err := expand(parsed)
	if err != nil {
		return "", err
	}
	input := mergeObject(jsv.O("schema_version", "workkeel.review-assessment-input/v1"), jsv.Obj(expanded))
	json := compactJSON(input)
	json = strings.Replace(json, `"@INF@"`, "1e400", 1)
	return strings.Replace(json, `"@HUNDRED@"`, "1E2", 1), nil
}

func init() {
	// assess:make-task ID JSON creates task ID with task create from a base
	// contract deeply merged with JSON. The record holds the time of the
	// create, so the cross-check cannot compare it.
	registerNoCross("assess:make-task", "make-task.mjs", func(h *hctx) error {
		id := h.arg(0)
		over, err := parseJSON(h.arg(1))
		if err != nil {
			return err
		}
		contract := deepMerge(assessContract(id), over)
		if err := os.MkdirAll(".workkeel", 0o777); err != nil {
			return err
		}
		if err := writeText(".workkeel/"+id+".json", prettyJSON(contract)); err != nil {
			return err
		}
		if err := writeText(".workkeel/"+id+"-request.json", compactJSON(jsv.O("operation_id", "create-"+id, "expected_version", float64(0),
			"actor", jsv.O("agent_id", "builder", "principal_id", "owner")))); err != nil {
			return err
		}
		cmd := execCommand("workkeel", "task", "create", ".", "--source", ".workkeel/"+id+".json", "--request", ".workkeel/"+id+"-request.json")
		cmd.Stderr = h.stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("workkeel task create: %w", err)
		}
		return nil
	})
	// assess:assess-input OUT ID TEMPLATE writes an assessment input for
	// task ID to OUT from the JSON TEMPLATE ("@file:PATH" reads it from
	// PATH): "@sha:PATH@" is the SHA-256 of that file, "@HEAD@" and
	// "@BASE@" are $HEAD and $BASE, "@ENV@" the default measurement
	// environment, an object with "$env" that environment merged with the
	// object, and an object with "$meas": ID a compatible complete
	// measurement merged with the object. Observed dimensions come from
	// task assess.
	register("assess:assess-input", "assess-input.mjs", func(h *hctx) error {
		template := h.arg(2)
		if strings.HasPrefix(template, "@file:") {
			text, err := readText(template[6:])
			if err != nil {
				return err
			}
			template = text
		}
		json, err := assessInput(h, h.arg(1), template)
		if err != nil {
			return err
		}
		return writeText(h.arg(0), json)
	})
	// assess:bulk N OUT writes N small files under bulk/ and, to OUT, an
	// input template whose measurements pin them 64 at a time as tests.
	register("assess:bulk", "bulk.mjs", func(h *hctx) error {
		n, err := materialCount(h.arg(0))
		if err != nil {
			return err
		}
		if err := os.MkdirAll("bulk", 0o777); err != nil {
			return err
		}
		pins := make([]jsv.Value, n)
		for i := range pins {
			file := fmt.Sprintf("bulk/f%d.txt", i)
			content := fmt.Sprintf("file %d", i)
			if err := writeText(file, content); err != nil {
				return err
			}
			pins[i] = jsv.O("path", file, "sha256", sha256Hex([]byte(content)))
		}
		measurements := []jsv.Value{}
		for i := 0; i < n; i += 64 {
			end := min(i+64, n)
			measurements = append(measurements, jsv.O("$meas", fmt.Sprintf("bulk-%d", i),
				"dimensions", jsv.O("tests", append([]jsv.Value{}, pins[i:end]...))))
		}
		return writeText(h.arg(1), compactJSON(jsv.O("impact_ref", "approval/impact.json", "measurements", measurements)))
	})
	// assess:sized OUT blocker N TEXT | OUT blockers N writes an input with
	// one blocker of TEXT repeated N times, or N distinct blockers.
	register("assess:sized", "sized.mjs", func(h *hctx) error {
		n, err := materialCount(h.arg(2))
		if err != nil {
			return err
		}
		var blockers []jsv.Value
		if h.arg(1) == "blocker" {
			blockers = jsv.A(strings.Repeat(h.arg(3), n))
		} else {
			blockers = make([]jsv.Value, n)
			for i := range blockers {
				blockers[i] = fmt.Sprintf("b%d", i)
			}
		}
		return writeText(h.arg(0), compactJSON(jsv.O("schema_version", "workkeel.review-assessment-input/v1", "blockers", blockers)))
	})
	// assess:policy writes the current policy with one more agent and
	// distinct-principal review separation to policy.json.
	register("assess:policy", "policy.mjs", func(h *hctx) error {
		lock, err := readObject("workkeel.lock")
		if err != nil {
			return err
		}
		policy := objectAt(lock, "policy")
		agents, ok := arrayAt(policy, "agents")
		if !ok {
			return errNotArray("policy.agents")
		}
		policy.Set("agents", append(agents, jsv.O("agent_id", "helper", "principal_id", "owner", "model_family", "gemini")))
		policy.Set("review_separation", "distinct-principal")
		return writeText("policy.json", prettyJSON(policy))
	})
	// assess:stage-raw N WIDTH replaces the index entries under raw/ with N
	// entries whose names hold WIDTH 0xff bytes each (not UTF-8; no files on
	// disk).
	register("assess:stage-raw", "stage-raw.mjs", func(h *hctx) error {
		blob, err := utf8GitInput(nil, "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		if _, err := utf8GitInput(nil, "rm", "-q", "--cached", "-r", "--ignore-unmatch", "raw"); err != nil {
			return err
		}
		n, err := materialCount(h.arg(0))
		if err != nil {
			return err
		}
		width, err := materialCount(h.arg(1))
		if err != nil {
			return err
		}
		var lines bytes.Buffer
		for i := 0; i < n; i++ {
			fmt.Fprintf(&lines, "100644 %s\traw/%d-%s\n", blob, i, bytes.Repeat([]byte{0xff}, width))
		}
		_, err = utf8GitInput(lines.Bytes(), "update-index", "--index-info")
		return err
	})
}
