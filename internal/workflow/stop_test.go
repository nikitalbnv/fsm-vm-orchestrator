package workflow_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/config"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
)

func TestStopWorkflowClearsAssignmentAndReservations(t *testing.T) {
	svc := openWorkflowService(t)
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")
	if _, err := svc.StartVM("vm-1"); err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}

	op, err := svc.StopVM("vm-1")
	if err != nil {
		t.Fatalf("StopVM returned error: %v", err)
	}
	if op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}

	vm, getErr := svc.GetVM("vm-1")
	if getErr != nil {
		t.Fatalf("GetVM returned error: %v", getErr)
	}
	if vm.State != model.VMStateStopped || vm.AssignedHostID != "" || vm.ReservedCPU != 0 || vm.ReservedMemoryMiB != 0 {
		t.Fatalf("vm = %+v, want stopped without reservation", vm)
	}
}

func TestStopWorkflowPersistsProviderStoppedCheckpoint(t *testing.T) {
	dir := t.TempDir()
	db := openWorkflowStore(t, filepath.Join(dir, "orchestrator.db"))
	svc := openWorkflowServiceOnStore(t, db, filepath.Join(dir, "fsm"))
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")
	if _, err := svc.StartVM("vm-1"); err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}

	if _, err := svc.StopVM("vm-1"); err != nil {
		t.Fatalf("StopVM returned error: %v", err)
	}

	machine, err := db.GetProviderMachine("vm-1")
	if err != nil {
		t.Fatalf("GetProviderMachine returned error: %v", err)
	}
	if machine.State != model.ProviderStateStopped {
		t.Fatalf("provider machine = %+v, want stopped", machine)
	}
}

func TestStopWorkflowIsIdempotentWhileActive(t *testing.T) {
	svc := openWorkflowService(t)
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")
	if _, err := svc.StartVM("vm-1"); err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	svc.SetStopFunc(func(vm model.VM) error {
		close(entered)
		<-release
		return nil
	})

	resultCh := make(chan model.Operation, 1)
	errCh := make(chan error, 1)
	go func() {
		op, err := svc.StopVM("vm-1")
		resultCh <- op
		errCh <- err
	}()

	<-entered
	second, err := svc.StopVM("vm-1")
	if err != nil {
		t.Fatalf("second StopVM returned error: %v", err)
	}
	close(release)

	first := <-resultCh
	firstErr := <-errCh
	if firstErr != nil {
		t.Fatalf("first StopVM returned error: %v", firstErr)
	}
	if first.ID != second.ID {
		t.Fatalf("stop IDs = %s and %s, want same active op", first.ID, second.ID)
	}
}

func TestStopWorkflowFailureLeavesVMRunning(t *testing.T) {
	svc := openWorkflowService(t)
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")
	if _, err := svc.StartVM("vm-1"); err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}

	svc.SetStopFunc(func(vm model.VM) error {
		return errors.New("shutdown failed")
	})
	op, err := svc.StopVM("vm-1")
	if err == nil {
		t.Fatal("StopVM should return shutdown failure")
	}
	if op.Status != model.OperationStatusFailed {
		t.Fatalf("operation status = %s, want failed", op.Status)
	}

	vm, getErr := svc.GetVM("vm-1")
	if getErr != nil {
		t.Fatalf("GetVM returned error: %v", getErr)
	}
	if vm.State != model.VMStateRunning || vm.AssignedHostID != "host-a" {
		t.Fatalf("vm after stop failure = %+v, want still running", vm)
	}
}
