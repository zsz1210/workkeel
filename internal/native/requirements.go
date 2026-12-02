package native

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// exactKeys is exactKeys in the Workkeel 2.x module workkeel-execution-policy.
func exactKeys(v jsv.Value, required, optional []string) error {
	o := jsv.Obj(v)
	if o == nil || !keysWithin(o, append(append([]string{}, required...), optional...), required) {
		return plain("Missing or unknown execution fields")
	}
	return nil
}

func requirementsFail(message string) error { return plain("Requirements: " + message) }

// utf16Contains is String.prototype.includes: a search over UTF-16 code
// units. A needle with a lone surrogate (WTF-8, not valid UTF-8) can match
// half of a surrogate pair, which a byte search misses; for well-formed
// strings the byte search gives the same answer.
func utf16Contains(haystack, needle string) bool {
	if utf8.ValidString(needle) && utf8.ValidString(haystack) {
		return strings.Contains(haystack, needle)
	}
	h, n := jsv.UTF16(haystack), jsv.UTF16(needle)
	for i := 0; i+len(n) <= len(h); i++ {
		if slices.Equal(h[i:i+len(n)], n) {
			return true
		}
	}
	return false
}

// boundedText is text() in the Workkeel 2.x module workkeel-requirements.
func boundedText(v jsv.Value, max int) bool {
	s, ok := v.(string)
	return ok && jsv.Trim(s) != "" && jsv.Len(s) <= max
}

