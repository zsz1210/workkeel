package native

import (
	"regexp"
	"strings"

	"github.com/zsz1210/workkeel/internal/jsv"
)

// The runtime plan of the Workkeel 2.x module workkeel-runtime: per-thread
// model transport settings for a complete task contract. It neither starts an
// agent nor contacts a provider.

var (
	subscriptionModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	credentialEnv     = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

// codexModelConnectionParams is codexModelConnectionParams in
// the Workkeel 2.x module workkeel-runtime.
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
		return nil, stopInput("Unsupported model connection: credential_env and base_url must be strings")
	}
	if strings.Join(keys, ",") != "base_url,credential_env,kind,model,provider,selection" || kind != "gateway" ||
		!contains([]string{"litellm", "openai-compatible"}, provider) ||
		c.Get("selection") != "fixed" || !isText || jsv.Trim(model) == "" || !credentialEnv.MatchString(env) {
		return nil, fail
	}
	// try { url = new URL(base_url) } catch { throw "Invalid gateway endpoint" }
	u, err := parseGatewayURL(base)
	if err != nil {
		return nil, err
	}
	if u.failure {
		return nil, plain("Invalid gateway endpoint")
	}
	if u.otherScheme {
		// Not reached: planTaskRuntime runs this only for a complete
		// contract, whose base_url passed validGatewayUrl. Whether new URL
		// throws for another scheme is not ported.
		return nil, unsupported("Unsupported gateway base_url %s: Workkeel 3 reads http and https base URLs only", jsv.Compact(unknownName(base)))
	}
	loopback := u.hostname == "localhost" || u.hostname == "127.0.0.1" || u.hostname == "[::1]"
	if allowed := u.scheme == "https" || loopback; u.credentials || u.search || u.hash || !allowed {
		return nil, plain("Gateway endpoint must be HTTPS or loopback HTTP and contain no credentials")
	}
	href := u.href
	name := "workkeel_" + digest(connection)[:16]
	return jsv.O("model", model, "modelProvider", name, "config", jsv.O("model_providers."+name,
		jsv.O("name", "Workkeel fixed gateway", "base_url", strings.TrimSuffix(href, "/"), "env_key", env,
			"wire_api", "responses", "requires_openai_auth", false))), nil
}

// planTaskRuntime is planTaskRuntime in the Workkeel 2.x module
// workkeel-runtime.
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
// the Workkeel 2.x module workkeel-cli.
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
