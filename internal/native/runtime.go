package native

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The runtime plan of src/workkeel-runtime.mjs: per-thread model transport
// settings for a complete task contract. It neither starts an agent nor
// contacts a provider.

var (
	subscriptionModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	credentialEnv     = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

// gatewayHref is new URL(value).href for a base URL gatewayHost accepted:
// the default port is dropped, a port loses its leading zeros and "." and
// ".." path segments are resolved, as WHATWG URL serialization does. The
// path holds only unreserved characters and "/", so nothing is escaped.
func gatewayHref(value string) (string, error) {
	m := simpleGatewayURL.FindStringSubmatch(value)
	if m == nil {
		return "", needNode("gateway base_url needs WHATWG URL parsing")
	}
	scheme, host, port, path := m[1], m[2], m[3], m[4]
	href := scheme + "://" + host
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n > 65535 {
			return "", needNode("gateway base_url port")
		}
		defaultPort := scheme == "http" && n == 80 || scheme == "https" && n == 443
		if !defaultPort {
			href += ":" + strconv.Itoa(n)
		}
	}
	var segments []string
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, part := range parts {
		last := i == len(parts)-1
		switch part {
		case "..":
			if len(segments) > 0 {
				segments = segments[:len(segments)-1]
			}
			if last {
				segments = append(segments, "")
			}
		case ".":
			if last {
				segments = append(segments, "")
			}
		default:
			segments = append(segments, part)
		}
	}
	return href + "/" + strings.Join(segments, "/"), nil
}

// codexModelConnectionParams is codexModelConnectionParams in
// src/workkeel-runtime.mjs.
func codexModelConnectionParams(connection jsv.Value) (*jsv.Object, error) {
	c := jsv.Obj(connection)
	kind := jsv.Get(connection, "kind")
	if kind == "native" && c != nil && c.Len() == 1 {
		return jsv.NewObject(), nil
	}
	if kind == "codex-subscription" {
		keys := append([]string{}, c.Keys()...)
		sortStrings(keys)
		model, _ := c.Get("model").(string)
		effort, _ := c.Get("effort").(string)
		if strings.Join(keys, ",") != "effort,kind,model" || !subscriptionModel.MatchString(model) ||
			!contains([]string{"low", "medium", "high", "xhigh", "max", "ultra"}, effort) {
			return nil, plain("Codex subscription needs an explicit model and supported reasoning effort")
		}
		return jsv.O("model", model, "modelProvider", "openai", "config", jsv.O("model_reasoning_effort", effort)), nil
	}
	fail := plain("A fixed gateway model and credential environment name are required")
	if c == nil {
		return nil, fail
	}
	keys := append([]string{}, c.Keys()...)
	sortStrings(keys)
	// The record's contract passed the schema, so these fields are strings;
	// RegExp.test would coerce other values.
	model, isText := c.Get("model").(string)
	env, envText := c.Get("credential_env").(string)
	provider, _ := c.Get("provider").(string)
	base, baseText := c.Get("base_url").(string)
	if c.Has("credential_env") && !envText || c.Has("base_url") && !baseText {
		return nil, needNode("gateway connection field is not a string")
	}
	if strings.Join(keys, ",") != "base_url,credential_env,kind,model,provider,selection" || kind != "gateway" ||
		!contains([]string{"litellm", "openai-compatible"}, provider) ||
		c.Get("selection") != "fixed" || !isText || jsv.Trim(model) == "" || !credentialEnv.MatchString(env) {
		return nil, fail
	}
	_, valid, err := gatewayHost(base)
	if err != nil {
		return nil, err
	}
	if !valid {
		return nil, plain("Gateway endpoint must be HTTPS or loopback HTTP and contain no credentials")
	}
	href, err := gatewayHref(base)
	if err != nil {
		return nil, err
	}
	name := "workkeel_" + digest(connection)[:16]
	return jsv.O("model", model, "modelProvider", name, "config", jsv.O("model_providers."+name,
		jsv.O("name", "Workkeel fixed gateway", "base_url", strings.TrimSuffix(href, "/"), "env_key", env,
			"wire_api", "responses", "requires_openai_auth", false))), nil
}

// planTaskRuntime is planTaskRuntime in src/workkeel-runtime.mjs.
func planTaskRuntime(contract *jsv.Object) (*jsv.Object, error) {
	validation, err := validateTaskContract(contract, float64(nowMillis().UnixMilli()), true)
	if err != nil {
		return nil, err
	}
	if !validation.complete() {
		return nil, plain("Runtime planning requires a complete current task contract")
	}
	execution := jsv.Obj(contract.Get("execution"))
	runtime := execution.Get("runtime")
	if jsv.Get(runtime, "kind") == "adapter" && jsv.Get(runtime, "adapter_id") != "codex-app-server" {
		return nil, plain("Unsupported runtime adapter; native host-owned execution remains available")
	}
	connection := execution.Get("model_connection")
	if jsv.Get(connection, "kind") == "policy" {
		return jsv.O("schema_version", "workkeel.runtime-plan/v1", "authority", "observation-only", "mutation_status", "no-write",
			"runtime", runtime, "model_connection", connection, "execution_authorized", false,
			"automatic_launch_supported", false, "provider_contact", false, "boundary_enforcement", "host-responsibility",
			"next_action", "Run the task in your enforcing runtime host under the pinned policy, then record it with task claim, handoff, review and close. Workkeel 2.0.0 removed workflow plan."), nil
	}
	parameters, err := codexModelConnectionParams(connection)
	if err != nil {
		return nil, err
	}
	return jsv.O("schema_version", "workkeel.runtime-plan/v1", "authority", "observation-only", "mutation_status", "no-write",
		"runtime", runtime, "model_connection", connection, "connection_fingerprint", digest(connection),
		"thread_start_overrides", parameters, "thread_resume_overrides", parameters,
		"operations", jsv.O("start", "thread/start then turn/start", "resume", "thread/resume", "cancel", "turn/interrupt", "result", "turn/completed"),
		"transport_implementation", "src/codex-app-server-provider.mjs", "execution_authorized", false,
		"automatic_launch_supported", false, "provider_contact", false, "boundary_enforcement", "host-responsibility",
		"limitations", jsv.A(
			"This is per-thread configuration, not a launched or accepted task.",
			"Keep the same connection fingerprint on resume; never silently switch providers.",
			"The existing provider uses broader filesystem/network controls than this contract; host enforcement must be reviewed before launch.",
			"Responses API, tool behavior, model alias and gateway routing require live qualification.",
			"A fixed requested alias does not prove the gateway has disabled server-side fallbacks.",
			"Credentials are read only by the selected runtime; no global configuration is modified.")), nil
}

// runRuntimePlan is the runtime plan branch of runCommand in
// src/workkeel-cli.mjs.
func (s *session) runRuntimePlan(line *commandLine) (*jsv.Object, error) {
	if err := allow(line, "--id"); err != nil {
		return nil, err
	}
	id, err := required(line, "--id")
	if err != nil {
		return nil, err
	}
	item, err := readNativeTask(line.target, id)
	if err != nil {
		return nil, err
	}
	return planTaskRuntime(jsv.Obj(item.Get("contract")))
}
