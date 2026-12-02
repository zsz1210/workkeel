package native

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The task contract JSON schema of the Workkeel 2.x module task-contract
// (taskContractSchema, compiled by Ajv with allErrors, strict and
// ownProperties), checked in Go.
//
// The verdict is Ajv's: a document is valid exactly when Ajv accepts it. The
// messages are Workkeel's own (user decision D5 = B for 3.0), not Ajv's text.
// Each problem is one entry, "<path> <problem>", where <path> is the JSON
// Pointer of the value (RFC 6901, "/" for the whole document), as the
// contract's other validation errors are written:
//
//	/scope/include is required
//	/scope/extra is not an allowed field
//	/goal must be a non-blank string
//	/actor must be an object or null
//	/id must be an identifier (a letter or digit, then letters, digits, ".", "_" or "-")
//	/state must be one of "intake", "spec", ...
//	/scope/include must list at least 1 item
//	/scope/include/2 repeats item 0
//	/execution/model_connection/kind must be "native"
//	/authorization/expires_at must be an RFC 3339 date-time with a time zone, or null
//
// A wrong schema_version keeps the existing Workkeel message, "/schema_version
// <value> is unsupported; this Workkeel reads workkeel.task-contract/v2".
// Problems are listed depth first in schema property order, each object's
// unknown fields after its listed ones. Callers join them with "; ".

type schemaNode interface {
	// validate appends the problems of v at path to errs. orNull reports that
	// null is also accepted here, for the wording of a type problem.
	validate(v jsv.Value, path string, orNull bool, errs *[]string)
}

// pointerToken escapes a property name for a JSON Pointer (RFC 6901).
func pointerToken(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, "~", "~0"), "/", "~1")
}

// unknownName is a property name as written in a message: at most 80 code
// points, so a long name cannot flood the message.
func unknownName(name string) string {
	n := 0
	for i := 0; i < len(name); {
		_, size := jsv.DecodeRune(name[i:])
		if n == 80 {
			return name[:i] + "…"
		}
		n++
		i += size
	}
	return name
}

func displayPath(path string) string {
	if path == "" {
		return "/"
	}
	return path
}

func addProblem(errs *[]string, path, problem string, orNull bool) {
	if orNull {
		problem += " or null"
	}
	*errs = append(*errs, displayPath(path)+" must be "+problem)
}

// schemaText is {type: "string", minLength: 1, pattern: "\\S"}: a string
// with a character that is not JavaScript white space (Ajv's pattern uses
// the u flag; minLength counts code points and is implied by it).
type schemaText struct{}

func (schemaText) validate(v jsv.Value, path string, orNull bool, errs *[]string) {
	s, ok := v.(string)
	if !ok || !jsv.HasNonSpace(s) {
		addProblem(errs, path, "a non-blank string", orNull)
	}
}

// schemaPattern is {type: "string", pattern}. The patterns here are ASCII and
// anchored at both ends, so Go's RE2 and JavaScript's u-flag RegExp agree.
type schemaPattern struct {
	re   *regexp.Regexp
	want string
}

func (p schemaPattern) validate(v jsv.Value, path string, orNull bool, errs *[]string) {
	s, ok := v.(string)
	if !ok || !p.re.MatchString(s) {
		addProblem(errs, path, p.want, orNull)
	}
}

// schemaEnum is {enum: [...]} of strings; one value is {const: value}.
type schemaEnum []string

func (e schemaEnum) validate(v jsv.Value, path string, orNull bool, errs *[]string) {
	if s, ok := v.(string); ok && contains(e, s) {
		return
	}
	quoted := make([]string, len(e))
	for i, s := range e {
		quoted[i] = strconv.Quote(s)
	}
	if len(e) == 1 {
		addProblem(errs, path, quoted[0], orNull)
		return
	}
	addProblem(errs, path, "one of "+strings.Join(quoted, ", "), orNull)
}

// schemaDateTime is {type: "string", format: "date-time"} with ajv-formats.
type schemaDateTime struct{}

func (schemaDateTime) validate(v jsv.Value, path string, orNull bool, errs *[]string) {
	if !dateTimeFormat(v) {
		addProblem(errs, path, "an RFC 3339 date-time with a time zone", orNull)
	}
}

