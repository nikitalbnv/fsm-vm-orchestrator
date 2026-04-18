# Postmortem

This rewrite started from a review of the original prototype. The main misses were not about syntax or API usage; they were about systems shape.

## What The Original Submission Already Did Well

- placement was deterministic and documented
- resource units were explicit and coherent
- `start` already had better durable-stage thinking than a simple script
- recovery already preferred honesty (`in_doubt`) over fake certainty
- tests already covered several restart windows without a real fleet

## What Was Missing

### Durable stages were uneven

`start` had meaningful checkpoints, but `stop` and `terminate` still looked closer to:

- mark action as running
- perform side effect
- commit final coarse state

That shape is workable, but it does not explain enough about what survives a crash between the side effect and the final commit.

### Provider truth was implicit

The original prototype only had coarse VM truth plus operation truth. After a crash, recovery often had to choose between:

- assuming too much from partial local state, or
- marking broad ambiguity with `in_doubt`

That was honest, but not as strong as reconciling against a durable model of external reality.

### Error handling was not classified strongly enough

`no_fit` and internal scheduler failures were both surfaced as generic failed operations with strings. That made the system less explainable and less auditable.

## What Changed

- added durable provider rows as fake external machine truth
- added `stopped_remote`, `stop_confirmed`, and `delete_confirmed` checkpoints
- made recovery consult both phase and provider state
- added machine-readable operation error codes
- rewrote docs around goals, non-goals, alternatives, and crash windows

## Lessons Learned

### 1. Named phases are not enough

A transition name only matters if it represents a durable fact that changes recovery behavior.

### 2. Coarse truth and external truth should not be conflated

The orchestrator's belief that a VM is `running` is different from the provider's durable record that boot completed.

### 3. Conservative recovery is necessary but not sufficient

`in_doubt` is good when the system cannot prove truth. It should not be the only answer when another durable source of truth exists.

### 4. Testability improves design

Adding a fake durable provider made crash windows easier to explain, easier to test, and easier to recover from.

### 5. Docs need to explain why fast

The final docs now lead with goals, tradeoffs, alternatives, and crash matrices so a reviewer does not have to reverse-engineer intent from code.

## What I Would Do Next

- add explicit retryability semantics per error code
- model operator reconciliation actions for `in_doubt`
- add diagrams for lifecycle and recovery convergence
- add a small JSON output mode to the CLI for scripted demos
