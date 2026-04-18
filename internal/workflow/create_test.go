package workflow_test

import (
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/orchestrator"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
)

func TestCreateWorkflowPersistsCreatedVMAndSucceedsOperation(t *testing.T) {
	svc := openWorkflowService(t)

	vm, op, err := svc.CreateVM(orchestrator.CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20})
	if err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
	if vm.State != "created" {
		t.Fatalf("vm state = %s, want created", vm.State)
	}
	if op.Status != "succeeded" {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}

	loadedOp, err := svc.ListOperations()
	if err != nil {
		t.Fatalf("ListOperations returned error: %v", err)
	}
	if len(loadedOp) != 1 || loadedOp[0].Status != "succeeded" {
		t.Fatalf("stored operations = %+v, want one succeeded create op", loadedOp)
	}
}

func TestCreateWorkflowRejectsDuplicateVM(t *testing.T) {
	svc := openWorkflowService(t)
	if _, _, err := svc.CreateVM(orchestrator.CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20}); err != nil {
		t.Fatalf("initial CreateVM returned error: %v", err)
	}

	_, _, err := svc.CreateVM(orchestrator.CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20})
	if err == nil {
		t.Fatal("CreateVM should reject duplicate IDs")
	}
}

func TestCreateWorkflowLeavesNoActiveOperation(t *testing.T) {
	svc := openWorkflowService(t)
	if _, _, err := svc.CreateVM(orchestrator.CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20}); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}

	active, err := svc.ListActiveOperations()
	if err != nil {
		t.Fatalf("ListActiveOperations returned error: %v", err)
	}
	if len(active) != 0 {
		t.Fatalf("active operations = %+v, want none", active)
	}
}

func openWorkflowService(t *testing.T) *orchestrator.Service {
	t.Helper()
	db := openWorkflowStore(t, filepath.Join(t.TempDir(), "orchestrator.db"))
	return openWorkflowServiceOnStore(t, db, filepath.Join(t.TempDir(), "fsm"))
}

func openWorkflowStore(t *testing.T, path string) *store.BoltStore {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func openWorkflowServiceOnStore(t *testing.T, db *store.BoltStore, fsmDir string) *orchestrator.Service {
	t.Helper()
	svc, err := orchestrator.NewServiceWithWorkflows(db, fsmDir)
	if err != nil {
		t.Fatalf("NewServiceWithWorkflows returned error: %v", err)
	}
	t.Cleanup(func() { svc.Close() })
	return svc
}
