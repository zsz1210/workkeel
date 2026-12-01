# Task metrics and native execution reports

Workkeel reads the execution measurements that a project already records. It
never calls a model to get time, tokens or explanations. Task execution by a
coding tool is separate and can use tokens.

Workkeel 2.0.0 removed the local observer website (`workkeel monitor`) and the
workflow runner (`workkeel workflow`). Read measurements with the JSON commands
on this page.

## Task execution measurements

Read model choices, tokens and execution time for a task. The command does not
launch a model or a server. It works in an initialized task-first project:

```sh
workkeel task metrics /path/to/project --id WK-example
```

Replace the example task ID with an existing ID. The command returns JSON and is
read-only. It needs no background collector, browser, API key or extra
dependency.

### Coverage and defaults

Workkeel 2.x could bind native coding-agent operations to a task and collect
their measurements; see [native execution reports](#native-execution-reports).
Workkeel does **not** collect unbound sessions or other desktop tasks. A task without recorded
measurements has `coverage: unobserved` and null totals. Native-only coverage is
`bound-host-operations-only`. Native reports stay partial task coverage, even
when a bound operation has completed.

A project can contain run journals that the workflow runner wrote before 2.0.0,
in the private `.ai-org/execution/<run-id>/` directory. Workkeel does not delete
these journals. `task metrics` still includes them, and reports
`recorded-workflow-runs-only` or `recorded-workflow-and-bound-host-operations`
for them. These values limit the scope. They do not prove the full development
cost of the task.

### Reading the fields

| Field | Meaning |
| --- | --- |
| `requested_model` | Model selected by the approved execution policy; null for an unspecified native model |
| `runtime_model` | Model confirmed by the runtime configuration, not proof of the serving backend |
| `observed_model` | Provider-observed backend model when supplied; currently null for the Codex adapter |
| `usage.*.total` | Sum across recorded operations only when each has a final result and that metric is known |
| `usage.*.known_subtotal` | Sum of available final values or latest partial snapshots; never a substitute for an incomplete total |
| `usage.*.complete` | Whether the recorded-operation total is available; not whether the task is finished |
| `adapter_elapsed_ms` | Monotonic duration of one adapter call, including setup, tools and cleanup, on return or exception |
| `observed_elapsed_ms` | Adapter-call duration at the latest persisted observation; not a live liveness guarantee |
| `timing.adapter_work_ms` | Sum of measured adapter-call durations; parallel calls overlap, so it may exceed wall time |
| `wall_elapsed_ms` | Run creation to read time, or terminal status time; includes approvals, pauses and downtime |
| `progress` | Recorded/completed/unresolved attempts; no invented percentage for remaining agent work |

Null means unknown. Confirmed zero remains zero. Totals are field-specific: known
output tokens do not make unknown input tokens known. No monetary cost is inferred
from tokens. Codex monthly-subscription cost and quota conversion remain unknown;
`cost_usd` is null. Workkeel does not certify a reported cost as an invoice.

Queries verify record checksums and reject missing or corrupt entries. A changing
record asks the caller to retry the read. This does not authorize a retry of the
execution. No observation satisfies review or acceptance gates.

## Native execution reports

> Removed from Workkeel in 3.0.0. The `workkeel usage bind|report|activity|collect|close`
> commands, the source-checkout collector helpers and native dispatch tickets
> left the repository. Use Workkeel 2.1.0 to bind, report or collect host usage.
> The full 2.1 guide is kept in the private Workkeel tools archive.

`workkeel task metrics` still reads the host usage records a Workkeel 2.x project
already has in the private, ignored `.ai-org/host-usage/` directory. The read is
the one Workkeel 2.1.0 performed:

- Each binding record and its measurement projection must pass the 2.1 checks:
  the store's `*` ignore file, one directory per binding with no symlinks,
  record checksums and the task claim the binding names.
- A binding that names a 2.x dispatch ticket is ignored after its own record
  checks: Workkeel 3.0.0 does not read the ticket under `.ai-org/dispatch/`,
  and the binding adds no run and no error for any task. Workkeel 2.1.0 read
  the ticket and reported the run with its dispatch fields.
- Workkeel 3.0.0 also ignores 2.0 workflow execution journals under
  `.ai-org/execution/<run-id>/`. An entry there whose name is not a run ID
  still stops the metrics with `Unexpected execution entry; task measurements
  are incomplete`.
- A binding that does not load stops every task's metrics with
  `Native host measurement journal unavailable`. A binding that loads but fails a
  later check, or that recorded a collector error, stops only its own task's
  metrics.
- Native totals are **known subtotals**: input plus output tokens the runtime
  reported, with missing values null and measured zero kept as zero. A host
  turn reference (`usage_scope.turn_reference`) is listed per operation and is
  never added to task totals.

The read never writes the host usage or dispatch stores: it rebuilds no
projection, takes no writer lock and deletes nothing.