var sha256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func requirementRelative(v jsv.Value) bool {
	s, ok := v.(string)
	if !ok || jsv.Len(s) > 1024 || jsv.Trim(s) != s || s == "" || unsafePathChars.MatchString(s) || strings.HasPrefix(s, "/") {
		return false
	}
	if s == "." {
		return true
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func boundedList(v jsv.Value, max int) ([]jsv.Value, bool) {
	items, ok := jsv.Arr(v)
	return items, ok && len(items) > 0 && len(items) <= max
}

func stringValues(v jsv.Value) []string {
	items, _ := jsv.Arr(v)
	out := make([]string, 0, len(items))
	for _, x := range items {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// requirementSet is the part of the loadTaskRequirements result the native
// commands read: the decision documents, the original sources in first-seen
// order, the active (not superseded) and the applicable requirements in
// document order, and sha256, the digest of the document and source pins.
type requirementSet struct {
	documents  []string
	sources    []string
	active     []*jsv.Object
	applicable []*jsv.Object
	sha256     string
}

// loadTaskRequirements is loadTaskRequirements in the Workkeel 2.x module
// workkeel-requirements with enforceCoverage true.
func loadTaskRequirements(target string, contract *jsv.Object, requiredRefs []string) (*requirementSet, error) {
	set := &requirementSet{}
	env := contract.Get("environment")
	readPaths := stringValues(jsv.Get(env, "read_paths"))
	writePaths := stringValues(jsv.Get(env, "write_paths"))
	criteria, _ := jsv.Arr(jsv.Get(contract.Get("acceptance"), "criteria"))
	var documents []string
	var documentPins, sourcePins []jsv.Value
	ids := map[string]bool{}
	sources := map[string]string{}
	sourceBytes := 0
	for _, ref := range stringValues(jsv.Get(jsv.Get(env, "data"), "policy_refs")) {
		file, err := readTaskFile(target, ref, true)
		if err != nil {
			return nil, err
		}
		// JSON.parse in a try block: unparsable text is skipped. Deeply
		// nested text is parsed (parseNestedJSON); the checks below read
		// only shallow fields and validated strings.
		doc, err := parseNestedJSON(strings.TrimPrefix(file.content, "\uFEFF"))
		if err != nil {
			continue
		}
		// document?.schema_version?.startsWith?.(...): only a string has a
		// callable startsWith; an object's own non-null startsWith key is
		// not callable, and the call throws a TypeError.
		if o := jsv.Obj(jsv.Get(doc, "schema_version")); o != nil && !jsv.IsNullish(o.Get("startsWith")) {
			return nil, plain("document?.schema_version?.startsWith is not a function")
		}
		version, ok := jsv.Get(doc, "schema_version").(string)
		if !ok || !strings.HasPrefix(version, "workkeel.requirements/") {
			continue
		}
		if version != "workkeel.requirements/v1" {
			return nil, requirementsFail("unsupported decision source version")
		}
		if err := exactKeys(doc, []string{"schema_version", "id", "requirements"}, nil); err != nil {
			return nil, err
		}
		reqs, ok := boundedList(jsv.Get(doc, "requirements"), 64)
		if !isIdentifier96(jsv.Get(doc, "id")) || !ok {
			return nil, requirementsFail("invalid bounded decision source")
		}
		if len(documents) >= 8 {
			return nil, requirementsFail("too many decision sources")
		}
		local := map[string]*jsv.Object{}
		var order []string
		for _, r := range reqs {
			if err := exactKeys(r, []string{"id", "criterion", "paths", "sources", "superseded_by", "visual"}, nil); err != nil {
				return nil, err
			}
			req := r.(*jsv.Object)
			id, _ := req.Get("id").(string)
			paths, pathsOK := boundedList(req.Get("paths"), 32)
			srcs, srcsOK := boundedList(req.Get("sources"), 8)
			bad := !isIdentifier96(req.Get("id")) || ids[id] || !boundedText(req.Get("criterion"), 8000) || !pathsOK
			if !bad {
				seen := map[string]bool{}
				for _, p := range paths {
					if !requirementRelative(p) {
						bad = true
						break
					}
					seen[p.(string)] = true
				}
				if !bad && len(seen) != len(paths) {
					bad = true
				}
			}
			_, visualBool := req.Get("visual").(bool)
			if !bad && (!srcsOK || !visualBool || req.Get("superseded_by") != nil && !isIdentifier96(req.Get("superseded_by"))) {
				bad = true
			}
			if bad {
				return nil, requirementsFail("invalid or duplicate requirement")
			}
			ids[id] = true
			if _, ok := local[id]; !ok {
				order = append(order, id)
			}
			local[id] = req
			if len(ids) > 64 {
				return nil, requirementsFail("too many requirements")
			}
			sourcePaths := map[string]bool{}
			for _, s := range srcs {
				if err := exactKeys(s, []string{"path", "sha256", "quote"}, nil); err != nil {
					return nil, err
				}
				src := s.(*jsv.Object)
				path, _ := src.Get("path").(string)
				hash, hashOK := src.Get("sha256").(string)
				if !requirementRelative(src.Get("path")) || path == "." || !hashOK || !sha256Pattern.MatchString(hash) ||
					!boundedText(src.Get("quote"), 8000) || sourcePaths[path] {
					return nil, requirementsFail("invalid original source")
				}
				sourcePaths[path] = true
				inScope := false
				for _, root := range readPaths {
					if under(path, root) {
						inScope = true
					}
				}
				if !inScope {
					return nil, requirementsFail("original source is outside task read scope")
				}
				actual, err := readTaskFile(target, path, true)
				if err != nil {
					return nil, err
				}
				if _, ok := sources[path]; !ok {
					sourceBytes += len(wellFormed(actual.content))
				}
				if sourceBytes > 1024*1024 {
					return nil, requirementsFail("original decision sources exceed 1 MiB; split the approved scope")
				}
				if actual.bytesDigest != hash || !utf16Contains(actual.content, src.Get("quote").(string)) {
					return nil, requirementsFail("original decision source changed or quote is missing")
				}
				if existing, ok := sources[path]; ok && existing != hash {
					return nil, requirementsFail("conflicting original source versions")
				}
				if _, ok := sources[path]; !ok {
					set.sources = append(set.sources, path)
					sourcePins = append(sourcePins, jsv.O("path", path, "sha256", hash))
				}
				sources[path] = hash
			}
			applicable := false
			if req.Get("superseded_by") == nil {
				for _, p := range paths {
					for _, root := range writePaths {
						if under(p.(string), root) || under(root, p.(string)) {
							applicable = true
						}
					}
				}
			}
			if applicable && !valueIn(req.Get("criterion"), criteria) {
				return nil, requirementsFail("approved requirement omitted: " + id)
			}
			if req.Get("superseded_by") == nil {
				set.active = append(set.active, req)
			}
			if applicable {
				set.applicable = append(set.applicable, req)
			}
		}
		for _, id := range order {
			seen := map[string]bool{id: true}
			next := local[id].Get("superseded_by")
			for next != nil {
				n := next.(string)
				target, ok := local[n]
				if !ok || seen[n] {
					return nil, requirementsFail("supersession must resolve to an active decision in the same document")
				}
				seen[n] = true
				next = target.Get("superseded_by")
			}
		}
		documents = append(documents, ref)
		documentPins = append(documentPins, jsv.O("path", ref, "sha256", file.bytesDigest))
	}
	for _, ref := range requiredRefs {
		if !contains(documents, ref) {
			return nil, requirementsFail("required project decision source has no valid requirement bundle")
		}
	}
	set.documents = documents
	if documentPins == nil {
		documentPins = []jsv.Value{}
	}
	if sourcePins == nil {
		sourcePins = []jsv.Value{}
	}
	set.sha256 = digest(jsv.O("documents", documentPins, "sources", sourcePins))
	return set, nil
}
