# Workkeel terminology

Use the established terms below for current Workkeel tasks. Names of persisted
schemas and historical records remain exact identifiers, not terms to rewrite.

| Term | Meaning in Workkeel | Important distinction |
| --- | --- | --- |
| Task contract | Approved goal, scope, actor, environment and acceptance criteria | Not an executable prompt or proof of completion |
| Agent / Principal | The executing identity / the human authority sponsoring it | Attributed IDs are not authenticated accounts; a second Agent is not a second human |
| Agent harness engineering | Designing instructions, tools, boundaries and checks around an agent | Workkeel orchestrates tasks; the coding runtime owns its internal agent loop |
| Context engineering | Supplying relevant instructions, Skills and evidence at the right task boundary | Not unconditional whole-repository reading or compression of authority |
| Feedback loop | Execute, evaluate and revise within declared limits | Not automatic learning, policy changes or unlimited retries |
| Human-in-the-loop | Stop for an attributed approval tied to a specific pending action | An approval does not expand the task's permissions |
| Policy-based model routing | In Workkeel 2.x, choosing a model from approved explicit/rule/default settings | Workkeel 3.0.0 removed model policy; it records the contract's model connection and chooses no model |
| Runtime adapter | Trusted host code implementing compatibility, start, resume, cancel and results | An LLM gateway provides model transport, not the coding runtime's tools or sandbox |
| Requested / runtime-confirmed / observed model | The selected name / runtime's reported configuration / independently available backend observation | Unknown observations stay null; an alias alone does not prove the backend |
| Skill | A task-relevant project method with instructions and verification | Selection, reading, application and outcome quality are separate checks |

These terms describe concrete behavior in the [task contract](task-contract.md)
and the [context guide](../extensions/workkeel-context.md). We use **feedback
loops**, not a new product-specific meaning for “Loop Engineering.”
