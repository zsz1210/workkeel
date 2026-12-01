package native

import "github.com/zsz1210/workkeel/internal/jsv"

// writerRecordShape stops on a task record that is not shaped as the
// Workkeel writers produce it. A record can pass assertRecord (schema of the
// contract, hash chain, history) and still hold, say, attempts: {},
// delivery.evidence: {}, an implementer of null, or state "test" without a
// delivery. Node then fails with a TypeError where an operation reads such a
// field, or prints a coerced value; Go's null-safe reads would see an empty
// value instead. task assess and every lifecycle write call this on every
// record they read, right after reading it and before any write, so such a
// record always stops the command. Unknown extra keys are allowed, except on
// attempts (see attemptShaped): neither implementation reads them.
func writerRecordShape(item *jsv.Object) error {
	if !recordShaped(item) || !stateShaped(item) {
		return stopInput("Unsupported task record: a field does not have the shape Workkeel writes")
	}
	return nil
}

// stateShaped checks the fields every writer sets with the state it records
// (createNativeTask and mutateNativeTask in the Workkeel 2.x module
// workkeel-tasks): only a task in build holds a claim; intake has no delivery,
// review, closeout or dependency pins; build has a base and pins but no
// delivery yet; test, release_gate and done carry the delivery, with a failed
// review, a passed one, or none yet in test; done and cancelled have a
// closeout, done one with the closed revision. Base and pins survive release
// and rework, and cancel keeps whatever delivery and review the task had.
func stateShaped(item *jsv.Object) bool {
	claim, delivery, review, closeout := item.Get("claim"), item.Get("delivery"), item.Get("review"), item.Get("closeout")
	judgment := jsv.Get(review, "judgment")
	state := item.Get("state")
	if (claim != nil) != (state == "build") {
		return false
	}
	switch state {
	case "intake":
		return delivery == nil && review == nil && closeout == nil && item.Get("dependency_pins") == nil && !item.Has("pre_claim")
	case "build":
		return isText(item.Get("base_revision")) && item.Get("dependency_pins") != nil && delivery == nil && review == nil && closeout == nil
	case "test":
		return delivery != nil && (review == nil || judgment == "fail") && closeout == nil
	case "release_gate":
		return delivery != nil && judgment == "pass" && closeout == nil
	case "done":
		return delivery != nil && judgment == "pass" && isText(jsv.Get(closeout, "revision"))
	case "cancelled":
		return closeout != nil
	}
	return false
}

func isText(v jsv.Value) bool { _, ok := v.(string); return ok }

func nullOrString(v jsv.Value) bool { return v == nil || isText(v) }

// actorShaped is the actor every writer records: a request actor that
// passed assertActor, so an object with string agent_id and principal_id.
func actorShaped(v jsv.Value) bool {
	o := jsv.Obj(v)
	return o != nil && isText(o.Get("agent_id")) && isText(o.Get("principal_id"))
}

// listOf reports an array whose every entry passes check.
func listOf(v jsv.Value, check func(jsv.Value) bool) bool {
	a, ok := jsv.Arr(v)
	if !ok {
		return false
	}
	for _, e := range a {
		if !check(e) {
			return false
		}
	}
	return true
}

// evidenceRefShaped is refsOf: {path, source}.
func evidenceRefShaped(v jsv.Value) bool {
	o := jsv.Obj(v)
	return o != nil && isText(o.Get("path")) && (o.Get("source") == "candidate" || o.Get("source") == "workspace")
}

func claimShaped(v jsv.Value) bool {
	o := jsv.Obj(v)
	return o != nil && isText(o.Get("id")) && actorShaped(o.Get("actor")) && isText(o.Get("at"))
}

func preClaimShaped(v jsv.Value) bool {
	o := jsv.Obj(v)
	return o != nil && isText(o.Get("base_revision")) && isText(o.Get("head_revision")) &&
		listOf(o.Get("commits"), func(c jsv.Value) bool {
			return jsv.Obj(c) != nil && isText(jsv.Get(c, "revision")) && isText(jsv.Get(c, "subject"))
		})
}