// schemaNullable is {anyOf: [schema, {type: "null"}]}.
type schemaNullable struct{ inner schemaNode }

func (n schemaNullable) validate(v jsv.Value, path string, _ bool, errs *[]string) {
	if v != nil {
		n.inner.validate(v, path, true, errs)
	}
}

// schemaArray is {type: "array", items, uniqueItems: true, minItems}.
type schemaArray struct {
	items    schemaNode
	minItems int
}

func (a schemaArray) validate(v jsv.Value, path string, orNull bool, errs *[]string) {
	items, ok := jsv.Arr(v)
	if !ok {
		addProblem(errs, path, "an array", orNull)
		return
	}
	if len(items) < a.minItems {
		*errs = append(*errs, displayPath(path)+" must list at least "+strconv.Itoa(a.minItems)+" item")
	}
	// Every item schema here takes only strings, so string equality is Ajv's
	// deep equality for every array that can be valid.
	first := map[string]int{}
	for i, item := range items {
		itemPath := path + "/" + strconv.Itoa(i)
		a.items.validate(item, itemPath, false, errs)
		if s, ok := item.(string); ok {
			if j, seen := first[s]; seen {
				*errs = append(*errs, itemPath+" repeats item "+strconv.Itoa(j))
			} else {
				first[s] = i
			}
		}
	}
}

type contractField struct {
	name   string
	schema schemaNode
}

// schemaObject is object() in the Workkeel 2.x module task-contract: {type:
// "object", properties, required: every property, additionalProperties: false}.
type schemaObject []contractField

func (o schemaObject) validate(v jsv.Value, path string, orNull bool, errs *[]string) {
	obj := jsv.Obj(v)
	if obj == nil {
		addProblem(errs, path, "an object", orNull)
		return
	}
	known := make([]string, len(o))
	for i, f := range o {
		known[i] = f.name
		fieldPath := path + "/" + pointerToken(f.name)
		if !obj.Has(f.name) {
			*errs = append(*errs, fieldPath+" is required")
			continue
		}
		f.schema.validate(obj.Get(f.name), fieldPath, false, errs)
	}
	for _, name := range obj.Keys() {
		if !contains(known, name) {
			*errs = append(*errs, path+"/"+pointerToken(unknownName(name))+" is not an allowed field")
		}
	}
}

// schemaKinds is model_connection: {oneOf: [...]} of objects told apart by
// the const of their "kind" property. At most one branch can match, so
// "exactly one" is "the branch its kind names matches".
type schemaKinds []schemaObject

func (k schemaKinds) validate(v jsv.Value, path string, orNull bool, errs *[]string) {
	obj := jsv.Obj(v)
	if obj == nil {
		addProblem(errs, path, "an object", orNull)
		return
	}
	names := make([]string, len(k))
	for i, branch := range k {
		names[i] = branch[0].schema.(schemaEnum)[0]
		if obj.Get("kind") == names[i] {
			branch.validate(v, path, false, errs)
			return
		}
	}
	if !obj.Has("kind") {
		*errs = append(*errs, path+"/kind is required")
		return
	}
	schemaEnum(names).validate(obj.Get("kind"), path+"/kind", false, errs)
}

// schemaVersion is {const: TASK_CONTRACT_SCHEMA} with the message
// validateTaskContract writes for it.
type schemaVersion struct{}

func (schemaVersion) validate(v jsv.Value, path string, _ bool, errs *[]string) {
	if v == taskContractSchema {
		return
	}
	shown, ok := v.(string)
	if !ok {
		shown = jsv.Compact(v)
	}
	if units := jsv.UTF16(shown); len(units) > 80 {
		shown = jsv.FromUTF16(units[:80])
	}
	*errs = append(*errs, path+" "+shown+" is unsupported; this Workkeel reads "+taskContractSchema)
}

