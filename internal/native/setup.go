package native

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// localSettingsDirectory is LOCAL_SETTINGS_DIRECTORY in the Workkeel 2.x module
// workkeel-project.
const localSettingsDirectory = ".workkeel"

// readLocalActor is readLocalActor in the Workkeel 2.x module workkeel-project:
// the default agent_id in .workkeel/local.json, or nil.
func readLocalActor(target string) (jsv.Value, error) {
	ref := localSettingsDirectory + "/local.json"
	exists, err := existsEntry(target, ref)
	if err != nil || !exists {
		return nil, err
	}
	input, err := readTaskContractInput(target, ref)
	if err != nil {
		return nil, err
	}
	id, ok := jsv.Get(input.document, "agent_id").(string)
	if !jsv.Truthy(input.document) || !ok {
		return nil, plain(ref + " must name an agent_id")
	}
	return id, nil
}

// resolveActor is resolveActor in the Workkeel 2.x module workkeel-cli-flags.
func resolveActor(target string, project taskProject, agentID jsv.Value) (*jsv.Object, error) {
	id := agentID
	if jsv.IsNullish(id) {
		local, err := readLocalActor(target)
		if err != nil {
			return nil, err
		}
		id = local
	}
	if !jsv.Truthy(id) {
		return nil, plain("Pass --actor <agent-id> or record a default agent_id in .workkeel/local.json")
	}
	agents, _ := jsv.Arr(jsv.Get(project.policy, "agents"))
	for _, a := range agents {
		if jsv.StrictEqual(jsv.Get(a, "agent_id"), id) {
			return jsv.O("agent_id", jsv.Get(a, "agent_id"), "principal_id", jsv.Get(a, "principal_id")), nil
		}
	}
	return nil, plain("Agent " + jsString(id) + " is not registered in this project's policy")
}

// assertSafeTarget is assertSafeTarget in the Workkeel 2.x module files.
func assertSafeTarget(input string) (string, error) {
	target, err := resolvePath(input)
	if err != nil {
		return "", err
	}
	home := getenv("HOME")
	if home == "" {
		// os.homedir() then asks the password database.
		return "", stopInput("HOME is not set; set it to the home directory")
	}
	if target == "/" || target == home {
		return "", plain("Refusing to initialize a broad target: " + target)
	}
	if _, err := os.Stat(target); err == nil {
		dir, err := isDirectory(target)
		if err != nil {
			return "", err
		}
		if !dir {
			return "", plain("Target is not a directory: " + target)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		// pathExists is fs.access, which can fail where stat succeeds.
		return "", stopInput("%s", fsError(err, "access", target).Error())
	}
	return target, nil
}

// makeDirectory is safeDirectory(target, relative, { create: true }).
func makeDirectory(target, relative string) (string, error) {
	current, err := realpath(target)
	if err != nil {
		return "", err
	}
	if relative == "." {
		return current, nil
	}
	parts, err := internalDirectoryParts(relative)
	if err != nil {
		return "", err
	}
	for _, part := range parts {
		current = filepath.Join(current, part)
		if err := os.Mkdir(current, 0o777); err != nil && !errors.Is(err, os.ErrExist) {
			return "", fsError(err, "mkdir", current)
		}
		info, err := lstat(current)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", plain("Project directories must not contain symlinks or non-directories")
		}
	}
	return current, nil
}

// defaultPolicy is defaultPolicy in the Workkeel 2.x module workkeel-project.
func defaultPolicy(principal, builder, reviewer jsv.Value) (*jsv.Object, error) {
	if jsv.IsUndefined(principal) {
		principal = "owner"
	}
	if jsv.IsUndefined(builder) {
		builder = "claude"
	}
	if jsv.IsUndefined(reviewer) {
		reviewer = "codex"
	}
	policy := jsv.O("schema_version", "workkeel.task-policy/v1", "principals", jsv.A(principal),
		"agents", jsv.A(jsv.O("agent_id", "builder", "principal_id", principal, "model_family", builder),
			jsv.O("agent_id", "reviewer", "principal_id", principal, "model_family", reviewer)),
		"approvers", jsv.A(principal), "review_separation", "distinct-agent")
	if err := assertPolicy(policy); err != nil {
		return nil, err
	}
	return policy, nil
}

// initializeTaskProject is initializeTaskProject in the Workkeel 2.x module
// workkeel-project.
func (s *session) initializeTaskProject(targetInput string, policy jsv.Value) (*jsv.Object, error) {
	safe, err := assertSafeTarget(targetInput)
	if err != nil {
		return nil, err
	}
	target, err := realpath(safe)
	if err != nil {
		return nil, err
	}
	if err := assertGitRoot(target); err != nil {
		return nil, err
	}
	if err := assertPolicy(policy); err != nil {
		return nil, err
	}
	if err := assertSupportedRiskPaths(policy); err != nil {
		return nil, err
	}
	return withProjectMutationLock(target, func() (*jsv.Object, error) {
		// A workkeelw.mjs left by Workkeel 2.x still marks an earlier setup.
		for _, ref := range []string{"workkeel.lock", "workkeelw.mjs", "WORKKEEL.md"} {
			exists, err := existsEntry(target, ref)
			if err != nil {
				return nil, err
			}
			if exists {
				return nil, plain("Initialization never overwrites an existing Workkeel file")
			}
		}
		if exists, err := existsEntry(target, ".ai-org"); err != nil || exists {
			if err != nil {
				return nil, err
			}
			return nil, plain("Existing .ai-org state must be archived or removed before initialization")
		}
		project := jsv.O("schema_version", taskProjectSchema, "cli", jsv.O("package_name", packageName, "version", TemplateVersion), "policy", policy)
		type created struct{ ref, digest string }
		var done []created
		for _, f := range []struct{ ref, content string }{{"WORKKEEL.md", projectInstructions}, {"workkeel.lock", jsv.FormatJSON(project)}} {
			if err := durableAtomicCreate(filepath.Join(target, f.ref), f.content); err != nil {
				// Remove only our unchanged newly-created files; preserve concurrent edits.
				for i := len(done) - 1; i >= 0; i-- {
					file, readErr := readTaskFile(target, done[i].ref, false)
					if readErr != nil {
						return nil, readErr
					}
					if file.digest == done[i].digest {
						if rmErr := ops.unlink(filepath.Join(target, done[i].ref)); rmErr != nil {
							return nil, fsError(rmErr, "unlink", filepath.Join(target, done[i].ref))
						}
					}
				}
				return nil, err
			}
			done = append(done, created{f.ref, sha256String(f.content)})
		}
		return jsv.O("schema_version", taskProjectSchema, "initialized", true, "mode", "task-first",
			"commit", jsv.A("workkeel.lock", "WORKKEEL.md"),
			"next_action", "Commit the generated setup files now; commit .ai-org/ after task records are created.",
			"suggested_gitignore", jsv.A(localSettingsDirectory+"/"),
			"execution_authorized", false, "boundary_enforcement", "host-responsibility"), nil
	})
}

