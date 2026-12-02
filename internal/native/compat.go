package native

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// TemplateVersion is the version a new or upgraded project is pinned to
// (TEMPLATE_VERSION in the Workkeel 2.x module workkeel-version). It equals
// internal/cli Version.
const TemplateVersion = "3.0.0"

// carriedMajors maps a CLI major version to the earlier major whose project
// pins it still accepts as compatible. Workkeel 3 reads and writes the same
// project files as Workkeel 2, so a project pinned to 2.x keeps working under
// a 3.x CLI without a warning, and its workkeel.lock stays as it is until
// someone runs workkeel upgrade (WOR-12 9b).
var carriedMajors = map[float64]float64{3: 2}

// packageName is PACKAGE_NAME in the Workkeel 2.x module workkeel-version.
const packageName = "@zsz1210/workkeel"

// semverFull is node-semver 7's FULL pattern (strict, not loose).
var semverFull = regexp.MustCompile(`^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
	`(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][a-zA-Z0-9-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][a-zA-Z0-9-]*))*))?` +
	`(?:\+([a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*))?$`)

var numericIdentifier = regexp.MustCompile(`^[0-9]+$`)

type semver struct {
	major, minor, patch float64
	pre                 []string
}

// parseSemver is semver.parse with default options; ok is false where
// semver.valid returns null.
func parseSemver(v jsv.Value) (semver, bool) {
	s, isString := v.(string)
	if !isString || len(s) > 256 {
		return semver{}, false
	}
	m := semverFull.FindStringSubmatch(jsv.Trim(s))
	if m == nil {
		return semver{}, false
	}
	var out semver
	for i, dst := range []*float64{&out.major, &out.minor, &out.patch} {
		n, err := strconv.ParseFloat(m[i+1], 64)
		if err != nil || n > 9007199254740991 {
			return semver{}, false
		}
		*dst = n
	}
	if m[4] != "" {
		out.pre = strings.Split(m[4], ".")
	}
	return out, true
}

func compareIdentifiers(a, b string) int {
	an, bn := numericIdentifier.MatchString(a), numericIdentifier.MatchString(b)
	if an && bn {
		x, _ := strconv.ParseFloat(a, 64)
		y, _ := strconv.ParseFloat(b, 64)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	}
	switch {
	case an && !bn:
		return -1
	case bn && !an:
		return 1
	case a == b:
		return 0
	case jsv.Less(a, b):
		return -1
	}
	return 1
}

func compareSemver(a, b semver) int {
	for _, p := range [][2]float64{{a.major, b.major}, {a.minor, b.minor}, {a.patch, b.patch}} {
		if p[0] != p[1] {
			if p[0] < p[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(a.pre) > 0 && len(b.pre) == 0:
		return -1
	case len(a.pre) == 0 && len(b.pre) > 0:
		return 1
	case len(a.pre) == 0 && len(b.pre) == 0:
		return 0
	}
	for i := 0; ; i++ {
		switch {
		case i >= len(a.pre) && i >= len(b.pre):
			return 0
		case i >= len(b.pre):
			return 1
		case i >= len(a.pre):
			return -1
		}
		if c := compareIdentifiers(a.pre[i], b.pre[i]); c != 0 {
			return c
		}
	}
}

type compatibility struct {
	status     string
	lock       jsv.Value
	cli        string
	nextAction jsv.Value
}

// cliCompatibility is cliCompatibility in the Workkeel 2.x module
// workkeel-compat.
func cliCompatibility(lockVersion jsv.Value) compatibility {
	return compatibilityWith(lockVersion, TemplateVersion)
}

// compatibilityWith is cliCompatibility for the CLI version cliVersion. Under
// Workkeel 2.x (cliVersion 2.y.z) it gives the 2.x answer exactly; under 3.x a
// 2.x pin also counts as compatible (carriedMajors).
func compatibilityWith(lockVersion jsv.Value, cliVersion string) compatibility {
	lock, ok := parseSemver(lockVersion)
	cli, _ := parseSemver(cliVersion)
	base := compatibility{lock: lockVersion, cli: cliVersion, nextAction: jsv.Undefined}
	if !ok {
		base.status = "invalid"
		return base
	}
	lockText := lockVersion.(string)
	if compareSemver(cli, lock) < 0 {
		base.status = "cli-older"
		base.nextAction = "Install Workkeel " + lockText + " or a newer " + jsv.NumberString(lock.major) + ".x release; the project is pinned to " + lockText + "."
		return base
	}
	if carried, ok := carriedMajors[cli.major]; cli.major != lock.major && (!ok || carried != lock.major) {
		base.status = "major-mismatch"
		base.nextAction = "Run workkeel upgrade to move the project pin from " + lockText + " to " + cliVersion + "."
		return base
	}
	base.status = "compatible"
	return base
}

// warnings collects the compatibility warnings of one command, as the module
// state in the Workkeel 2.x module workkeel-compat does; the CLI prints them on
// stderr.
type warnings struct{ list []*jsv.Object }

func (w *warnings) add(warning *jsv.Object) {
	text := jsv.Compact(warning)
	for _, existing := range w.list {
		if jsv.Compact(existing) == text {
			return
		}
	}
	w.list = append(w.list, warning)
}

// unknownFields is warnUnknownFields.
func (w *warnings) unknownFields(value *jsv.Object, known []string, context string) {
	var fields []jsv.Value
	for _, k := range value.Keys() {
		if !contains(known, k) {
			fields = append(fields, k)
		}
	}
	if len(fields) > 0 {
		w.add(jsv.O("code", "unknown-fields-ignored", "context", context, "fields", fields))
	}
}

// incompatibleCli is warnIncompatibleCli.
func (w *warnings) incompatibleCli(c compatibility) {
	if c.status == "compatible" {
		return
	}
	w.add(jsv.O("code", "cli-"+c.status, "lock_version", c.lock, "cli_version", c.cli,
		"effect", "Read commands continue; mutations are blocked.", "next_action", c.nextAction))
}

// withdrawCli is withdrawCliWarnings: it drops the CLI compatibility
// warnings once an upgrade has moved the pin.
func (w *warnings) withdrawCli() {
	kept := w.list[:0]
	for _, warning := range w.list {
		if code, _ := warning.Get("code").(string); !strings.HasPrefix(code, "cli-") {
			kept = append(kept, warning)
		}
	}
	w.list = kept
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
