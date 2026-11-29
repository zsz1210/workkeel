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
	"unicode/utf8"
)

const gitTimeout = 10 * time.Second

var nativeGitCommands = map[string]bool{"rev-parse": true, "merge-base": true, "diff": true, "log": true, "ls-files": true, "ls-tree": true}

// runGit is promisify(execFile)("git", args, {timeout, maxBuffer, env}): on a
// nonzero exit it returns Node's "Command failed" error with the exit status
// as its code.
func runGit(args []string, env []string, maxBuffer int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, needNode("git timed out")
	}
	if stdout.Len() > maxBuffer || stderr.Len() > maxBuffer {
		return nil, needNode("git output exceeded maxBuffer")
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			return nil, &jsError{msg: "Command failed: git " + strings.Join(args, " ") + "\n" + stderr.String(), code: exitErr.ExitCode()}
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, &jsError{msg: "spawn git ENOENT", code: "ENOENT"}
		}
		return nil, needNode("git failed to run: " + err.Error())
	}
	return stdout.Bytes(), nil
}

// nativeGitEnv is the environment readNativeGit gives Git: no inherited Git
// configuration, prompts, hooks or replace objects.
func nativeGitEnv() []string {
	env := []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_SYSTEM=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0", "GIT_ATTR_NOSYSTEM=1", "LC_ALL=C"}
	if path, ok := os.LookupEnv("PATH"); ok && path != "" {
		env = append(env, "PATH="+path)
	}
	return env
}

var cleanFilter = regexp.MustCompile(`(?i)^filter\..*\.(?:clean|process)$`)

// readNativeGitBytes is readNativeGit in src/workkeel-project.mjs with
// encoding "buffer".
func readNativeGitBytes(target string, args []string) ([]byte, error) {
	allowed := nativeGitCommands[args[0]] || (args[0] == "cat-file" && len(args) == 3 && args[1] == "blob")
	if !allowed {
		return nil, plain("Unsupported native Git read")
	}
	config := []string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=" + os.DevNull,
		"-c", "credential.helper=", "-c", "core.askPass=", "-c", "protocol.allow=never",
		"-c", "protocol.file.allow=never", "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-C", target}
	env := nativeGitEnv()
	run := func(command []string) ([]byte, error) {
		return runGit(append(append([]string{}, config...), command...), env, 4*1024*1024)
	}
	if args[0] == "diff" {
		settings, err := run([]string{"config", "--null", "--list"})
		if err != nil {
			return nil, err
		}
		for _, entry := range strings.Split(utf8String(settings), "\x00") {
			key, _, _ := strings.Cut(entry, "\n")
			if cleanFilter.MatchString(key) {
				return nil, plain("Native Git observation cannot safely inspect configured clean/process filters")
			}
		}
		staged, err := run([]string{"ls-files", "--stage", "-z"})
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
	return run(args)
}

// readNativeGit is readNativeGit with encoding "utf8".
func readNativeGit(target string, args ...string) (string, error) {
	out, err := readNativeGitBytes(target, args)
	if err != nil {
		return "", err
	}
	return utf8String(out), nil
}

// utf8String decodes bytes as Node's utf8 Buffer decoding does (the WHATWG
// UTF-8 decoder): each maximal invalid subsequence becomes one U+FFFD, so
// the bytes ff fe are two replacement characters, not one. A lossy decoding
// that merged them could make a raw file name equal an approved path.
func utf8String(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var out strings.Builder
	needed, seen := 0, 0
	var cp rune
	lower, upper := byte(0x80), byte(0xBF)
	for i := 0; i < len(b); i++ {
		c := b[i]
		if needed == 0 {
			switch {
			case c <= 0x7F:
				out.WriteByte(c)
			case c >= 0xC2 && c <= 0xDF:
				needed, cp = 1, rune(c&0x1F)
			case c >= 0xE0 && c <= 0xEF:
				switch c {
				case 0xE0:
					lower = 0xA0
				case 0xED:
					upper = 0x9F
				}
				needed, cp = 2, rune(c&0x0F)
			case c >= 0xF0 && c <= 0xF4:
				switch c {
				case 0xF0:
					lower = 0x90
				case 0xF4:
					upper = 0x8F
				}
				needed, cp = 3, rune(c&0x07)
			default:
				out.WriteRune(utf8.RuneError)
			}
			continue
		}
		if c < lower || c > upper {
			// The sequence ends before this byte, which is read again.
			needed, seen, cp, lower, upper = 0, 0, 0, 0x80, 0xBF
			out.WriteRune(utf8.RuneError)
			i--
			continue
		}
		lower, upper = 0x80, 0xBF
		cp = cp<<6 | rune(c&0x3F)
		if seen++; seen == needed {
			out.WriteRune(cp)
			needed, seen, cp = 0, 0, 0
		}
	}
	if needed != 0 {
		out.WriteRune(utf8.RuneError)
	}
	return out.String()
}

// plainGit runs git with the caller's environment, as readStartGuide does.
func plainGit(args ...string) (string, error) {
	out, err := runGit(args, os.Environ(), 1024*1024)
	if err != nil {
		return "", err
	}
	return utf8String(out), nil
}
