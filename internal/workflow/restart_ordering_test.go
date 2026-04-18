package workflow

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/recovery"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
	"github.com/oklog/ulid/v2"
	"github.com/superfly/fsm"
)

func TestServiceStartupReconcilesStaleRunBeforeResume(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "orchestrator.db"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	defer db.Close()

	if err := db.SetCPUOvercommitRatio(1.0); err != nil {
		t.Fatalf("SetCPUOvercommitRatio returned error: %v", err)
	}
	if err := db.UpsertHost(model.Host{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}); err != nil {
		t.Fatalf("UpsertHost returned error: %v", err)
	}
	if err := db.CreateVM(model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated}); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
	if err := db.CreateOperation(model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStart, Status: model.OperationStatusPending}); err != nil {
		t.Fatalf("CreateOperation returned error: %v", err)
	}

	engine, err := NewEngine(filepath.Join(dir, "fsm"), db)
	if err != nil {
		t.Fatalf("NewEngine returned error: %v", err)
	}
	request := fsm.NewRequest(&StartRequest{OperationID: "op-1", VMID: "vm-1"}, &StartResponse{})
	runID, err := engine.startStart(ctx, "vm-1", request, fsm.WithDelayedStart(time.Now().Add(10*time.Second)))
	if err != nil {
		engine.Close()
		t.Fatalf("startStart returned error: %v", err)
	}
	if err := db.SetOperationFSMRunVersion("op-1", runID.String()); err != nil {
		engine.Close()
		t.Fatalf("SetOperationFSMRunVersion returned error: %v", err)
	}
	engine.Close()

	op, err := db.GetOperation("op-1")
	if err != nil {
		t.Fatalf("GetOperation returned error: %v", err)
	}
	op.FSMRunVersion = ulid.Make().String()
	if err := db.UpdateOperation(op); err != nil {
		t.Fatalf("UpdateOperation returned error: %v", err)
	}

	resumedEngine, err := NewEngine(filepath.Join(dir, "fsm"), db)
	if err != nil {
		t.Fatalf("NewEngine returned error: %v", err)
	}
	defer resumedEngine.Close()
	if err := recovery.Reconcile(ctx, db, resumedEngine.Active); err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	updatedOp, err := db.GetOperation("op-1")
	if err != nil {
		t.Fatalf("GetOperation returned error: %v", err)
	}
	if updatedOp.Status != model.OperationStatusFailed {
		t.Fatalf("operation = %+v, want failed stale run reconciled before resume", updatedOp)
	}

	vm, err := db.GetVM("vm-1")
	if err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
	if vm.State != model.VMStateCreated || vm.AssignedHostID != "" {
		t.Fatalf("vm = %+v, want created without resumed stale run", vm)
	}
}
