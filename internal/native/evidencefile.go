package native

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The bounded literal-file verification of the Workkeel 2.x module
// workkeel-evidence-file.

const (
	maxEvidenceFileBytes = 10 * 1024 * 1024
	maxEvidencePinBytes  = 1024 * 1024
)

var (
	evidencePathUnsafe = regexp.MustCompile(`[\\:\x00-\x1f\x7f]`)
	pngName            = regexp.MustCompile(`(?i)\.png$`)
)

// coerceString is String(value ?? ”) for a parsed JSON value, in the order
// JavaScript converts it: an object with its own toString key has no
// primitive (a TypeError, as in jsToString), and Array.prototype.join
// converts the items in order, nested arrays joined, null as "". A part
// nested deeper than 256 levels is converted from its text without
// recursion (jsv.Deep.String), at any depth.
//
// Known exception (user decision B, 2026-11-30 22:44 JST): Node's join
// recurses, and past its stack limit (near 2,800 nested arrays in Node 24)
// Node throws RangeError: Maximum call stack size exceeded. Go has no such
// limit and converts the value; the pin then fails the pattern or the
// digest comparison. Both exit 1 before any write.
func coerceString(v jsv.Value) (string, error) {
	var convert func(jsv.Value) (string, error)
	convert = func(v jsv.Value) (string, error) {
		switch x := v.(type) {
		case *jsv.Deep:
			s, err := x.String()
			if errors.Is(err, jsv.ErrNoPrimitive) {
				return "", plain("Cannot convert object to primitive value")
			}
			return s, err
		case *jsv.Object:
			if x.Has("toString") {
				return "", plain("Cannot convert object to primitive value")
			}
			return "[object Object]", nil
		case []jsv.Value:
			parts := make([]string, len(x))
			for i, e := range x {
				s, err := convert(e)
				if err != nil {
					return "", err
				}
				parts[i] = s
			}
			return strings.Join(parts, ","), nil
		}
		if jsv.IsNullish(v) {
			return "", nil
		}
		return jsString(v), nil
	}
	return convert(v)
}

// spreadObject is {...value} for a JSON value: an object's own keys in order;
// null and booleans give no keys, and a string or an array gives index keys,
// none of which the callers read.
func spreadObject(value jsv.Value) *jsv.Object {
	if o := jsv.Obj(value); o != nil {
		return o.Clone()
	}
	return jsv.NewObject()
}

