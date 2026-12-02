package native

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const gitTimeout = 10 * time.Second

var nativeGitCommands = map[string]bool{"rev-parse": true, "merge-base": true, "diff": true, "log": true, "ls-files": true, "ls-tree": true}

// runGit is promisify(execFile)("git", args, {timeout, maxBuffer, env}) with
// the default encoding "utf8": on a nonzero exit it returns Node's "Command
// failed" error with the exit status as its code.
func runGit(args []string, env []string, maxBuffer int) ([]byte, error) {
	return runGitOutput(args, env, maxBuffer, false)
}

// outputLength is the length execFile counts against maxBuffer: the bytes
// as read for encoding "buffer", else Buffer.byteLength of the decoded text,
// where each invalid sequence became the 3-byte U+FFFD.
func outputLength(b []byte, raw bool) int {
	if raw {
		return len(b)
	}
	return len(utf8String(b))
}

// runGitOutput is runGit with the encoding choice: raw is encoding "buffer",
// which applies to stderr too.
func runGitOutput(args []string, env []string, maxBuffer int, raw bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd, err := gitCommand(ctx, args)
	if err != nil {
		return nil, err
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, stopInput("git %s timed out", strings.Join(args, " "))
	}
	// execFile stops a child whose output passes maxBuffer with this error,
	// which callers catch like any other Git failure.
	if outputLength(stdout.Bytes(), raw) > maxBuffer {
		return nil, &jsError{msg: "stdout maxBuffer length exceeded", code: "ERR_CHILD_PROCESS_STDIO_MAXBUFFER"}
	}
	if outputLength(stderr.Bytes(), raw) > maxBuffer {
		return nil, &jsError{msg: "stderr maxBuffer length exceeded", code: "ERR_CHILD_PROCESS_STDIO_MAXBUFFER"}
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			return nil, &jsError{msg: "Command failed: git " + strings.Join(args, " ") + "\n" + utf8String(stderr.Bytes()), code: exitErr.ExitCode()}
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, &jsError{msg: "spawn git ENOENT", code: "ENOENT"}
		}
		return nil, stopInput("Cannot run git: %s", err.Error())
	}
	return stdout.Bytes(), nil
}

// nativeGitEnv is the environment readNativeGit gives Git: no inherited Git
// configuration, prompts, hooks or replace objects.
func nativeGitEnv() []string {
	env := []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_SYSTEM=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0", "GIT_ATTR_NOSYSTEM=1", "LC_ALL=C"}
	if path, ok := lookupEnv("PATH"); ok && path != "" {
		env = append(env, "PATH="+path)
	}
	return env
}

var cleanFilter = regexp.MustCompile(`(?i)^filter\..*\.(?:clean|process)$`)

// readNativeGitBytes is readNativeGit in the Workkeel 2.x module
// workkeel-project with encoding "buffer".
func readNativeGitBytes(target string, args []string) ([]byte, error) {
	return readNativeGitOutput(target, args, 4*1024*1024, true)
}

// readNativeGitOutput is readNativeGit with its maxBuffer and encoding
// options. maxBuffer bounds every Git run it makes; raw (encoding "buffer")
// applies to the requested command only, as the safety probes before a diff
// always read text.
func readNativeGitOutput(target string, args []string, maxBuffer int, raw bool) ([]byte, error) {
	allowed := nativeGitCommands[args[0]] || (args[0] == "cat-file" && len(args) == 3 && args[1] == "blob")
	if !allowed {
		return nil, plain("Unsupported native Git read")
	}
	config := []string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull,
		"-c", "credential.helper=", "-c", "core.askPass=", "-c", "protocol.allow=never",
		"-c", "protocol.file.allow=never", "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-C", target}
	env := nativeGitEnv()
	run := func(command []string, raw bool) ([]byte, error) {
		return runGitOutput(append(append([]string{}, config...), command...), env, maxBuffer, raw)
	}
	if args[0] == "diff" {
		settings, err := run([]string{"config", "--null", "--list"}, false)
		if err != nil {
			return nil, err
		}
		for _, entry := range strings.Split(utf8String(settings), "\x00") {
			key, _, _ := strings.Cut(entry, "\n")
			if cleanFilter.MatchString(key) {
				return nil, plain("Native Git observation cannot safely inspect configured clean/process filters")
			}
		}
		staged, err := run([]string{"ls-files", "--stage", "-z"}, false)
		if err != nil {
			return nil, err
		}
		for _, entry := range strings.Split(utf8String(staged), "\x00") {
			if strings.HasPrefix(entry, "160000 ") {
				return nil, plain("Native Git observation cannot safely inspect submodule worktrees")
			}
		}
		args = append([]string{"diff", "--no-ext-diff", "--no-textconv"}, args[1:]...)
	}
	return run(args, raw)
}

// readNativeGit is readNativeGit with encoding "utf8".
func readNativeGit(target string, args ...string) (string, error) {
	return readNativeGitText(target, args, 4*1024*1024)
}

// readNativeGitText is readNativeGit with encoding "utf8" and the maxBuffer
// option.
func readNativeGitText(target string, args []string, maxBuffer int) (string, error) {
	out, err := readNativeGitOutput(target, args, maxBuffer, false)
	if err != nil {
		return "", err
	}
	return utf8String(out), nil
}

// plainGit runs git with the caller's environment, as readStartGuide does.
func plainGit(args ...string) (string, error) {
	env := environ()
	out, err := runGit(args, env, 1024*1024)
	if err != nil {
		return "", err
	}
	return utf8String(out), nil
}
