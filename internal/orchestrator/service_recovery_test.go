package orchestrator

import (
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
)

func TestNewServiceWithWorkflowsMarksOrphanedStartReservationsInDoubt(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "orchestrator.db"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	defer db.Close()

	if err := db.CreateVM(model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated, AssignedHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 2048}); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
	if err := db.CreateOperation(model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStart, Status: model.OperationStatusRunning, Phase: "reserve_and_boot"}); err != nil {
		t.Fatalf("CreateOperation returned error: %v", err)
	}

	svc, err := NewServiceWithWorkflows(db, filepath.Join(t.TempDir(), "fsm"))
	if err != nil {
		t.Fatalf("NewServiceWithWorkflows returned error: %v", err)
	}
	defer svc.Close()

	vm, err := svc.GetVM("vm-1")
	if err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
	if vm.State != model.VMStateInDoubt || vm.AssignedHostID != "host-a" || vm.ReservedCPU != 2 || vm.ReservedMemoryMiB != 2048 {
		t.Fatalf("vm = %+v, want reconciled in-doubt start", vm)
	}
}
