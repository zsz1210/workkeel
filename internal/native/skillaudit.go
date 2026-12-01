package native

import (
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// auditReadable reports whether readTaskFile succeeds for ref, and with
// nonEmpty that the content is not blank. Errors other than a stop are the
// caught failures of the Workkeel 2.x module workkeel-skill-audit. A path with
// a lone surrogate never reads in Node: the file system name is U+FFFD, so the
// final realpath comparison fails.
func auditReadable(target, ref string, nonEmpty bool) (bool, error) {
	if wellFormed(ref) != ref {
		return false, nil
	}
	file, err := readTaskFile(target, ref, false)
	if err != nil {
		return false, swallow(err)
	}
	return !nonEmpty || jsv.Trim(file.content) != "", nil
}

// auditSkillUse is auditSkillUse in the Workkeel 2.x module
// workkeel-skill-audit.
func auditSkillUse(target string, request jsv.Value) (*jsv.Object, error) {
	if err := exactKeys(request, []string{"expected", "selected", "records"}, nil); err != nil {
		return nil, err
	}
	r := jsv.Obj(request)
	expected, okE := jsv.Arr(r.Get("expected"))
	selected, okS := jsv.Arr(r.Get("selected"))
	recordList, okR := jsv.Arr(r.Get("records"))
	bounded := okE && okS && okR && len(expected) <= 32 && len(selected) <= 32 && len(recordList) <= 32
	var expectedPaths, selectedPaths []string
	if bounded {
		// A non-string value fails the check, so Set distinctness only
		// matters among strings.
		for _, list := range []struct {
			values []jsv.Value
			out    *[]string
		}{{expected, &expectedPaths}, {selected, &selectedPaths}} {
			seen := map[string]bool{}
			for _, v := range list.values {
				s, ok := v.(string)
				if !ok || !strings.HasSuffix(s, "/SKILL.md") || seen[s] {
					bounded = false
					break
				}
				seen[s] = true
				*list.out = append(*list.out, s)
			}
		}
	}
	if !bounded {
		return nil, plain("Skill audit needs bounded distinct Skill paths")
	}
	records := map[string]*jsv.Object{}
	for _, value := range recordList {
		if err := exactKeys(value, []string{"skill", "read_complete", "application_evidence", "verification_evidence"}, nil); err != nil {
			return nil, err
		}
		record := jsv.Obj(value)
		skill, ok := record.Get("skill").(string)
		_, isBool := record.Get("read_complete").(bool)
		valid := ok && contains(selectedPaths, skill) && records[skill] == nil && isBool
		for _, field := range []string{"application_evidence", "verification_evidence"} {
			values, isList := jsv.Arr(record.Get(field))
			valid = valid && isList && len(values) <= 16
			for _, v := range values {
				_, isText := v.(string)
				valid = valid && isText
			}
		}
		if !valid {
			return nil, plain("Invalid Skill application record")
		}
		records[skill] = record
	}
	issues := []jsv.Value{}
	for _, skill := range expectedPaths {
		if !contains(selectedPaths, skill) {
			issues = append(issues, jsv.O("skill", skill, "code", "missing-selection"))
		}
	}
	for _, skill := range selectedPaths {
		if !contains(expectedPaths, skill) {
			issues = append(issues, jsv.O("skill", skill, "code", "unexpected-selection", "note", "Review whether its trigger actually applies"))
		}
		readable, err := auditReadable(target, skill, false)
		if err != nil {
			return nil, err
		}
		if !readable {
			issues = append(issues, jsv.O("skill", skill, "code", "source-unavailable"))
		}
		record := records[skill]
		if record == nil || record.Get("read_complete") != true {
			issues = append(issues, jsv.O("skill", skill, "code", "reading-not-recorded"))
		}
		for _, f := range [][2]string{{"application_evidence", "application-not-evidenced"}, {"verification_evidence", "verification-not-evidenced"}} {
			var refs []jsv.Value
			if record != nil {
				refs, _ = jsv.Arr(record.Get(f[0]))
			}
			if len(refs) == 0 {
				issues = append(issues, jsv.O("skill", skill, "code", f[1]))
				continue
			}
			for _, ref := range refs {
				readable, err := auditReadable(target, ref.(string), true)
				if err != nil {
					return nil, err
				}
				if !readable {
					issues = append(issues, jsv.O("skill", skill, "code", f[1], "path", ref))
				}
			}
		}
	}
	return jsv.O("schema_version", "workkeel.skill-audit/v1", "issues", issues, "records_complete", len(issues) == 0,
		"authority", "observation-only", "mutation_status", "no-write", "quality_verified", false,
		"limitations", jsv.A("Expected Skills must be reviewed against explicit requests and applicable descriptions.",
			"Self-reported reading and existing files do not prove comprehension, application or artifact quality; inspect the actual output.")), nil
}

// runSkillsAudit is the skills audit branch of runCommand in
// the Workkeel 2.x module workkeel-cli.
func (s *session) runSkillsAudit(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--request"); err != nil {
		return nil, err
	}
	ref, err := required(line, "--request")
	if err != nil {
		return nil, err
	}
	input, err := readTaskContractInput(line.target, ref)
	if err != nil {
		return nil, err
	}
	return auditSkillUse(line.target, input.document)
}
