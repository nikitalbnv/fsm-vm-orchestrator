# Code Map

This is a quick guide to where the important logic lives.

## Entry points

- `cmd/orchestrator/main.go`
  - CLI parsing
  - store/workflow service startup
  - command dispatch and output formatting

## Domain model

- `internal/model/types.go`
  - VM, host, operation, resource, and enum types
- `internal/model/state.go`
  - coarse lifecycle guards
  - resource usage helpers

## Persistence

- `internal/store/bolt.go`
  - BoltDB-backed persistence implementation
  - bucket initialization
  - CRUD and active-op enforcement
- `internal/store/tx.go`
  - transaction interface used by higher layers
- `internal/store/store.go`
  - shared store errors

## Provider model

- `internal/provider/provider.go`
  - durable fake provider state backed by BoltDB
  - external machine truth used during recovery

## Config loading

- `internal/config/hosts.go`
  - host JSON parsing
  - host sync into the durable store

## Scheduling

- `internal/scheduler/feasibility.go`
  - fleet usage derivation
  - per-host feasibility checks
- `internal/scheduler/bestfit.go`
  - deterministic best-fit placement

## Service layer

- `internal/orchestrator/service.go`
  - service wiring
  - workflow-enabled constructor
  - recovery on startup
- `internal/orchestrator/commands.go`
  - create/start/stop/terminate APIs
  - active-op idempotency/conflict behavior

## FSM workflows

- `internal/workflow/common.go`
  - workflow engine setup
  - FSM registration/resume plumbing
  - shared helpers
- `internal/workflow/create.go`
  - create workflow
- `internal/workflow/start.go`
  - start workflow and placement transition
  - provider-backed `booted` checkpoint
- `internal/workflow/stop.go`
  - stop workflow
  - `stopped_remote` checkpoint
- `internal/workflow/terminate.go`
  - terminate workflow
  - `stop_confirmed` and `delete_confirmed` checkpoints

## Recovery

- `internal/recovery/reconcile.go`
  - orphaned operation reconciliation
  - provider-backed convergence for abandoned starts, stops, and terminates

## Tests to read first

- `internal/workflow/start_test.go`
  - best place to understand intended orchestration semantics
- `internal/recovery/reconcile_test.go`
  - best place to understand restart behavior
- `cmd/orchestrator/main_test.go`
  - CLI smoke coverage
- `internal/scheduler/bestfit_test.go`
  - placement policy examples
