package native

import (
	"path/filepath"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// applyInstructions is applyInstructions in the Workkeel 2.x module
// workkeel-onboarding. It runs under the project mutation lock, re-derives the
// preview and writes each bridge file with a durable atomic replace or create.
// Every existing byte is preserved; a failure leaves completed files in place
// and a fresh preview resumes the remainder.
func (s *session) applyInstructions(target, fingerprint string) (*jsv.Object, error) {
	return withProjectMutationLock(target, func() (*jsv.Object, error) {
		preview, err := s.previewInstructions(target)
		if err != nil {
			return nil, err
		}
		if preview.Get("fingerprint") != fingerprint {
			return nil, plain("Instruction preview changed; inspect a fresh preview")
		}
		applied := []jsv.Value{}
		files, _ := jsv.Arr(preview.Get("files"))
		for _, f := range files {
			file := f.(*jsv.Object)
			ref := file.Get("path").(string)
			content := file.Get("content").(string)
			exists, err := existsEntry(target, ref)
			if err != nil {
				return nil, err
			}
			var current jsv.Value
			if exists {
				read, err := readTaskFile(target, ref, true)
				if err != nil {
					return nil, err
				}
				current = read.digest
			}
			if !jsv.StrictEqual(current, file.Get("before_sha256")) {
				return nil, plain("Instructions changed after preview")
			}
			if exists {
				err = durableAtomicWrite(filepath.Join(target, ref), content)
			} else {
				err = durableAtomicCreate(filepath.Join(target, ref), content)
			}
			if err != nil {
				return nil, err
			}
			applied = append(applied, ref)
		}
		status := "already-applied"
		if len(applied) > 0 {
			status = "applied"
		}
		return jsv.O("schema_version", "workkeel.instructions-result/v1", "applied", applied, "mutation_status", status,
			"originals", "preserved-in-place"), nil
	})
}