// checkEvidenceFile is checkEvidenceFile in the Workkeel 2.x module
// workkeel-evidence-file. taskID is the task ID, or "" for null
// (checkEvidencePin). It reports whether the pin is a screenshot, which is then
// a valid PNG.
func checkEvidenceFile(target string, readPaths []jsv.Value, taskID string, pin jsv.Value, maxBytes int64) (bool, error) {
	ref := spreadObject(pin)
	root, err := realpath(target)
	if err != nil {
		return false, err
	}
	p, isText := ref.Get("path").(string)
	valid := isText && p != "" && !strings.HasPrefix(p, "/") && !evidencePathUnsafe.MatchString(p)
	if valid {
		for _, part := range strings.Split(p, "/") {
			if part == "" || part == "." || part == ".." {
				valid = false
				break
			}
		}
	}
	// /^[a-f0-9]{64}$/.test(ref.sha256 ?? '') converts the value to a
	// string; the digest comparison below is strict.
	if valid {
		text, err := coerceString(ref.Get("sha256"))
		if err != nil {
			return false, err
		}
		valid = digestPattern.MatchString(text)
	}
	kind := ref.Get("kind")
	if !valid || kind != "observation" && kind != "check" && kind != "screenshot" {
		return false, plain("Invalid evidence pin")
	}
	bases := append([]jsv.Value{}, readPaths...)
	if taskID != "" {
		bases = append(bases, ".ai-org/artifacts/"+taskID)
	}
	inside := false
	for _, base := range bases {
		if base == "." || jsv.StrictEqual(p, base) || strings.HasPrefix(p, jsString(base)+"/") {
			inside = true
			break
		}
	}
	if !inside {
		return false, plain("Evidence is outside task read authority")
	}
	// path.join(root, ref.path): the path has no empty, "." or ".." part.
	file := filepath.Join(root, p)
	resolved, err := realpath(file)
	if err != nil {
		if errorCode(err) == "ENOENT" && caseVariantExists(root, p) {
			return false, plain("Evidence must be a literal file")
		}
		return false, err
	}
	// A lone surrogate reaches the file system as U+FFFD, so the resolved
	// name never equals the requested one, as in Node.
	if resolved != file {
		return false, plain("Evidence must be a literal file")
	}
	entry, err := lstat(file)
	if err != nil {
		return false, err
	}
	if !entry.Mode().IsRegular() {
		return false, plain("Evidence must be regular")
	}
	name := wellFormed(file)
	handle, err := os.OpenFile(name, os.O_RDONLY|noFollowFlags, 0)
	if err != nil {
		return false, fsError(err, "open", name)
	}
	defer func() { _ = handle.Close() }()
	before, err := handle.Stat()
	if err != nil {
		return false, handleError(err, "fstat")
	}
	opened, err := lstat(file)
	if err != nil {
		return false, err
	}
	changed := !before.Mode().IsRegular() || before.Size() == 0 || before.Size() > maxBytes ||
		!os.SameFile(before, entry) || !os.SameFile(before, opened)
	if !changed {
		again, err := realpath(file)
		if err != nil {
			return false, err
		}
		changed = again != file
	}
	if changed {
		return false, plain("Evidence is empty, changed or invalid while opening")
	}
	data, err := readAllLimited(handle, before.Size()+1)
	if err != nil {
		return false, handleError(err, "read")
	}
	after, err := handle.Stat()
	if err != nil {
		return false, handleError(err, "fstat")
	}
	current, err := lstat(file)
	if err != nil {
		return false, err
	}
	changed = int64(len(data)) != before.Size() || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) ||
		!sameChangeTime(before, after) || !os.SameFile(before, current)
	if !changed {
		again, err := realpath(file)
		if err != nil {
			return false, err
		}
		changed = again != file
	}
	if changed {
		return false, plain("Evidence changed while reading")
	}
	if sum, ok := ref.Get("sha256").(string); !ok || sha256Hex(data) != sum {
		return false, plain("Evidence digest mismatch")
	}
	if kind == "screenshot" {
		if err := assertScreenshotPNG(data); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// checkEvidencePin is checkEvidencePin in the Workkeel 2.x module
// workkeel-evidence-file: a proposal pin binds literal bytes, at most 1 MiB,
// and a .png path must be a valid screenshot. No command calls it yet; it is
// kept with its specification.
func checkEvidencePin(target string, readPaths []jsv.Value, pin jsv.Value) (bool, error) {
	ref := spreadObject(pin)
	path, err := coerceString(jsv.Get(pin, "path"))
	if err != nil {
		return false, err
	}
	kind := "observation"
	if pngName.MatchString(path) {
		kind = "screenshot"
	}
	ref.Set("kind", kind)
	if _, err := checkEvidenceFile(target, readPaths, "", ref, maxEvidencePinBytes); err != nil {
		return false, err
	}
	return true, nil
}

// caseVariantExists reports whether rel, under root, names an existing entry
// once letter case is ignored. On a case-insensitive macOS volume such a path
// resolves and realpath returns the stored case, so the pin is not literal; on
// a case-sensitive file system (Linux, case-sensitive APFS) realpath fails with
// ENOENT instead. Checking here gives every file system the macOS answer.
func caseVariantExists(root, rel string) bool {
	dir := root
	for _, part := range strings.Split(wellFormed(rel), "/") {
		next := filepath.Join(dir, part)
		if _, err := os.Stat(next); err != nil {
			names, err := readDirNames(dir)
			if err != nil {
				return false
			}
			found := false
			for _, name := range names {
				if name == part || !strings.EqualFold(name, part) {
					continue
				}
				if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
					next, found = filepath.Join(dir, name), true
					break
				}
			}
			if !found {
				return false
			}
		}
		dir = next
	}
	return true
}
