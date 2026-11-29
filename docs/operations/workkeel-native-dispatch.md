# Native dispatch and model selection

Workkeel 3.0.0 removes native dispatch. The supplied-source review mode of the
Codex host runtime below remains until that runtime leaves.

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
