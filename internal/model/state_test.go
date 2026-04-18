package model

import "testing"

func TestVMUsageCountsDiskWhenStopped(t *testing.T) {
	vm := VM{
		ID:      "vm-1",
		DiskGiB: 20,
		State:   VMStateStopped,
	}

	usage := vm.ResourceUsage()
	if usage.DiskGiB != 20 {
		t.Fatalf("DiskGiB = %d, want 20", usage.DiskGiB)
	}
	if usage.CPU != 0 || usage.MemoryMiB != 0 {
		t.Fatalf("active usage = cpu %d mem %d, want zeros", usage.CPU, usage.MemoryMiB)
	}
}

func TestVMUsageCountsCPUAndMemoryWhenReserved(t *testing.T) {
	vm := VM{
		ID:                "vm-1",
		DiskGiB:           20,
		AssignedHostID:    "host-a",
		ReservedCPU:       2,
		ReservedMemoryMiB: 1024,
		State:             VMStateCreated,
	}

	usage := vm.ResourceUsage()
	if usage.CPU != 2 || usage.MemoryMiB != 1024 || usage.DiskGiB != 20 {
		t.Fatalf("usage = %+v, want cpu=2 mem=1024 disk=20", usage)
	}
}

func TestVMUsageDropsAllResourcesWhenTerminated(t *testing.T) {
	vm := VM{
		ID:                "vm-1",
		DiskGiB:           20,
		AssignedHostID:    "host-a",
		ReservedCPU:       2,
		ReservedMemoryMiB: 1024,
		State:             VMStateTerminated,
	}

	usage := vm.ResourceUsage()
	if usage != (Resources{}) {
		t.Fatalf("usage = %+v, want zeros", usage)
	}
}

func TestValidateMachineSpecRejectsNonPositiveResources(t *testing.T) {
	vm := VM{ID: "vm-1", CPU: 0, MemoryMiB: 1024, DiskGiB: 10}
	if err := ValidateMachineSpec(vm); err == nil {
		t.Fatal("ValidateMachineSpec should reject zero CPU")
	}
}

func TestCanStartAllowsCreatedStoppedAndFailed(t *testing.T) {
	states := []VMState{VMStateCreated, VMStateStopped, VMStateFailed}
	for _, state := range states {
		vm := VM{ID: "vm-1", State: state}
		if err := CanStart(vm); err != nil {
			t.Fatalf("CanStart(%s) returned error: %v", state, err)
		}
	}
}

func TestCanStopRejectsNonRunning(t *testing.T) {
	vm := VM{ID: "vm-1", State: VMStateStopped}
	if err := CanStop(vm); err == nil {
		t.Fatal("CanStop should reject stopped VM")
	}
}

func TestCanTerminateRejectsTerminatedVM(t *testing.T) {
	vm := VM{ID: "vm-1", State: VMStateTerminated}
	if err := CanTerminate(vm); err == nil {
		t.Fatal("CanTerminate should reject terminated VM")
	}
}

func TestHasActiveReservationRequiresHostCPUAndMemory(t *testing.T) {
	vm := VM{AssignedHostID: "host-a", ReservedCPU: 1, ReservedMemoryMiB: 512}
	if !vm.HasActiveReservation() {
		t.Fatal("HasActiveReservation should be true")
	}

	vm.ReservedMemoryMiB = 0
	if vm.HasActiveReservation() {
		t.Fatal("HasActiveReservation should be false without memory reservation")
	}
}