var (
	schemaIdentifier = schemaPattern{regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`),
		`an identifier (a letter or digit, then letters, digits, ".", "_" or "-")`}
	schemaRevision = schemaPattern{regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`),
		"a full commit ID (40 or 64 lowercase hexadecimal characters)"}
	schemaCredentialEnv = schemaPattern{regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`),
		`an environment variable name ("A"-"Z", "0"-"9" and "_", not starting with a digit)`}
	schemaIdentifiers = schemaArray{items: schemaIdentifier}
	schemaStrings     = schemaArray{items: schemaText{}}
	schemaNonempty    = schemaArray{items: schemaText{}, minItems: 1}
	schemaActor       = schemaObject{{"agent_id", schemaIdentifier}, {"principal_id", schemaNullable{schemaIdentifier}}}

	taskContractSchemaTree = schemaObject{
		{"schema_version", schemaVersion{}}, {"id", schemaIdentifier}, {"goal", schemaText{}},
		{"scope", schemaObject{{"include", schemaNonempty}, {"exclude", schemaStrings}}},
		{"actor", schemaNullable{schemaActor}},
		{"state", schemaEnum{"intake", "spec", "design", "build", "test", "eval", "independent_qa", "release_gate", "done", "concluded", "blocked", "cancelled"}},
		{"dependencies", schemaIdentifiers},
		{"acceptance", schemaObject{{"criteria", schemaNonempty}, {"evidence", schemaStrings}}},
		{"verification", schemaObject{
			{"risk_tier", schemaNullable{schemaEnum{"low", "standard", "high", "critical"}}},
			{"separation", schemaEnum{"unresolved", "distinct-agent", "distinct-principal", "none"}},
			{"implementer", schemaNullable{schemaActor}}, {"reviewer", schemaNullable{schemaActor}},
			{"candidate_revision", schemaNullable{schemaRevision}}}},
		{"handoff", schemaNullable{schemaObject{
			{"from_actor", schemaNullable{schemaActor}}, {"to_actor", schemaNullable{schemaActor}}, {"revision", schemaRevision},
			{"summary", schemaNullable{schemaText{}}}, {"evidence", schemaNonempty}, {"unresolved", schemaStrings},
			{"next_action", schemaNullable{schemaText{}}}}}},
		{"environment", schemaNullable{schemaObject{
			{"cwd", schemaText{}}, {"read_paths", schemaStrings}, {"write_paths", schemaStrings},
			{"tools", schemaIdentifiers}, {"resources", schemaIdentifiers},
			{"network", schemaObject{{"mode", schemaEnum{"none", "allowlist"}}, {"hosts", schemaStrings}}},
			{"external_actions", schemaIdentifiers},
			{"data", schemaObject{{"classification", schemaEnum{"public", "internal", "sensitive"}},
				{"model_access", schemaEnum{"none", "approved-connection"}}, {"policy_refs", schemaStrings}}}}}},
		{"authorization", schemaNullable{schemaObject{
			{"approved_by", schemaIdentifier}, {"approval_ref", schemaNullable{schemaText{}}},
			{"operations", schemaArray{items: schemaEnum{"read", "write", "execute", "network", "external"}, minItems: 1}},
			{"expires_at", schemaNullable{schemaDateTime{}}}}}},
		{"skills", schemaStrings},
		{"execution", schemaObject{
			{"runtime", schemaObject{{"kind", schemaEnum{"host-owned", "adapter"}}, {"adapter_id", schemaNullable{schemaIdentifier}},
				{"required_features", schemaIdentifiers}}},
			{"model_connection", schemaKinds{
				{{"kind", schemaEnum{"native"}}},
				{{"kind", schemaEnum{"gateway"}}, {"provider", schemaEnum{"litellm", "openai-compatible"}},
					{"base_url", schemaText{}}, {"model", schemaText{}}, {"selection", schemaEnum{"fixed"}},
					{"credential_env", schemaCredentialEnv}},
				{{"kind", schemaEnum{"policy"}}, {"policy_ref", schemaText{}}},
				{{"kind", schemaEnum{"codex-subscription"}}, {"model", schemaIdentifier},
					{"effort", schemaEnum{"low", "medium", "high", "xhigh", "max", "ultra"}}},
			}}}},
	}
)

// contractSchemaErrors lists the schema problems of a task contract document;
// none means Ajv accepts it.
func contractSchemaErrors(doc jsv.Value) []string {
	var errs []string
	taskContractSchemaTree.validate(doc, "", false, &errs)
	return errs
}
