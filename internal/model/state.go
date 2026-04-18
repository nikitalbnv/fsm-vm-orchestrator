package model

import "fmt"

func (vm VM) HasActiveReservation() bool {
	return vm.AssignedHostID != "" && vm.ReservedCPU > 0 && vm.ReservedMemoryMiB > 0
}

func (vm VM) ResourceUsage() Resources {
	if vm.State == VMStateTerminated {
		return Resources{}
	}

	usage := Resources{DiskGiB: vm.DiskGiB}
	if vm.HasActiveReservation() {
		usage.CPU = vm.ReservedCPU
		usage.MemoryMiB = vm.ReservedMemoryMiB
	}

	return usage
}

func ValidateMachineSpec(vm VM) error {
	if vm.ID == "" {
		return fmt.Errorf("vm id is required")
	}
	if vm.CPU <= 0 {
		return fmt.Errorf("vm cpu must be positive")
	}
	if vm.MemoryMiB <= 0 {
		return fmt.Errorf("vm memory_mib must be positive")
	}
	if vm.DiskGiB <= 0 {
		return fmt.Errorf("vm disk_gib must be positive")
	}

	return nil
}

func CanStart(vm VM) error {
	switch vm.State {
	case VMStateCreated, VMStateStopped, VMStateFailed:
		return nil
	default:
		return fmt.Errorf("vm %s cannot start from state %s", vm.ID, vm.State)
	}
}

func CanStop(vm VM) error {
	if vm.State != VMStateRunning {
		return fmt.Errorf("vm %s cannot stop from state %s", vm.ID, vm.State)
	}

	return nil
}

func CanTerminate(vm VM) error {
	switch vm.State {
	case VMStateCreated, VMStateRunning, VMStateStopped, VMStateFailed:
		return nil
	case VMStateInDoubt, VMStateTerminated:
		return fmt.Errorf("vm %s cannot terminate from state %s", vm.ID, vm.State)
	default:
		return fmt.Errorf("vm %s cannot terminate from state %s", vm.ID, vm.State)
	}
}
