package native

import (
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

var (
	commandGroups = []string{"task", "usage", "dispatch", "intake", "runtime", "instructions", "skills", "context",
		"learning", "model-policy", "skill-lifecycle", "autonomy", "retention", "goal", "policy"}
	singleOptions = []string{"policy", "source", "request", "id", "fingerprint", "actor", "revision", "base", "claim", "summary",
		"judgment", "rollback", "mode", "expect", "goal", "risk", "principal", "builder", "reviewer", "attempt", "approval", "days", "previous", "cutoff", "timezone", "stale-after", "projects-file"}
	multipleOptions = []string{"evidence", "acceptance", "write", "read", "include", "exclude", "unresolved", "project", "skill"}
	booleanOptions  = []string{"json", "report", "strict", "pre-claim"}
)

func optionType(name string) string {
	switch {
	case contains(singleOptions, name), contains(multipleOptions, name):
		return "string"
	case contains(booleanOptions, name):
		return "boolean"
	}
	return ""
}

type option struct {
	name, rawName string
	value         *string
	inline        bool
}

// commandLine is the result of parseCommandLine in src/workkeel-cli-flags.mjs.
type commandLine struct {
	command     string
	action      jsv.Value // string or nil
	target      string
	targetGiven bool
	options     map[string]any // "--name" → string, []string or true
	order       []string       // option keys in first-set order
	json        bool
}

func (c *commandLine) set(key string, v any) {
	if _, ok := c.options[key]; !ok {
		c.order = append(c.order, key)
	}
	c.options[key] = v
}

// str returns a single-valued option and whether it was given.
func (c *commandLine) str(key string) (string, bool) {
	v, ok := c.options[key].(string)
	return v, ok
}

func optionLike(v string) bool { return jsv.Len(v) > 1 && strings.HasPrefix(v, "-") }

// parseCommandLine is parseCommandLine in src/workkeel-cli-flags.mjs, with
// node:util parseArgs in strict mode reproduced for this option table.
func parseCommandLine(args []string) (*commandLine, error) {
	var tokens []option
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		units := jsv.UTF16(arg)
		hasNext := i+1 < len(args)
		switch {
		case arg == "--":
			positionals = append(positionals, args[i+1:]...)
			i = len(args)
		case len(units) == 2 && units[0] == '-' && units[1] != '-':
			tokens = append(tokens, option{name: jsv.FromUTF16(units[1:2]), rawName: arg})
		case len(units) > 2 && units[0] == '-' && units[1] != '-':
			// A short option group expands to one short option per code unit;
			// none of them is a known option.
			for _, u := range units[1:] {
				tokens = append(tokens, option{name: jsv.FromUTF16([]uint16{u}), rawName: "-" + jsv.FromUTF16([]uint16{u})})
			}
		case len(units) > 2 && strings.HasPrefix(arg, "--") && !strings.Contains(arg[3:], "="):
			t := option{name: arg[2:], rawName: arg}
			if optionType(t.name) == "string" && hasNext {
				v := args[i+1]
				t.value = &v
				i++
			}
			tokens = append(tokens, t)
		case len(units) > 2 && strings.HasPrefix(arg, "--"):
			index := strings.Index(arg, "=")
			v := arg[index+1:]
			tokens = append(tokens, option{name: arg[2:index], rawName: "--" + arg[2:index], value: &v, inline: true})
		default:
			positionals = append(positionals, arg)
		}
	}
	optionError := func(msg string) error { return plain("Unknown, repeated or incomplete Workkeel option: " + msg) }
	c := &commandLine{options: map[string]any{}}
	for _, t := range tokens {
		typ := optionType(t.name)
		if typ == "" {
			return nil, optionError("Unknown option '" + t.rawName + "'. To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- " + jsv.QuoteString(t.rawName))
		}
		if typ == "string" && t.value == nil {
			return nil, optionError("Option '--" + t.name + " <value>' argument missing")
		}
		if typ == "boolean" && t.value != nil {
			return nil, optionError("Option '--" + t.name + "' does not take an argument")
		}
		if !t.inline && t.value != nil && optionLike(*t.value) {
			return nil, optionError("Option '" + t.rawName + "' argument is ambiguous.\nDid you forget to specify the option argument for '" + t.rawName +
				"'?\nTo specify an option argument starting with a dash use '" + t.rawName + "=-XYZ'.")
		}
		key := "--" + t.name
		switch {
		case typ == "boolean":
			if t.name == "json" {
				c.json = true
			} else {
				c.set(key, true)
			}
		case contains(multipleOptions, t.name):
			list, _ := c.options[key].([]string)
			c.set(key, append(list, *t.value))
		default:
			c.set(key, *t.value)
		}
	}
	seen := map[string]bool{}
	for _, t := range tokens {
		if contains(singleOptions, t.name) {
			if seen[t.name] {
				return nil, optionError("--" + t.name + " is repeated")
			}
			seen[t.name] = true
		}
	}
	c.command = "help"
	if len(positionals) > 0 {
		c.command, positionals = positionals[0], positionals[1:]
	}
	if contains(commandGroups, c.command) {
		if len(positionals) > 0 {
			c.action, positionals = positionals[0], positionals[1:]
		}
	}
	target := "."
	c.targetGiven = len(positionals) > 0
	if c.targetGiven {
		target, positionals = positionals[0], positionals[1:]
	}
	if len(positionals) > 0 {
		return nil, plain("Unexpected argument: " + positionals[0])
	}
	abs, err := resolvePath(target)
	if err != nil {
		return nil, err
	}
	c.target = abs
	return c, nil
}
