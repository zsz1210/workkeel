package native

import (
	"math"
	"regexp"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The review assessment input schema of src/workkeel-review-assessment.mjs.
// Ajv reports only whether the input is valid (the error is fixed text), so
// each schema here is a predicate.

type schemaCheck func(jsv.Value) bool

// assessText is text: a string of 1 to 2000 code points (Ajv counts a
// surrogate pair once) with a character that is not whitespace (\S with the
// u flag).
func assessText(v jsv.Value) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	n := jsv.CodePoints(s)
	return n >= 1 && n <= 2000 && jsv.HasNonSpace(s)
}

func patternCheck(re *regexp.Regexp) schemaCheck {
	return func(v jsv.Value) bool {
		s, ok := v.(string)
		return ok && re.MatchString(s)
	}
}

func enumCheck(values ...string) schemaCheck {
	return func(v jsv.Value) bool {
		s, ok := v.(string)
		return ok && contains(values, s)
	}
}

type schemaField struct {
	name  string
	check schemaCheck
}

// objectCheck is object(properties): every property required, no others.
func objectCheck(fields ...schemaField) schemaCheck {
	return func(v jsv.Value) bool {
		o := jsv.Obj(v)
		if o == nil || o.Len() != len(fields) {
			return false
		}
		for _, f := range fields {
			if !o.Has(f.name) || !f.check(o.Get(f.name)) {
				return false
			}
		}
		return true
	}
}

// listCheck is list(items, minItems): at most 64 unique items.
func listCheck(item schemaCheck, minItems int) schemaCheck {
	return func(v jsv.Value) bool {
		a, ok := jsv.Arr(v)
		if !ok || len(a) < minItems || len(a) > 64 {
			return false
		}
		for _, e := range a {
			if !item(e) {
				return false
			}
		}
		return uniqueItems(a)
	}
}

func booleanCheck(v jsv.Value) bool { _, ok := v.(bool); return ok }

// integerOrNull is {type: ["integer", "null"]}: Ajv's integer is a finite
// number with no fraction.
func integerOrNull(v jsv.Value) bool {
	if v == nil {
		return true
	}
	n, ok := v.(float64)
	return ok && !math.IsInf(n, 0) && !math.IsNaN(n) && n == math.Trunc(n)
}

var (
	assessDigest   = patternCheck(regexp.MustCompile(`^[a-f0-9]{64}$`))
	assessRevision = patternCheck(regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`))
	assessPin      = objectCheck(schemaField{"path", assessText}, schemaField{"sha256", assessDigest})
	assessVersion  = objectCheck(schemaField{"name", assessText}, schemaField{"version", assessText})
	// environmentFields is environment, in its key order.
	environmentFields = []schemaField{
		{"tests", listCheck(assessPin, 1)}, {"oracles", listCheck(assessPin, 1)}, {"inputs", listCheck(assessPin, 1)},
		{"runtime", listCheck(assessVersion, 1)}, {"tools", listCheck(assessVersion, 1)},
		{"packages", listCheck(assessVersion, 0)}, {"command", assessText}, {"configuration", listCheck(assessPin, 0)},
	}
	assessMeasurement = objectCheck(
		schemaField{"id", assessText},
		schemaField{"dimensions", objectCheck(append([]schemaField{{"candidate_revision", assessRevision}, {"contract_sha256", assessDigest},
			{"policy_sha256", assessDigest}, {"dependency_snapshot_sha256", assessDigest}}, environmentFields...)...)},
		schemaField{"coverage", listCheck(objectCheck(schemaField{"criterion", assessText}, schemaField{"extent", enumCheck("complete", "partial")}), 1)},
		schemaField{"status", enumCheck("pass", "fail", "incomplete", "unknown")},
		schemaField{"provenance", objectCheck(schemaField{"kind", enumCheck("captured", "asserted", "unknown")}, schemaField{"source", assessText},
			schemaField{"actor", objectCheck(schemaField{"agent_id", assessText}, schemaField{"principal_id", assessText})},
			schemaField{"files", listCheck(assessPin, 0)}, schemaField{"completed", booleanCheck}, schemaField{"exit_code", integerOrNull})},
	)
	assessInputProperties = []schemaField{
		{"schema_version", func(v jsv.Value) bool { return v == "workkeel.review-assessment-input/v1" }},
		{"candidate_revision", assessRevision}, {"impact_ref", assessText}, {"current", objectCheck(environmentFields...)},
		{"measurements", listCheck(assessMeasurement, 0)}, {"blockers", listCheck(assessText, 0)},
	}
	assessImpact = objectCheck(schemaField{"schema_version", func(v jsv.Value) bool { return v == "workkeel.review-impact/v1" }},
		schemaField{"task_id", assessText}, schemaField{"approved_by", assessText},
		schemaField{"irreversible_impact", enumCheck("none", "material", "unknown")})
	fileDimensions    = []string{"tests", "oracles", "inputs", "configuration"}
	versionDimensions = []string{"runtime", "tools", "packages"}
)

// validAssessInput is validateInput: an object with only the known
// properties, none required.
func validAssessInput(v jsv.Value) bool {
	o := jsv.Obj(v)
	if o == nil {
		return false
	}
	for _, k := range o.Keys() {
		found := false
		for _, f := range assessInputProperties {
			if f.name == k {
				found = true
				if !f.check(o.Get(k)) {
					return false
				}
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// dimensionName is x.path ?? x.name for a validated pin or version entry.
func dimensionName(entry jsv.Value) jsv.Value {
	if p := jsv.Get(entry, "path"); !jsv.IsNullish(p) {
		return p
	}
	return jsv.Get(entry, "name")
}

// checkAssessInput is checkInput in src/workkeel-review-assessment.mjs.
func checkAssessInput(input jsv.Value) error {
	if !validAssessInput(input) || jsv.Obj(input).Len() > 0 && !jsv.Truthy(jsv.Get(input, "schema_version")) ||
		len(jsv.Compact(input)) > 1024*1024 {
		return plain("Invalid bounded review assessment input or unsupported version")
	}
	o := jsv.Obj(input)
	measurements, _ := jsv.Arr(o.Get("measurements"))
	ids := map[string]bool{}
	for _, m := range measurements {
		ids[jsv.Get(m, "id").(string)] = true
	}
	if len(ids) != len(measurements) {
		return plain("Measurement IDs must be unique")
	}
	var envs []jsv.Value
	if o.Has("current") {
		envs = append(envs, o.Get("current"))
	}
	for _, m := range measurements {
		envs = append(envs, jsv.Get(m, "dimensions"))
	}
	for _, env := range envs {
		for _, key := range append(append([]string{}, fileDimensions...), versionDimensions...) {
			entries, _ := jsv.Arr(jsv.Get(env, key))
			names := map[string]bool{}
			for _, e := range entries {
				names[dimensionName(e).(string)] = true
			}
			if len(names) != len(entries) {
				return plain("Dimension entries must have unique paths or names")
			}
		}
	}
	return nil
}
