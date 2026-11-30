package native

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

const taskContractSchema = "workkeel.task-contract/v2"

var (
	fullDate = regexp.MustCompile(`^(\d\d\d\d)-(\d\d)-(\d\d)$`)
	fullTime = regexp.MustCompile(`(?i)^(\d\d):(\d\d):(\d\d(?:\.\d+)?)(z|([+-])(\d\d)(?::?(\d\d))?)?$`)
)

// dateTimeFormat is the ajv-formats "date-time" format in full mode.
func dateTimeFormat(v jsv.Value) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	// DATE_TIME_SEPARATOR is /t|\s/i: split on t, T or JavaScript white space.
	var parts []string
	start := 0
	for i := 0; i < len(s); {
		r, size := jsv.DecodeRune(s[i:])
		if r == 't' || r == 'T' || jsv.IsSpace(r) {
			parts = append(parts, s[start:i])
			start = i + size
		}
		i += size
	}
	parts = append(parts, s[start:])
	if len(parts) != 2 {
		return false
	}
	d := fullDate.FindStringSubmatch(parts[0])
	if d == nil {
		return false
	}
	year, _ := strconv.Atoi(d[1])
	month, _ := strconv.Atoi(d[2])
	day, _ := strconv.Atoi(d[3])
	leap := year%4 == 0 && (year%100 != 0 || year%400 == 0)
	days := []int{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	if month < 1 || month > 12 || day < 1 {
		return false
	}
	maxDay := days[month]
	if month == 2 && leap {
		maxDay = 29
	}
	if day > maxDay {
		return false
	}
	t := fullTime.FindStringSubmatch(parts[1])
	if t == nil {
		return false
	}
	hr, _ := strconv.ParseFloat(t[1], 64)
	minute, _ := strconv.ParseFloat(t[2], 64)
	sec, _ := strconv.ParseFloat(t[3], 64)
	tzSign := 1.0
	if t[5] == "-" {
		tzSign = -1
	}
	tzH, tzM := 0.0, 0.0
	if t[6] != "" {
		tzH, _ = strconv.ParseFloat(t[6], 64)
	}
	if t[7] != "" {
		tzM, _ = strconv.ParseFloat(t[7], 64)
	}
	if tzH > 23 || tzM > 59 || t[4] == "" {
		return false
	}
	if hr <= 23 && minute <= 59 && sec < 60 {
		return true
	}
	utcMin := minute - tzM*tzSign
	utcHr := hr - tzH*tzSign
	if utcMin < 0 {
		utcHr--
	}
	return (utcHr == 23 || utcHr == -1) && (utcMin == 59 || utcMin == -1) && sec < 61
}

// contractValidation is the result of validateTaskContract. When the schema
// check fails, errors holds the schema problems (see contractSchemaErrors)
// and nothing else is checked, as in Node.
type contractValidation struct {
	schemaValid bool
	errors      []string
	incomplete  []string
}

func (v contractValidation) valid() bool    { return v.schemaValid && len(v.errors) == 0 }
func (v contractValidation) complete() bool { return v.valid() && len(v.incomplete) == 0 }

var networkHost = regexp.MustCompile(`^(?:localhost|(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)$`)

// simpleGatewayURL is a base URL whose WHATWG parse is plain: scheme, a
// lowercase host or [::1], an optional port and a simple path.
var simpleGatewayURL = regexp.MustCompile(`^(https?)://([a-z0-9.-]+|\[::1\])(?::(\d{1,5}))?(/[A-Za-z0-9._~/-]*)?$`)

var (
	dottedQuad   = regexp.MustCompile(`^(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$`)
	numericLabel = regexp.MustCompile(`^(?:\d+|0x[0-9a-f]*)$`)
)

