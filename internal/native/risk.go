package native

import (
	"regexp"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

func riskRank(v jsv.Value) int {
	s, ok := v.(string)
	if !ok {
		return -1
	}
	for i, t := range riskTiers {
		if t == s {
			return i
		}
	}
	return -1
}

// maxRisk is maxRisk in src/workkeel-risk.mjs.
func maxRisk(tiers ...jsv.Value) jsv.Value {
	var best jsv.Value = "low"
	for _, t := range tiers {
		if riskRank(t) > riskRank(best) {
			best = t
		}
	}
	return best
}

func under(file, root string) bool {
	return root == "." || file == root || strings.HasPrefix(file, root+"/")
}

// taskRisk is taskRisk in src/workkeel-risk.mjs.
func taskRisk(item *jsv.Object) jsv.Value {
	deliveries := []jsv.Value{item.Get("delivery")}
	attempts, _ := jsv.Arr(item.Get("attempts"))
	for _, a := range attempts {
		if jsv.Get(a, "kind") == "rejected" {
			deliveries = append(deliveries, jsv.Get(a, "delivery"))
		}
	}
	tiers := []jsv.Value{jsv.Get(jsv.Get(item.Get("contract"), "verification"), "risk_tier")}
	for _, d := range deliveries {
		t := jsv.Get(jsv.Get(d, "risk"), "tier")
		if jsv.IsNullish(t) {
			t = "low"
		}
		tiers = append(tiers, t)
	}
	return maxRisk(tiers...)
}

var markdownFile = regexp.MustCompile(`(?i)\.md$`)

func defaultTier(file string) string {
	if file != "." && (under(file, "docs") || markdownFile.MatchString(file)) {
		return "low"
	}
	return "standard"
}

// riskPatterns reports whether the policy names any risk_paths pattern. Glob
// matching follows picomatch, which the Go port leaves to Node.
func riskPatterns(policy jsv.Value) bool {
	paths := jsv.Obj(jsv.Get(policy, "risk_paths"))
	if paths == nil {
		return false
	}
	for _, k := range paths.Keys() {
		if items, _ := jsv.Arr(paths.Get(k)); len(items) > 0 {
			return true
		}
	}
	return false
}

// contractRiskFloor is contractRiskFloor in src/workkeel-risk.mjs.
func contractRiskFloor(policy jsv.Value, contract *jsv.Object) (jsv.Value, error) {
	if riskPatterns(policy) {
		return nil, needNode("risk_paths glob matching")
	}
	env := contract.Get("environment")
	roots, _ := jsv.Arr(jsv.Get(env, "write_paths"))
	var floor jsv.Value = "low"
	if len(roots) > 0 {
		tiers := make([]jsv.Value, len(roots))
		for i, r := range roots {
			tiers[i] = defaultTier(r.(string))
		}
		floor = maxRisk(tiers...)
	}
	if jsv.Get(jsv.Get(env, "data"), "classification") == "sensitive" {
		floor = maxRisk(floor, "high")
	}
	return floor, nil
}

// assertTaskRisk is assertTaskRisk in src/workkeel-risk.mjs.
func assertTaskRisk(policy jsv.Value, contract *jsv.Object) error {
	tier := jsv.Get(contract.Get("verification"), "risk_tier")
	floor, err := contractRiskFloor(policy, contract)
	if err != nil {
		return err
	}
	if riskRank(tier) < riskRank(floor) {
		return newError("Task risk_tier %s is below the %s tier required by its write paths or data classification; risk can only be raised", jsString(tier), jsString(floor))
	}
	return assertCriticalApprovalRecord(tier, contract)
}

// assertCriticalApprovalRecord is assertCriticalApprovalRecord in src/workkeel-risk.mjs.
func assertCriticalApprovalRecord(tier jsv.Value, contract *jsv.Object) error {
	if tier == "critical" && !jsv.Truthy(jsv.Get(contract.Get("authorization"), "approval_ref")) {
		return plain("Critical work needs an authorization.approval_ref approval record; cancel and re-create the task with one")
	}
	return nil
}

// jsToString is String(value) where value may be any parsed JSON value. An
// object with its own toString key has no callable toString or valueOf that
// returns a primitive (JSON cannot hold functions, and Object.prototype.valueOf
// returns the object), so ToPrimitive throws a TypeError, also from inside an
// array that Array.prototype.join converts.
func jsToString(v jsv.Value) (string, error) {
	var check func(jsv.Value) bool
	check = func(v jsv.Value) bool {
		switch x := v.(type) {
		case *jsv.Object:
			return !x.Has("toString")
		case []jsv.Value:
			for _, e := range x {
				if !check(e) {
					return false
				}
			}
		}
		return true
	}
	if !check(v) {
		return "", plain("Cannot convert object to primitive value")
	}
	return jsString(v), nil
}

// jsString is String(value) for template literals over JSON values.
func jsString(v jsv.Value) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case float64:
		if x != x {
			return "NaN"
		}
		if x > 1.7976931348623157e308 {
			return "Infinity"
		}
		if x < -1.7976931348623157e308 {
			return "-Infinity"
		}
		return jsv.NumberString(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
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
	return ""
}
