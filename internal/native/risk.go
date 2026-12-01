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

// maxRisk is maxRisk in the Workkeel 2.x module workkeel-risk.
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

// taskRisk is taskRisk in the Workkeel 2.x module workkeel-risk.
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

// fileRisk is fileRisk in the Workkeel 2.x module workkeel-risk: the highest
// matching tier of an exact changed file, else its default tier.
func fileRisk(rules []*riskRule, file string) jsv.Value {
	var hits []jsv.Value
	for _, rule := range rules {
		if rule.test(file) {
			hits = append(hits, rule.tier)
		}
	}
	if len(hits) > 0 {
		return maxRisk(hits...)
	}
	return defaultTier(file)
}

// rootRisk is rootRisk in the Workkeel 2.x module workkeel-risk: a write root
// matched by a pattern, or inside the base of a "base/**" pattern, takes its
// tier.
func rootRisk(rules []*riskRule, root string) jsv.Value {
	var hits []jsv.Value
	for _, rule := range rules {
		if rule.test(root) || rule.tree != "" && root != "." && under(root, rule.tree) {
			hits = append(hits, rule.tier)
		}
	}
	if len(hits) > 0 {
		return maxRisk(hits...)
	}
	return defaultTier(root)
}

// contractRiskFloor is contractRiskFloor in the Workkeel 2.x module
// workkeel-risk. A risk_paths pattern outside the supported grammar is an
// error.
func contractRiskFloor(policy jsv.Value, contract *jsv.Object) (jsv.Value, error) {
	rules, err := riskRules(policy)
	if err != nil {
		return nil, err
	}
	env := contract.Get("environment")
	roots, _ := jsv.Arr(jsv.Get(env, "write_paths"))
	var floor jsv.Value = "low"
	if len(roots) > 0 {
		tiers := make([]jsv.Value, len(roots))
		for i, r := range roots {
			tiers[i] = rootRisk(rules, r.(string))
		}
		floor = maxRisk(tiers...)
	}
	if jsv.Get(jsv.Get(env, "data"), "classification") == "sensitive" {
		floor = maxRisk(floor, "high")
	}
	return floor, nil
}

// candidateRisk is candidateRisk in the Workkeel 2.x module workkeel-risk: the
// tier of the files a candidate changed and up to 32 of the paths at that tier.
// Administrative records have no default tier but never escape an explicit
// risk_paths entry.
func candidateRisk(rules []*riskRule, files, administrative []string) (jsv.Value, []jsv.Value) {
	var scoredFiles []string
	var tiers []jsv.Value
	for _, f := range files {
		scoredFiles = append(scoredFiles, f)
		tiers = append(tiers, fileRisk(rules, f))
	}
	for _, f := range administrative {
		var hits []jsv.Value
		for _, rule := range rules {
			if rule.test(f) {
				hits = append(hits, rule.tier)
			}
		}
		if len(hits) > 0 {
			scoredFiles = append(scoredFiles, f)
			tiers = append(tiers, maxRisk(hits...))
		}
	}
	if len(tiers) == 0 {
		return "low", []jsv.Value{}
	}
	tier := maxRisk(tiers...)
	paths := []jsv.Value{}
	for i, f := range scoredFiles {
		if tiers[i] == tier && len(paths) < 32 {
			paths = append(paths, f)
		}
	}
	return tier, paths
}

// assertTaskRisk is assertTaskRisk in the Workkeel 2.x module workkeel-risk.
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

// assertCriticalApprovalRecord is assertCriticalApprovalRecord in the Workkeel
// 2.x module workkeel-risk.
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
