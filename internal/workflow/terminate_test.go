package workflow_test

import (
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/config"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/orchestrator"
)

func TestTerminateWorkflowCleansActiveVM(t *testing.T) {
	svc := openWorkflowService(t)
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")
	if _, err := svc.StartVM("vm-1"); err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}

	op, err := svc.TerminateVM("vm-1")
	if err != nil {
		t.Fatalf("TerminateVM returned error: %v", err)
	}
	if op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}

	vm, err := svc.GetVM("vm-1")
	if err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
	if vm.State != model.VMStateTerminated || vm.AssignedHostID != "" || vm.ReservedCPU != 0 || vm.ReservedMemoryMiB != 0 {
		t.Fatalf("vm = %+v, want terminated with no reservation", vm)
	}
}

func TestTerminateWorkflowHandlesInactiveVM(t *testing.T) {
	svc := openWorkflowService(t)
	if _, _, err := svc.CreateVM(orchestrator.CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20}); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}

	op, err := svc.TerminateVM("vm-1")
	if err != nil {
		t.Fatalf("TerminateVM returned error: %v", err)
	}
	if op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}
}

func TestTerminateWorkflowRejectsAlreadyTerminatedVM(t *testing.T) {
	svc := openWorkflowService(t)
	if _, _, err := svc.CreateVM(orchestrator.CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20}); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
	if _, err := svc.TerminateVM("vm-1"); err != nil {
		t.Fatalf("initial TerminateVM returned error: %v", err)
	}

	if _, err := svc.TerminateVM("vm-1"); err == nil {
		t.Fatal("second TerminateVM should reject already terminated VM")
	}
}

func TestTerminateWorkflowRejectsInDoubtVM(t *testing.T) {
	dir := t.TempDir()
	db := openWorkflowStore(t, filepath.Join(dir, "orchestrator.db"))
	svc := openWorkflowServiceOnStore(t, db, filepath.Join(dir, "fsm"))
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	if _, _, err := svc.CreateVM(orchestrator.CreateVMInput{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20}); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
	vm, err := svc.GetVM("vm-1")
	if err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
	vm.State = model.VMStateInDoubt
	vm.AssignedHostID = "host-a"
	vm.DiskHostID = "host-a"
	vm.ReservedCPU = 2
	vm.ReservedMemoryMiB = 2048
	if err := db.UpdateVM(vm); err != nil {
		t.Fatalf("UpdateVM returned error: %v", err)
	}

	if _, err := svc.TerminateVM("vm-1"); err == nil {
		t.Fatal("TerminateVM should reject in_doubt VM")
	}
}