// storedLock is storedLock in the Workkeel 2.x module workkeel-project: the
// lock document exactly as stored, refused if it changed since project was
// read.
func storedLock(target string, project taskProject, verb string) (*jsv.Object, error) {
	input, err := readTaskContractInput(target, "workkeel.lock")
	if err != nil {
		return nil, err
	}
	if input.digest != project.view.Get("digest") {
		return nil, plain("workkeel.lock changed while " + verb + "; retry")
	}
	return input.document.(*jsv.Object), nil
}

// updateProjectPolicy is updateProjectPolicy in the Workkeel 2.x module
// workkeel-project.
func (s *session) updateProjectPolicy(targetInput string, policy jsv.Value, actor jsv.Value) (*jsv.Object, error) {
	target, err := realpath(targetInput)
	if err != nil {
		return nil, err
	}
	if err := assertPolicy(policy); err != nil {
		return nil, err
	}
	if err := assertSupportedRiskPaths(policy); err != nil {
		return nil, err
	}
	return withProjectMutationLock(target, func() (*jsv.Object, error) {
		project, err := s.readTaskProject(target)
		if err != nil {
			return nil, err
		}
		if err := assertApprover(project.policy, actor); err != nil {
			return nil, err
		}
		if jsv.FormatJSON(project.policy) == jsv.FormatJSON(policy) {
			return jsv.O("schema_version", taskProjectSchema, "updated", false, "mutation_status", "already-applied"), nil
		}
		lock, err := storedLock(target, project, "updating")
		if err != nil {
			return nil, err
		}
		next := lock.Clone()
		next.Set("policy", policy)
		if err := durableAtomicWrite(filepath.Join(target, "workkeel.lock"), jsv.FormatJSON(next)); err != nil {
			return nil, err
		}
		return jsv.O("schema_version", taskProjectSchema, "updated", true, "mutation_status", "applied",
			"limitations", jsv.A("Open tasks approved under the previous policy stop at their next operation until they are cancelled and re-created.")), nil
	})
}

// upgradeTaskProject is upgradeTaskProject in the Workkeel 2.x module
// workkeel-project.
func (s *session) upgradeTaskProject(targetInput string, actor jsv.Value) (*jsv.Object, error) {
	target, err := realpath(targetInput)
	if err != nil {
		return nil, err
	}
	return withProjectMutationLock(target, func() (*jsv.Object, error) {
		project, err := s.readTaskProject(target)
		if err != nil {
			return nil, err
		}
		if err := assertApprover(project.policy, actor); err != nil {
			return nil, err
		}
		version := jsv.Get(project.cli, "version")
		compat := cliCompatibility(version)
		if compat.status == "cli-older" {
			return nil, plain("Upgrade never downgrades the project pin. " + jsString(compat.nextAction))
		}
		updated := []jsv.Value{}
		// Workkeel 3 writes no launcher (D8). One that Workkeel 2.x wrote is
		// left as it is and reported as stale.
		exists, err := existsEntry(target, "workkeelw.mjs")
		if err != nil {
			return nil, err
		}
		if exists {
			s.warnings.add(jsv.O("code", "stale-launcher", "path", "workkeelw.mjs",
				"effect", "Workkeel 3 does not use or update the Workkeel 2.x launcher; it was left unchanged.",
				"next_action", "Run the workkeel command directly, then remove workkeelw.mjs and commit the removal."))
		}
		if version != TemplateVersion {
			lock, err := storedLock(target, project, "upgrading")
			if err != nil {
				return nil, err
			}
			cli := jsv.Obj(lock.Get("cli"))
			if cli == nil {
				return nil, stopInput("Unsupported workkeel.lock: cli is not an object")
			}
			nextCli := cli.Clone()
			nextCli.Set("version", TemplateVersion)
			next := lock.Clone()
			next.Set("cli", nextCli)
			if err := durableAtomicWrite(filepath.Join(target, "workkeel.lock"), jsv.FormatJSON(next)); err != nil {
				return nil, err
			}
			updated = append(updated, "workkeel.lock")
		}
		s.warnings.withdrawCli()
		status, next := "already-applied", "The project already uses this Workkeel version."
		if len(updated) > 0 {
			status, next = "applied", "Review and commit the updated files, then run workkeel doctor."
		}
		return jsv.O("schema_version", "workkeel.upgrade/v1", "from", version, "to", TemplateVersion, "updated", updated,
			"mutation_status", status, "records_converted", false, "next_action", next), nil
	})
}
