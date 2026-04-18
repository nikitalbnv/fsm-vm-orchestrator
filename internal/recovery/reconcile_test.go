package recovery

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
	"github.com/oklog/ulid/v2"
	"github.com/superfly/fsm"
)

func TestReconcileMarksReservedStartInDoubtWithoutActiveFSM(t *testing.T) {
	db := openRecoveryStore(t)
	seedRecoveryVM(t, db, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated, AssignedHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})
	seedRecoveryOp(t, db, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStart, Status: model.OperationStatusRunning, Phase: "reserve_and_boot"})

	err := Reconcile(context.Background(), db, func(context.Context, string) (fsm.ActiveSet, error) {
		return fsm.ActiveSet{}, nil
	})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	vm, _ := db.GetVM("vm-1")
	if vm.State != model.VMStateInDoubt || vm.AssignedHostID != "host-a" || vm.ReservedCPU != 2 || vm.ReservedMemoryMiB != 2048 {
		t.Fatalf("vm = %+v, want in-doubt start with reservation preserved", vm)
	}
	op, _ := db.GetOperation("op-1")
	if op.Status != model.OperationStatusFailed {
		t.Fatalf("operation status = %s, want failed", op.Status)
	}
}

func TestReconcileCommitsRunningVMWhenProviderAlreadyRunning(t *testing.T) {
	db := openRecoveryStore(t)
	seedRecoveryVM(t, db, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated, AssignedHostID: "host-a", DiskHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})
	seedRecoveryOp(t, db, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStart, Status: model.OperationStatusRunning, Phase: "booted"})
	seedRecoveryProviderMachine(t, db, model.ProviderMachine{VMID: "vm-1", HostID: "host-a", State: model.ProviderStateRunning})

	err := Reconcile(context.Background(), db, func(context.Context, string) (fsm.ActiveSet, error) {
		return fsm.ActiveSet{}, nil
	})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	vm, _ := db.GetVM("vm-1")
	if vm.State != model.VMStateRunning || vm.AssignedHostID != "host-a" {
		t.Fatalf("vm = %+v, want running with reservation preserved", vm)
	}
	op, _ := db.GetOperation("op-1")
	if op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}
}

func TestReconcileLeavesActiveFSMOperationUntouched(t *testing.T) {
	db := openRecoveryStore(t)
	seedRecoveryVM(t, db, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateRunning, AssignedHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})
	seedRecoveryOp(t, db, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStop, Status: model.OperationStatusRunning, Phase: "stopping", FSMRunVersion: "01ARZ3NDEKTSV4RRFFQ69G5FAV"})

	err := Reconcile(context.Background(), db, func(context.Context, string) (fsm.ActiveSet, error) {
		return fsm.ActiveSet{{Action: "stop", Version: mustULID(t, "01ARZ3NDEKTSV4RRFFQ69G5FAV")}: 0}, nil
	})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	op, _ := db.GetOperation("op-1")
	if op.Status != model.OperationStatusRunning {
		t.Fatalf("operation status = %s, want running", op.Status)
	}
}

func TestReconcileRequiresMatchingFSMRunVersion(t *testing.T) {
	db := openRecoveryStore(t)
	seedRecoveryVM(t, db, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated, AssignedHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})
	seedRecoveryOp(t, db, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStart, Status: model.OperationStatusRunning, Phase: "reserve_and_boot", FSMRunVersion: "01REALRUN"})

	err := Reconcile(context.Background(), db, func(context.Context, string) (fsm.ActiveSet, error) {
		return fsm.ActiveSet{{Action: "start", Version: mustULID(t, "01ARZ3NDEKTSV4RRFFQ69G5FAV")}: 0}, nil
	})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	vm, _ := db.GetVM("vm-1")
	if vm.State != model.VMStateInDoubt || vm.AssignedHostID != "host-a" || vm.ReservedCPU != 2 || vm.ReservedMemoryMiB != 2048 {
		t.Fatalf("vm = %+v, want orphaned start marked in_doubt because run version mismatched", vm)
	}
	op, _ := db.GetOperation("op-1")
	if op.Status != model.OperationStatusFailed {
		t.Fatalf("operation status = %s, want failed", op.Status)
	}
}

