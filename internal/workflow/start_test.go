package workflow_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/config"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/orchestrator"
)

func TestStartWorkflowPlacesAndRunsVM(t *testing.T) {
	svc := openWorkflowService(t)
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")

	op, err := svc.StartVM("vm-1")
	if err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}
	if op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}

	vm, err := svc.GetVM("vm-1")
	if err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
	if vm.State != model.VMStateRunning || vm.AssignedHostID != "host-a" {
		t.Fatalf("vm = %+v, want running on host-a", vm)
	}
}

func TestStartWorkflowNoFitFailsOperationWithoutChangingVMState(t *testing.T) {
	svc := openWorkflowService(t)
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 2, MemoryMiB: 1024, DiskGiB: 10, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")

	op, err := svc.StartVM("vm-1")
	if err == nil {
		t.Fatal("StartVM should fail when no host fits")
	}
	if op.Status != model.OperationStatusFailed {
		t.Fatalf("operation status = %s, want failed", op.Status)
	}
	if op.ErrorCode != model.OperationErrorNoFit {
		t.Fatalf("operation error code = %s, want %s", op.ErrorCode, model.OperationErrorNoFit)
	}

	vm, getErr := svc.GetVM("vm-1")
	if getErr != nil {
		t.Fatalf("GetVM returned error: %v", getErr)
	}
	if vm.State != model.VMStateCreated {
		t.Fatalf("vm state = %s, want created", vm.State)
	}
}

func TestStartWorkflowDistinguishesSchedulingSystemErrorFromNoFit(t *testing.T) {
	svc := openWorkflowService(t)
	createVMForStart(t, svc, "vm-1")

	op, err := svc.StartVM("vm-1")
	if err == nil {
		t.Fatal("StartVM should fail when scheduler metadata is missing")
	}
	if op.Status != model.OperationStatusFailed {
		t.Fatalf("operation status = %s, want failed", op.Status)
	}
	if op.ErrorCode != model.OperationErrorSystem {
		t.Fatalf("operation error code = %s, want %s", op.ErrorCode, model.OperationErrorSystem)
	}
}

func TestStartWorkflowBootFailureCleansReservationsAndFailsVM(t *testing.T) {
	svc := openWorkflowService(t)
	svc.SetBootFunc(func(vm model.VM) error {
		return errors.New("boot failed")
	})
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")

	op, err := svc.StartVM("vm-1")
	if err == nil {
		t.Fatal("StartVM should return boot failure")
	}
	if op.Status != model.OperationStatusFailed {
		t.Fatalf("operation status = %s, want failed", op.Status)
	}

	vm, getErr := svc.GetVM("vm-1")
	if getErr != nil {
		t.Fatalf("GetVM returned error: %v", getErr)
	}
	if vm.State != model.VMStateFailed || vm.AssignedHostID != "" || vm.ReservedCPU != 0 || vm.ReservedMemoryMiB != 0 {
		t.Fatalf("vm after cleanup = %+v, want failed without reservation", vm)
	}
}

func TestStartWorkflowUsesDeterministicBestFitHost(t *testing.T) {
	svc := openWorkflowService(t)
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{
		{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true},
		{ID: "host-b", CPU: 8, MemoryMiB: 6144, DiskGiB: 100, Schedulable: true},
		{ID: "host-c", CPU: 8, MemoryMiB: 6144, DiskGiB: 90, Schedulable: true},
	}})
	createVMForStart(t, svc, "vm-1")

	op, err := svc.StartVM("vm-1")
	if err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}
	if op.SelectedHostID != "host-c" {
		t.Fatalf("selected host = %s, want host-c", op.SelectedHostID)
	}
}

func TestStartWorkflowReservesCapacityBeforeBootAcrossServices(t *testing.T) {
	dir := t.TempDir()
	db := openWorkflowStore(t, filepath.Join(dir, "orchestrator.db"))
	svcA := openWorkflowServiceOnStore(t, db, filepath.Join(dir, "fsm-a"))
	svcB := openWorkflowServiceOnStore(t, db, filepath.Join(dir, "fsm-b"))
	seedHosts(t, svcA, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 2, MemoryMiB: 4096, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svcA, "vm-1")
	createVMForStart(t, svcA, "vm-2")

	entered := make(chan struct{})
	release := make(chan struct{})
	svcA.SetBootFunc(func(vm model.VM) error {
		close(entered)
		<-release
		return nil
	})

	resultCh := make(chan error, 1)
	go func() {
		_, err := svcA.StartVM("vm-1")
		resultCh <- err
	}()

	<-entered
	second, err := svcB.StartVM("vm-2")
	if err == nil {
		t.Fatalf("second start unexpectedly succeeded: %+v", second)
	}
	if second.Status != model.OperationStatusFailed {
		t.Fatalf("second operation = %+v, want failed no-fit", second)
	}
	close(release)
	if err := <-resultCh; err != nil {
		t.Fatalf("first start returned error: %v", err)
	}
}

func TestStartWorkflowPersistsFSMRunVersion(t *testing.T) {
	svc := openWorkflowService(t)
	seedHosts(t, svc, config.FleetConfig{CPUOvercommitRatio: 1.0, Hosts: []config.HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}})
	createVMForStart(t, svc, "vm-1")

	op, err := svc.StartVM("vm-1")
	if err != nil {
		t.Fatalf("StartVM returned error: %v", err)
	}
	if op.FSMRunVersion == "" {
		t.Fatalf("operation = %+v, want persisted FSM run version", op)
	}
	if op.Status != model.OperationStatusSucceeded {
		t.Fatalf("operation status = %s, want succeeded", op.Status)
	}
	if op.Phase != "commit_running" {
		t.Fatalf("operation phase = %s, want commit_running", op.Phase)
	}
}

func seedHosts(t *testing.T, svc *orchestrator.Service, cfg config.FleetConfig) {
	t.Helper()
	if err := svc.SyncHosts(cfg); err != nil {
		t.Fatalf("SyncHosts returned error: %v", err)
	}
}

func createVMForStart(t *testing.T, svc *orchestrator.Service, id string) {
	t.Helper()
	if _, _, err := svc.CreateVM(orchestrator.CreateVMInput{ID: id, CPU: 2, MemoryMiB: 2048, DiskGiB: 20}); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}
}
