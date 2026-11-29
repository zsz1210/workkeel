# Native dispatch and model selection

The main conversation keeps the user's selected model. Newly delegated operations
get explicit selections, bounded scopes and generated execution IDs. Nicknames are
optional. Registered actors remain accountability keys, separate from models.

## Supplied-source review

Trusted embedding code can opt into
`createLocalCodexSubscriptionRuntime(target, { sourceReview: true })` when the
coordinator has supplied the complete source packet and applicable requirements.
This is separate from repository review, which may need file-reading tools. It
does not become the default for every review activity.

This mode requires a fresh conversation, no write roots, named Skills, external
resources or tool networking. The local host checks the installed protocol version,
disables executable/image/browser tool features and Skill discovery, and the
runtime sends empty environment/capability lists. Effective configuration must
confirm restrictions before inference. Unexpected tool or unknown operation events
fail the review. Permissions, model identity, expiry and usage checks still apply.

The model receives the supplied packet without instructions to discover repository
files or append lifecycle reporting fields. The requested answer format is retained
inside the normal runtime result's `output`; the coordinator records checks, Skill
use, provenance and acceptance separately. Missing source context needs attention,
not an inferred clean review. Resume and combinations with repository-role contracts
are rejected. Existing ordinary coding callers retain their behavior.

## Project policy

Save the reviewed policy and include its path in a new task brief's
`environment.data.policy_refs`. Approval pins exact bytes; existing contracts cannot
acquire a changed policy by editing a file afterward.

```json
{
  "schema_version":"workkeel.dispatch-policy/v1",
  "models":[
    {"alias":"small","provider":"local","model":"your-small-model","reasoning":null,"data_classes":["public","internal"]},
    {"alias":"review","provider":"your-provider","model":"your-reviewed-model","reasoning":"high","data_classes":["public","internal"]}
  ],
  "default_alias":"small","conservative_alias":"review","parallelism":2
}
```

Names above are placeholders. Use models approved and actually supported by the
host. There is no framework default vendor, paid API requirement or universal
reasoning scale. Host capabilities and permitted data classes must match.

### Layered settings for new operations (moved out of the core)

> Moved out of the core in Workkeel 3.0.0. The `workkeel model-policy` command is
> removed; use Workkeel 2.1.0 to draft, approve, show or preview a model policy.
> Dispatch still reads an approved version that its pinned bridge names until
> the dispatch subsystem itself leaves the core. Workkeel never changes or deletes
> existing `.ai-org/model-policies` records. The core keeps only the shape checks
> for the `model_policy` pin, model `routing` entries and runtime routing tuples
> that execution policies and runtime results may carry.

A model policy independently configures model, reasoning and service as
inherited, automatic or fixed. It can narrow the model catalog already approved
for the task. Workkeel 2.1.0 saves a draft with `model-policy draft`. A saved
draft needs exact-version approval with `model-policy approve`; neither save nor
approval starts an operation.

To authorize runtime adoption, a new pinned dispatch policy may include:

```json
{"model_policy":{"policy_id":"project-routing","version":1,"sha256":"exact-approved-policy-digest","min_quality":0}}
```

This is an additional field on the existing dispatch policy, not a complete policy
file. Each approved model entry can additionally declare `reasoning_efforts` and
`service_tiers`. Those explicit lists constrain the selected tuple; absence does
not authorize overriding scalar reasoning or inventing service support. Approve
the policy bytes through a new native task contract before dispatch. Existing
immutable contracts and tickets cannot adopt changed policy files.

New `dispatch prepare` requests optionally include `model_policy` with the exact
`policy_id`, `version`, `sha256` and optional `context:{role}`. The pinned bridge
also applies when the request omits this field. Task, node and activity context
comes from the actual task and dispatch node. Model allowlist, data classification,
risk, approved quality floor and actual host support are hard constraints. High
risk retains the conservative alias constraint. Cost/quota preferences cannot lower
those constraints. Same-layer conflicts and unavailable fixed values fail explicitly.

Layered capabilities include each model's `service_tiers` as well as its reasoning
list. The resulting immutable ticket contains `model_snapshot`, the policy pin and
the exact capability fingerprint. Requested, selected and reported values remain
distinct. New operations require the active exact approved policy version; already
prepared tickets retain their historical approved version after later activation.

For a layered ticket, `dispatch bind` also requires `capabilities` and an attributed
`runtime_selection:{provider,model,reasoning,service}` matching that exact tuple.
Direct `usage bind` must supply the same proof in `routing_ack`; it cannot bypass
the routing guard. A capability declaration alone is not execution proof, and local
acknowledgements are not provider-authenticated records. The host must genuinely
select and enforce the declared settings before reporting them.

## Dispatch sequence

1. Claim the task. Split work into nodes with `id`, `activity_kind`, `depends_on`,
   `read_paths` and `write_paths`. Kinds are `planning`, `implementation`, `review`,
   `repair`, `verification`. Review nodes are read-only.
2. `dispatch plan` takes `{policy,plan:{nodes,completed,running}}`. Its ready group
   respects dependencies, read/write conflicts and parallel limits. Record actual
   completion before requesting the next group. Planning does not launch a model.
3. `dispatch prepare` takes `operation_id`, `task_id`, `actor`, `claim_id`,
   `contract_sha256`, pinned `policy_ref`, `node`, `capabilities`, and optional
   `route`/`display_label`. Identical retries return the original UUID; conflicting
   retries stop. Keep the operation ID stable after an uncertain result.
4. Pass the ticket's `selected.model` and `selected.reasoning` explicitly to the
   host's agent-start tool with only necessary context and approved scope. If the
   host cannot select that tuple, report the mismatch; never silently inherit the
   coordinator model. The host still enforces filesystem, tools and networking.