// canonicalHost reports whether WHATWG URL parsing leaves host unchanged:
// [::1], a dotted-quad IPv4 address without leading zeros, or a domain with
// no empty or numeric labels. Other forms, such as 127.1, 0x7f.0.0.1 or
// 127.000.0.1, are IPv4 addresses WHATWG rewrites, so Node must read them.
func canonicalHost(host string) bool {
	if host == "[::1]" || dottedQuad.MatchString(host) {
		return true
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || numericLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// gatewayHost is new URL(value) for validGatewayUrl: ok reports a valid URL
// for the gateway rules. Other URLs need WHATWG parsing and go to Node.
func gatewayHost(value string) (host string, valid bool, err error) {
	m := simpleGatewayURL.FindStringSubmatch(value)
	if m == nil {
		return "", false, needNode("gateway base_url needs WHATWG URL parsing")
	}
	host = m[2]
	if !canonicalHost(host) {
		return "", false, needNode("gateway host needs WHATWG host parsing: " + host)
	}
	if m[3] != "" {
		if port, _ := strconv.Atoi(m[3]); port > 65535 {
			return "", false, needNode("gateway base_url port")
		}
	}
	loopback := host == "localhost" || host == "127.0.0.1" || host == "[::1]"
	return host, m[1] == "https" || loopback, nil
}

// validateTaskContract is validateTaskContract in src/task-contract.mjs. With
// completeness false it skips the checks that only add incomplete fields and
// need a clock, for callers that read only validity.
func validateTaskContract(doc jsv.Value, now float64, completeness bool) (contractValidation, error) {
	schemaErrors := contractSchemaErrors(doc)
	out := contractValidation{schemaValid: len(schemaErrors) == 0, errors: schemaErrors}
	if !out.schemaValid {
		return out, nil
	}
	d := doc.(*jsv.Object)
	errs := &out.errors
	inc := &out.incomplete
	deps, _ := jsv.Arr(d.Get("dependencies"))
	if valueIn(d.Get("id"), deps) {
		*errs = append(*errs, "/dependencies must not include the task itself")
	}
	if !jsv.Truthy(jsv.Get(d.Get("actor"), "principal_id")) {
		*inc = append(*inc, "actor.principal_id")
	}
	ver := jsv.Obj(d.Get("verification"))
	tier, sep := ver.Get("risk_tier"), ver.Get("separation")
	if tier == nil {
		*inc = append(*inc, "verification.risk_tier")
	}
	if sep == "unresolved" {
		*inc = append(*inc, "verification.separation")
	}
	if (tier == "high" || tier == "critical") && sep == "none" {
		*errs = append(*errs, "/verification high-risk work requires explicit review separation")
	}
	if reviewer := jsv.Obj(ver.Get("reviewer")); reviewer != nil && sep != "none" {
		implementer := jsv.Obj(ver.Get("implementer"))
		if implementer == nil {
			*inc = append(*inc, "verification.implementer")
		} else if implementer.Get("agent_id") == reviewer.Get("agent_id") ||
			sep == "distinct-principal" && (!jsv.Truthy(reviewer.Get("principal_id")) || !jsv.Truthy(implementer.Get("principal_id")) ||
				implementer.Get("principal_id") == reviewer.Get("principal_id")) {
			*errs = append(*errs, "/verification reviewer does not satisfy the declared identity separation")
		}
	}
	if d.Get("state") == "done" {
		if evidence, _ := jsv.Arr(jsv.Get(d.Get("acceptance"), "evidence")); len(evidence) == 0 {
			*inc = append(*inc, "acceptance.evidence")
		}
		if !jsv.Truthy(ver.Get("candidate_revision")) {
			*inc = append(*inc, "verification.candidate_revision")
		}
		if (sep == "distinct-agent" || sep == "distinct-principal") && !jsv.Truthy(jsv.Get(ver.Get("reviewer"), "principal_id")) {
			*inc = append(*inc, "verification.reviewer")
		}
	}
	env := jsv.Obj(d.Get("environment"))
	strs := func(v jsv.Value) []jsv.Value { a, _ := jsv.Arr(v); return a }
	if env == nil {
		*inc = append(*inc, "environment")
	} else {
		if !repositoryPath(env.Get("cwd"), true) {
			*errs = append(*errs, "/environment/cwd must be a normalized repository-relative directory")
		}
		for _, ref := range strs(jsv.Get(env.Get("data"), "policy_refs")) {
			if !repositoryPath(ref, false) {
				*errs = append(*errs, "/environment/data/policy_refs must contain repository-relative paths")
				break
			}
		}
		for _, name := range []string{"read_paths", "write_paths"} {
			for _, p := range strs(env.Get(name)) {
				if !repositoryPath(p, true) {
					*errs = append(*errs, "/environment/"+name+" must contain normalized repository-relative roots without globs")
					break
				}
			}
		}
		network := jsv.Obj(env.Get("network"))
		hosts := strs(network.Get("hosts"))
		if network.Get("mode") == "none" && len(hosts) > 0 || network.Get("mode") == "allowlist" && len(hosts) == 0 {
			*errs = append(*errs, "/environment/network hosts must match mode")
		}
		for _, h := range hosts {
			if !networkHost.MatchString(h.(string)) {
				*errs = append(*errs, "/environment/network/hosts must be explicit hostnames or IPv4 addresses, without wildcards or ports")
				break
			}
		}
	}
	authority := jsv.Obj(d.Get("authorization"))
	if authority == nil {
		*inc = append(*inc, "authorization")
	} else {
		if ref := authority.Get("approval_ref"); ref != nil && !repositoryPath(ref, false) {
			*errs = append(*errs, "/authorization/approval_ref must be a repository-relative evidence path")
		}
		if expires, ok := authority.Get("expires_at").(string); completeness && ok && expires != "" {
			at, err := parseDate(expires)
			if err != nil {
				return out, err
			}
			if at <= now {
				*inc = append(*inc, "authorization.expired")
			}
		}
		if env != nil {
			ops := strs(authority.Get("operations"))
			needed := []struct {
				op string
				n  int
			}{{"read", len(strs(env.Get("read_paths")))}, {"write", len(strs(env.Get("write_paths")))}, {"execute", len(strs(env.Get("tools")))},
				{"network", len(strs(jsv.Get(env.Get("network"), "hosts")))}, {"external", len(strs(env.Get("external_actions")))}}
			for _, need := range needed {
				if need.n > 0 && !valueIn(need.op, ops) {
					*errs = append(*errs, "/authorization/operations missing "+need.op+" for declared environment")
				}
			}
		}
	}
	execution := jsv.Obj(d.Get("execution"))
	runtime := jsv.Obj(execution.Get("runtime"))
	for _, s := range strs(d.Get("skills")) {
		if !repositoryPath(s, false) {
			*errs = append(*errs, "/skills must contain repository-relative Skill paths")
			break
		}
	}
	kind, adapter := runtime.Get("kind"), runtime.Get("adapter_id")
	if kind == "host-owned" && adapter != nil || kind == "adapter" && adapter == nil {
		*errs = append(*errs, "/execution/runtime/adapter_id must match runtime kind")
	}
	model := jsv.Obj(execution.Get("model_connection"))
	modelAccess := jsv.Get(jsv.Get(d.Get("environment"), "data"), "model_access")
	switch model.Get("kind") {
	case "codex-subscription":
		if adapter != "codex-app-server" || modelAccess != "approved-connection" {
			*errs = append(*errs, "/execution/model_connection Codex subscription requires its adapter and approved model data access")
		}
	case "policy":
		ref := model.Get("policy_ref")
		if !repositoryPath(ref, false) || !valueIn(ref, strs(jsv.Get(jsv.Get(d.Get("environment"), "data"), "policy_refs"))) {
			*errs = append(*errs, "/execution/model_connection policy must be a pinned task data-policy reference")
		}
		if kind != "adapter" {
			*errs = append(*errs, "/execution/model_connection policy requires a registered runtime adapter")
		}
	case "gateway":
		host, urlValid, err := gatewayHost(model.Get("base_url").(string))
		if err != nil {
			return out, err
		}
		if !urlValid {
			*errs = append(*errs, "/execution/model_connection/base_url requires HTTPS or loopback HTTP, with no credentials, query or fragment")
		}
		if kind == "host-owned" {
			*errs = append(*errs, "/execution/model_connection gateway requires an explicitly selected adapter")
		}
		if env != nil {
			network := jsv.Obj(env.Get("network"))
			if modelAccess != "approved-connection" || network.Get("mode") != "allowlist" || urlValid && !valueIn(host, strs(network.Get("hosts"))) {
				*errs = append(*errs, "/execution/model_connection gateway must match the data and network boundaries")
			}
		}
	}
	if handoff := jsv.Obj(d.Get("handoff")); handoff != nil && len(strs(handoff.Get("unresolved"))) > 0 {
		*inc = append(*inc, "handoff.unresolved")
	}
	return out, nil
}
