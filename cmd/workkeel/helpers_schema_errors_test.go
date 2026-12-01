package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// Helpers of contract-schema-errors.txtar (field is shared).

// schemaErrorsGet is parent[key] for an object or array.
func schemaErrorsGet(parent jsv.Value, key string) jsv.Value {
	if a, ok := jsv.Arr(parent); ok {
		if i, err := strconv.Atoi(key); err == nil && i >= 0 && i < len(a) && strconv.Itoa(i) == key {
			return a[i]
		}
		return jsv.Undefined
	}
	return jsv.Get(parent, key)
}

func init() {
	// schema-errors:set SRC DST [PATH VALUE]... copies the JSON file SRC to
	// DST with edits: each dotted PATH is set to the JSON VALUE, or removed
	// for DELETE.
	register("schema-errors:set", "set.mjs", func(h *hctx) error {
		doc, err := readJSON(h.arg(0))
		if err != nil {
			return err
		}
		edits := h.args[2:]
		for i := 0; i < len(edits); i += 2 {
			keys := strings.Split(edits[i], ".")
			parent := doc
			for _, key := range keys[:len(keys)-1] {
				parent = schemaErrorsGet(parent, key)
			}
			last := keys[len(keys)-1]
			value := ""
			if i+1 < len(edits) {
				value = edits[i+1]
			}
			// The script edits object properties only.
			o := jsv.Obj(parent)
			if o == nil {
				return fmt.Errorf("cannot edit %s: parent is not an object", edits[i])
			}
			if value == "DELETE" {
				o.Delete(last)
				continue
			}
			v, err := parseJSON(value)
			if err != nil {
				return err
			}
			o.Set(last, v)
		}
		return writeText(h.arg(1), formatJSON(doc))
	})
	// schema-errors:snapshot OUT writes every project file outside .git,
	// with its mode and SHA-256, and every directory, sorted, to OUT.
	register("schema-errors:snapshot", "snapshot.mjs", func(h *hctx) error {
		var rows []string
		var walk func(dir string) error
		walk = func(dir string) error {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			for _, e := range entries {
				name := filepath.Join(dir, e.Name())
				if name == ".git" {
					continue
				}
				if e.IsDir() {
					rows = append(rows, name+"/ dir")
					if err := walk(name); err != nil {
						return err
					}
					continue
				}
				info, err := os.Lstat(name)
				if err != nil {
					return err
				}
				sum, err := fileSHA256(name)
				if err != nil {
					return err
				}
				rows = append(rows, name+" "+strconv.FormatUint(uint64(info.Mode().Perm()), 8)+" "+sum)
			}
			return nil
		}
		if err := walk("."); err != nil {
			return err
		}
		sortJS(rows)
		return writeText(h.arg(0), strings.Join(rows, "\n")+"\n")
	})
	// schema-errors:saved lists the saved CLI requests under
	// .git/workkeel/cli-operations, each file followed by its compact draft.
	register("schema-errors:saved", "saved.mjs", func(h *hctx) error {
		const root = ".git/workkeel/cli-operations"
		var names []string
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path == root {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			names = append(names, rel)
			return nil
		})
		if err != nil {
			return err
		}
		sortJS(names)
		var out strings.Builder
		for _, name := range names {
			file := filepath.Join(root, name)
			info, err := os.Stat(file)
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				continue
			}
			doc, err := readJSON(file)
			if err != nil {
				return err
			}
			draft := jsv.Get(doc, "draft")
			text := "undefined"
			if !jsv.IsUndefined(draft) {
				text = compactJSON(draft)
			}
			out.WriteString(name + "\n  draft " + text + "\n")
		}
		_, err = fmt.Fprint(h.stdout, out.String())
		return err
	})
	// schema-errors:list DIR lists the entries of DIR, one per line, sorted.
	register("schema-errors:list", "list.mjs", func(h *hctx) error {
		entries, err := os.ReadDir(h.arg(0))
		if err != nil {
			return err
		}
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		sortJS(names)
		var out strings.Builder
		for _, n := range names {
			out.WriteString(n + "\n")
		}
		_, err = fmt.Fprint(h.stdout, out.String())
		return err
	})
}