5. Before product work, bind the returned exact thread/turn with `dispatch bind`
   and `{execution_id,source}`; the host measures its own intervals.
   Binding rechecks active dependency/conflict limits. A local runner or
   other host uses `source.kind:"host-report"`; the optional Codex reader uses an
   explicitly selected rollout path. No unrelated conversations are discovered.
6. Report the host's own usage and actual intervals. Retry collection after a late host completion row without
   restarting the clock. Pause while awaiting a person. The coordinator
   must not count idle waiting for a child as its own work. Preserve unknown data.
7. An actual different Agent reviews the exact candidate and records the ordinary
   lifecycle review. Prepare/bind its operation before handoff; existing bindings
   may finish afterward. A new binding after handoff is not authorized by the old
   implementation claim. A generated ID alone does not prove independence.

Use one operation per activity kind; a review or repair needs its own prepared
ticket and exact host binding. Report completion before releasing or closing the
task, and inspect the report instead of treating a successful host turn as proof
that usage was captured.

Prepare the bounded review packet when the candidate and relevant checks are
ready. It should identify the exact revision, changed paths, acceptance, completed
checks and unresolved issues. Let independent verification commands retain their
own output; the reviewer need not repeatedly reload progress while waiting.
One final behavioral candidate still needs the complete verification gate.

```sh
workkeel dispatch plan . --request plan.json
workkeel dispatch prepare . --request dispatch.json
workkeel dispatch show . --id <returned-execution-id>
workkeel dispatch bind . --request binding.json
workkeel usage report . --request result.json
workkeel usage activity . --request intervals.json
```

Capabilities have shape `{host,models:[{provider,model,reasoning:["high",null]}]}`.
`route.alias` chooses an approved model. Eligible local classifier advice chooses
its approved alias; ineligible advice and `route.risk:"high"` use the conservative
alias. Classifier metadata is `{alias,eligible,name,tier,selection_reason,model_called:false}`
under `route.classifier`. Complexity scores are not confidence probabilities.

## Existing personal LiteLLM selector

The source-checkout helper connects the already installed selector:

```sh
node scripts/prepare-workkeel-dispatch.mjs /absolute/project /absolute/request.json /absolute/personal-tool/route.mjs /absolute/private/machine.json
```

The request is `{dispatch:<prepare request>,prompt:<bounded description>,profile:"auto"}`.
Profiles are `auto`, `bounded-low-risk` and `review`. The helper maps the guarded
result to one unique approved model alias and saves selection metadata, not the
prompt. It explicitly imports a trusted local module exporting
`preview(prompt,{profile,config})`; review that executable module before use.
This helper is not a sandbox for arbitrary plugins.

The existing personal selector uses LiteLLM 1.101.0's network-disabled local heuristic
and conservative guards. It calls neither a classifier model nor LiteLLM Proxy.
The helper installs and vendors nothing, leaves the original personal tool intact,
and changes no account or global model settings. Other local classifiers may
implement the same interface. Execution through a gateway is a separate choice.

## Records and limits

Immutable tickets are ignored project-local intent records under `.ai-org/dispatch`,
bounded to 1,024 entries. A ticket does not prove execution. Usage bindings record
the exact host source, selected/reported model and activity kind. Export deliberately;
task metrics contain no raw prompt, private source path or credential.

`task metrics` reports the measured duration of each operation and sums them.
Parallel operations can overlap, including across kinds, so the sum can exceed
wall time. `task summary` reports lifecycle residence separately; do not add the
two. Unknown, partial and measured zero remain distinct. See [native reporting](workkeel-usage.md#native-execution-reports).

Hosts must actually consume tickets and report execution. Workkeel cannot intercept
arbitrary desktop tool calls. Repository instructions require this path for new
approved delegation; unsupported hosts expose their selection or reporting gap.

### Retained claim evidence

New dispatch preparation retains the original claim body before creating its
ticket. Identical retries do not replace that proof. Some older cancellations
removed the active claim ID. An older historical dispatch then remains unavailable
unless an operator explicitly retains the original task body
at `.ai-org/artifacts/<task-id>/dispatch-claim-<claim-event-hash>.json`.
The reader uses the normal task validator and requires the exact task version,
contract, actor, claim ID and complete history prefix. The last event's body hash
must match the snapshot and the current canonical chain. A copied ticket or a
reconstructed claim ID is insufficient. Missing, changed, oversized or symlinked
proofs fail closed. Readers do not scan Git or conversations to find a snapshot.

This restores access to existing measurements only. It neither revives a claim
nor permits new execution, rewrites task/ticket history, invents measurements or
accepts a delivery. Preserve the exact snapshot bytes and review the source before
retaining it; live execution still requires the current approved claim.
Missing proof is reported as `host-claim-proof-missing`; invalid proof is
`host-claim-proof-invalid`. Neither error is a media-file error. Never reconstruct
an old claim from a ticket or reinterpret unavailable usage as zero.

The source repository's development dispatch policy is private, project-owned
configuration. Its model choices and worker limits are not provider restrictions
imposed on other projects.

## Delivery helpers (moved out of the core)

> Removed from Workkeel in 3.0.0. The source-checkout delivery helpers
> (compact resumption, delivery evidence preflight and report, prepared
> lifecycle requests, expected-operation checks, the test evidence recorder)
> and the Claude supplied-source review protocol are no longer part of this
> repository. Use a Workkeel 2.1.0 source checkout to run them. Ordinary work
> uses the [direct native lifecycle](../getting-started/workkeel.md#claim-deliver-review-accept);
> the native task, dispatch and usage commands are unchanged.