func TestReconcileMarksOrphanedStopInDoubt(t *testing.T) {
	db := openRecoveryStore(t)
	seedRecoveryVM(t, db, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateRunning, AssignedHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})
	seedRecoveryOp(t, db, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStop, Status: model.OperationStatusRunning, Phase: "stopped_remote"})

	err := Reconcile(context.Background(), db, func(context.Context, string) (fsm.ActiveSet, error) {
		return fsm.ActiveSet{}, nil
	})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	vm, _ := db.GetVM("vm-1")
	if vm.State != model.VMStateInDoubt || vm.AssignedHostID != "host-a" {
		t.Fatalf("vm = %+v, want in_doubt with assignment preserved", vm)
	}
	op, _ := db.GetOperation("op-1")
	if op.Status != model.OperationStatusFailed {
		t.Fatalf("operation status = %s, want failed", op.Status)
	}
}

func TestReconcileLeavesRunningVMWhenStopNeverReachedProvider(t *testing.T) {
	db := openRecoveryStore(t)
	seedRecoveryVM(t, db, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateRunning, AssignedHostID: "host-a", DiskHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})
	seedRecoveryOp(t, db, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStop, Status: model.OperationStatusRunning, Phase: "stopping"})

	err := Reconcile(context.Background(), db, func(context.Context, string) (fsm.ActiveSet, error) {
		return fsm.ActiveSet{}, nil
	})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	vm, _ := db.GetVM("vm-1")
	if vm.State != model.VMStateRunning || vm.AssignedHostID != "host-a" {
		t.Fatalf("vm = %+v, want still running because no provider-side stop persisted", vm)
	}
	op, _ := db.GetOperation("op-1")
	if op.Status != model.OperationStatusFailed {
		t.Fatalf("operation status = %s, want failed", op.Status)
	}
}

func TestReconcileCommitsStoppedVMWhenProviderAlreadyStopped(t *testing.T) {
	db := openRecoveryStore(t)
	seedRecoveryVM(t, db, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateRunning, AssignedHostID: "host-a", DiskHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})
	seedRecoveryOp(t, db, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStop, Status: model.OperationStatusRunning, Phase: "stopped_remote"})
	seedRecoveryProviderMachine(t, db, model.ProviderMachine{VMID: "vm-1", HostID: "host-a", State: model.ProviderStateStopped})

	err := Reconcile(context.Background(), db, func(context.Context, string) (fsm.ActiveSet, error) {
		return fsm.ActiveSet{}, nil
	})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	vm, _ := db.GetVM("vm-1")
	if vm.State != model.VMStateStopped || vm.AssignedHostID != "" || vm.ReservedCPU != 0 || vm.ReservedMemoryMiB != 0 {
		t.Fatalf("vm = %+v, want stopped with reservation cleared", vm)
	}
	op, _ := db.GetOperation("op-1")
	if op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}
}

func TestReconcileCommitsTerminatedVMWhenProviderAlreadyDeleted(t *testing.T) {
	db := openRecoveryStore(t)
	seedRecoveryVM(t, db, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateRunning, AssignedHostID: "host-a", DiskHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})
	seedRecoveryOp(t, db, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindTerminate, Status: model.OperationStatusRunning, Phase: "delete_confirmed"})
	seedRecoveryProviderMachine(t, db, model.ProviderMachine{VMID: "vm-1", HostID: "host-a", State: model.ProviderStateDeleted})

	err := Reconcile(context.Background(), db, func(context.Context, string) (fsm.ActiveSet, error) {
		return fsm.ActiveSet{}, nil
	})
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}

	vm, _ := db.GetVM("vm-1")
	if vm.State != model.VMStateTerminated || vm.AssignedHostID != "" || vm.DiskHostID != "" || vm.ReservedCPU != 0 || vm.ReservedMemoryMiB != 0 {
		t.Fatalf("vm = %+v, want terminated with all reservations cleared", vm)
	}
	op, _ := db.GetOperation("op-1")
	if op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}
}

func openRecoveryStore(t *testing.T) *store.BoltStore {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "orchestrator.db"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func seedRecoveryVM(t *testing.T, db *store.BoltStore, vm model.VM) {
	t.Helper()
	if err := db.CreateVM(vm); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
}

func seedRecoveryOp(t *testing.T, db *store.BoltStore, op model.Operation) {
	t.Helper()
	if err := db.CreateOperation(op); err != nil {
		t.Fatalf("CreateOperation returned error: %v", err)
	}
}

func seedRecoveryProviderMachine(t *testing.T, db *store.BoltStore, machine model.ProviderMachine) {
	t.Helper()
	if err := db.UpsertProviderMachine(machine); err != nil {
		t.Fatalf("UpsertProviderMachine returned error: %v", err)
	}
}

func mustULID(t *testing.T, raw string) ulid.ULID {
	t.Helper()
	id, err := ulid.Parse(raw)
	if err != nil {
		t.Fatalf("ulid.Parse returned error: %v", err)
	}
	return id
}
