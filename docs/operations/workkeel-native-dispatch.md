# Native dispatch and model selection

Workkeel 3.0.0 removes native dispatch, model routing and the Codex host runtime.

## Supplied-source review (moved out of the core)

> Removed from Workkeel in 3.0.0. The Codex host runtime, including
> `createLocalCodexSubscriptionRuntime` and its supplied-source review mode,
> left the repository with goals and autonomy. Use Workkeel 2.1.0 for it.
> Workkeel starts no Codex process.

## Native dispatch (moved out of the core)

> Removed from Workkeel in 3.0.0. The `workkeel dispatch prepare|plan|bind|show`
> commands, the dispatch policy and classifier, the
> `scripts/prepare-workkeel-dispatch.mjs` helper and the personal selector
> bridge left the repository. Use Workkeel 2.1.0 to prepare, plan, bind or show
> dispatch tickets. The full 2.1 guide is kept in the private Workkeel tools
> archive.

Workkeel does not read, change or delete existing `.ai-org/dispatch/` tickets or
the `.ai-org/artifacts/<task>/dispatch-claim-*.json` claim proofs, with one
read-only exception: `workkeel task metrics` validates the ticket of a 2.x host
usage binding that names one, as Workkeel 2.1.0 did, before it reports that
binding (see [native execution reports](workkeel-usage.md#native-execution-reports)).
A ticket with a layered model selection (`model_policy` set) needs model
routing, which left in 3.0.0, so its binding is reported as unavailable, like
any other ticket that fails a check.
