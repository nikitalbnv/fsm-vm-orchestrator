package orchestrator

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
)

func TestCreateVMCreatesVMAndOperation(t *testing.T) {
	svc := openService(t)

	vm, op, err := svc.CreateVM(CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20})
	if err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
	if vm.State != model.VMStateCreated {
		t.Fatalf("vm state = %s, want created", vm.State)
	}
	if op.Kind != model.OperationKindCreate || op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation = %+v, want succeeded create op", op)
	}
}

func TestCreateVMRejectsDuplicateVM(t *testing.T) {
	svc := openService(t)
	if _, _, err := svc.CreateVM(CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20}); err != nil {
		t.Fatalf("initial CreateVM returned error: %v", err)
	}

	_, _, err := svc.CreateVM(CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20})
	if err == nil {
		t.Fatal("CreateVM should reject duplicate IDs")
	}
}

func TestStartVMIsIdempotentForSameKindActiveOperation(t *testing.T) {
	svc := openService(t)
	seedVM(t, svc.store, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateStopped})

	first, err := svc.StartVM("vm-1")
	if err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}
	second, err := svc.StartVM("vm-1")
	if err != nil {
		t.Fatalf("second StartVM returned error: %v", err)
	}

	if first.ID != second.ID {
		t.Fatalf("idempotent StartVM should return same op, got %s and %s", first.ID, second.ID)
	}
}

func TestStartVMReusesSameOperationUnderConcurrentRetry(t *testing.T) {
	svc := openService(t)
	seedVM(t, svc.store, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateStopped})

	const callers = 8
	start := make(chan struct{})
	results := make(chan model.Operation, callers)
	errs := make(chan error, callers)

	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			op, err := svc.StartVM("vm-1")
			results <- op
			errs <- err
		}()
	}

	close(start)
	wg.Wait()
	close(results)
	close(errs)

	var firstID string
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent StartVM returned error: %v", err)
		}
	}
	for op := range results {
		if firstID == "" {
			firstID = op.ID
			continue
		}
		if op.ID != firstID {
			t.Fatalf("operation IDs = %s and %s, want one reused op", firstID, op.ID)
		}
	}
}

func TestStartVMFailureDoesNotLeaveStuckActiveOperation(t *testing.T) {
	svc := openWorkflowBackedService(t)
	seedVM(t, svc.store, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateStopped})

	first, err := svc.StartVM("vm-1")
	if err == nil {
		t.Fatal("StartVM should fail without host configuration")
	}
	if first.Status != model.OperationStatusFailed {
		t.Fatalf("first operation = %+v, want failed", first)
	}

	active, err := svc.ListActiveOperations()
	if err != nil {
		t.Fatalf("ListActiveOperations returned error: %v", err)
	}
	if len(active) != 0 {
		t.Fatalf("active operations = %+v, want none", active)
	}

	second, err := svc.StartVM("vm-1")
	if err == nil {
		t.Fatal("second StartVM should still fail without host configuration")
	}
	if second.ID == first.ID {
		t.Fatalf("second operation reused stuck operation %s", second.ID)
	}
}

func TestStartVMRejectsConflictingActiveOperation(t *testing.T) {
	svc := openService(t)
	seedVM(t, svc.store, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateStopped})
	seedOperation(t, svc.store, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStop, Status: model.OperationStatusRunning})

	_, err := svc.StartVM("vm-1")
	if !errors.Is(err, ErrConflictingOperation) {
		t.Fatalf("StartVM error = %v, want %v", err, ErrConflictingOperation)
	}
}

func TestStopVMRequiresRunningState(t *testing.T) {
	svc := openService(t)
	seedVM(t, svc.store, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateStopped})

	_, err := svc.StopVM("vm-1")
	if err == nil {
		t.Fatal("StopVM should reject non-running VM")
	}
}

func TestTerminateVMAllowsActiveVM(t *testing.T) {
	svc := openService(t)
	seedVM(t, svc.store, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateRunning, AssignedHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048})

	op, err := svc.TerminateVM("vm-1")
	if err != nil {
		t.Fatalf("TerminateVM returned error: %v", err)
	}
	if op.Kind != model.OperationKindTerminate {
		t.Fatalf("operation kind = %s, want terminate", op.Kind)
	}
}

func TestTerminateVMRejectsAlreadyTerminatedVM(t *testing.T) {
	svc := openService(t)
	seedVM(t, svc.store, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateTerminated})

	_, err := svc.TerminateVM("vm-1")
	if err == nil {
		t.Fatal("TerminateVM should reject already terminated VM")
	}
}

func TestListAPIsReturnPersistedRows(t *testing.T) {
	svc := openService(t)
	seedVM(t, svc.store, model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated})
	seedOperation(t, svc.store, model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindCreate, Status: model.OperationStatusSucceeded})

	vms, err := svc.ListVMs()
	if err != nil {
		t.Fatalf("ListVMs returned error: %v", err)
	}
	if len(vms) != 1 || vms[0].ID != "vm-1" {
		t.Fatalf("vms = %+v, want persisted vm", vms)
	}

	ops, err := svc.ListOperations()
	if err != nil {
		t.Fatalf("ListOperations returned error: %v", err)
	}
	if len(ops) != 1 || ops[0].ID != "op-1" {
		t.Fatalf("ops = %+v, want persisted op", ops)
	}
}

func openService(t *testing.T) *Service {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "orchestrator.db"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewService(db)
}

func openWorkflowBackedService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "orchestrator.db"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewServiceWithWorkflows(db, filepath.Join(dir, "fsm"))
	if err != nil {
		t.Fatalf("NewServiceWithWorkflows returned error: %v", err)
	}
	t.Cleanup(func() { svc.Close() })
	return svc
}

func seedVM(t *testing.T, db *store.BoltStore, vm model.VM) {
	t.Helper()
	if err := db.CreateVM(vm); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
}

func seedOperation(t *testing.T, db *store.BoltStore, op model.Operation) {
	t.Helper()
	if err := db.CreateOperation(op); err != nil {
		t.Fatalf("CreateOperation returned error: %v", err)
	}
}