// optional reports a key that is absent or passes check.
func optional(o *jsv.Object, key string, check func(jsv.Value) bool) bool {
	return !o.Has(key) || check(o.Get(key))
}

func deliveryShaped(v jsv.Value) bool {
	o := jsv.Obj(v)
	return o != nil && isText(o.Get("revision")) && isText(o.Get("summary")) && actorShaped(o.Get("implementer")) &&
		isText(o.Get("claim_id")) && listOf(o.Get("evidence"), evidenceRefShaped) &&
		optional(o, "unresolved", func(u jsv.Value) bool { return listOf(u, isText) }) &&
		optional(o, "rollback", isText) &&
		optional(o, "risk", func(r jsv.Value) bool {
			tier, ok := jsv.Get(r, "tier").(string)
			return ok && contains(riskTiers, tier)
		})
}

func reviewShaped(v jsv.Value) bool {
	o := jsv.Obj(v)
	return o != nil && actorShaped(o.Get("actor")) && isText(o.Get("revision")) &&
		(o.Get("judgment") == "pass" || o.Get("judgment") == "fail") && isText(o.Get("summary")) &&
		listOf(o.Get("evidence"), evidenceRefShaped)
}

// closeoutShaped covers both writers: close (with revision and rollback) and
// cancel (without them).
func closeoutShaped(v jsv.Value) bool {
	o := jsv.Obj(v)
	return o != nil && actorShaped(o.Get("actor")) && isText(o.Get("summary")) && listOf(o.Get("evidence"), evidenceRefShaped) &&
		optional(o, "revision", isText) && optional(o, "rollback", isText)
}

// attemptShaped checks an attempt as release and rework write it, with
// exactly their keys: Node reads some fields of every attempt whatever its
// kind (the delivery evidence of each, in assertReviewReport), so a key one
// writer never sets is not an unread extra here.
func attemptShaped(v jsv.Value) bool {
	o := jsv.Obj(v)
	if o == nil || !nullOrString(o.Get("base_revision")) || !isText(o.Get("summary")) || !optional(o, "pre_claim", preClaimShaped) {
		return false
	}
	switch o.Get("kind") {
	case "rejected":
		return onlyKeys(o, "kind", "base_revision", "pre_claim", "delivery", "review", "summary", "rework_mode") &&
			deliveryShaped(o.Get("delivery")) && reviewShaped(o.Get("review")) && optional(o, "rework_mode", isText)
	case "released":
		return onlyKeys(o, "kind", "claim", "base_revision", "pre_claim", "summary") && claimShaped(o.Get("claim"))
	}
	return false
}

// onlyKeys reports an object with no key outside keys.
func onlyKeys(o *jsv.Object, keys ...string) bool {
	for _, k := range o.Keys() {
		if !contains(keys, k) {
			return false
		}
	}
	return true
}

func nullOr(v jsv.Value, check func(jsv.Value) bool) bool { return v == nil || check(v) }

func recordShaped(item *jsv.Object) bool {
	contract := jsv.Obj(item.Get("contract"))
	return contract != nil && jsv.Obj(contract.Get("environment")) != nil && jsv.Obj(contract.Get("authorization")) != nil &&
		listOf(item.Get("authority_pins"), func(p jsv.Value) bool {
			return jsv.Obj(p) != nil && isText(jsv.Get(p, "path")) && isText(jsv.Get(p, "sha256"))
		}) &&
		nullOr(item.Get("claim"), claimShaped) && nullOrString(item.Get("base_revision")) &&
		nullOr(item.Get("dependency_pins"), func(p jsv.Value) bool { return listOf(p, func(e jsv.Value) bool { return jsv.Obj(e) != nil }) }) &&
		optional(item, "pre_claim", preClaimShaped) &&
		nullOr(item.Get("delivery"), deliveryShaped) && nullOr(item.Get("review"), reviewShaped) &&
		nullOr(item.Get("closeout"), closeoutShaped) && listOf(item.Get("attempts"), attemptShaped)
}
