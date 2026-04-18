package recovery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
	"github.com/superfly/fsm"
)

type ActiveLookup func(context.Context, string) (fsm.ActiveSet, error)

func Reconcile(ctx context.Context, db *store.BoltStore, activeLookup ActiveLookup) error {
	activeOps, err := db.ListActiveOperations()
	if err != nil {
		return err
	}

	for _, op := range activeOps {
		active, err := activeLookup(ctx, op.VMID)
		if err != nil {
			return err
		}
		matched, version := matchActiveRun(active, op)
		if matched {
			if op.FSMRunVersion == "" && version != "" {
				op.FSMRunVersion = version
				op.UpdatedAt = time.Now().UTC()
				if err := db.UpdateOperation(op); err != nil {
					return err
				}
			}
			continue
		}
		if err := reconcileOrphanedOperation(db, op); err != nil {
			return err
		}
	}

	return nil
}

func matchActiveRun(active fsm.ActiveSet, op model.Operation) (bool, string) {
	if op.FSMRunVersion != "" {
		for key := range active {
			if key.Action == string(op.Kind) && key.Version.String() == op.FSMRunVersion {
				return true, op.FSMRunVersion
			}
		}
		return false, ""
	}

	var matched string
	for key := range active {
		if key.Action != string(op.Kind) {
			continue
		}
		if matched != "" {
			return false, ""
		}
		matched = key.Version.String()
	}
	return matched != "", matched
}

func reconcileOrphanedOperation(db *store.BoltStore, op model.Operation) error {
	vm, err := db.GetVM(op.VMID)
	if err != nil {
		return err
	}

	switch op.Kind {
	case model.OperationKindStart:
		return reconcileOrphanedStart(db, vm, op)
	case model.OperationKindStop:
		return reconcileOrphanedStop(db, vm, op)
	case model.OperationKindTerminate:
		return reconcileOrphanedTerminate(db, vm, op)
	case model.OperationKindCreate:
		op.LastError = "reconciled orphaned create operation"
	default:
		return fmt.Errorf("unknown operation kind %s", op.Kind)
	}

	op.Status = model.OperationStatusFailed
	op.UpdatedAt = time.Now().UTC()
	if vm.UpdatedAt.IsZero() {
		return db.UpdateOperation(op)
	}
	return db.UpdateVMAndOperation(vm, op)
}

func reconcileOrphanedStop(db *store.BoltStore, vm model.VM, op model.Operation) error {
	now := time.Now().UTC()
	machine, err := db.GetProviderMachine(op.VMID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}

	if err == nil && op.Phase == "stopped_remote" && machine.State == model.ProviderStateStopped {
		vm.State = model.VMStateStopped
		vm.AssignedHostID = ""
		vm.ReservedCPU = 0
		vm.ReservedMemoryMiB = 0
		vm.UpdatedAt = now
		op.Status = model.OperationStatusSucceeded
		op.Phase = "commit_stopped"
		op.LastError = ""
		op.SelectedHostID = ""
		op.UpdatedAt = now
		return db.UpdateVMAndOperation(vm, op)
	}

	op.Status = model.OperationStatusFailed
	op.LastError = "reconciled orphaned stop operation"
	op.UpdatedAt = now
	if op.Phase == "stopped_remote" {
		vm.State = model.VMStateInDoubt
		vm.UpdatedAt = now
		return db.UpdateVMAndOperation(vm, op)
	}
	return db.UpdateOperation(op)
}

func reconcileOrphanedStart(db *store.BoltStore, vm model.VM, op model.Operation) error {
	now := time.Now().UTC()
	machine, err := db.GetProviderMachine(op.VMID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}

	if err == nil && op.Phase == "booted" && machine.State == model.ProviderStateRunning {
		vm.State = model.VMStateRunning
		vm.UpdatedAt = now
		op.Status = model.OperationStatusSucceeded
		op.Phase = "commit_running"
		op.LastError = ""
		op.ErrorCode = ""
		op.UpdatedAt = now
		return db.UpdateVMAndOperation(vm, op)
	}

	if vm.HasActiveReservation() && vm.State != model.VMStateRunning {
		vm.State = model.VMStateInDoubt
		vm.UpdatedAt = now
	}
	op.Status = model.OperationStatusFailed
	op.LastError = "reconciled orphaned start operation"
	op.UpdatedAt = now
	if vm.UpdatedAt.IsZero() {
		return db.UpdateOperation(op)
	}
	return db.UpdateVMAndOperation(vm, op)
}

func reconcileOrphanedTerminate(db *store.BoltStore, vm model.VM, op model.Operation) error {
	now := time.Now().UTC()
	machine, err := db.GetProviderMachine(op.VMID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}

	if err == nil && op.Phase == "delete_confirmed" && machine.State == model.ProviderStateDeleted {
		vm.State = model.VMStateTerminated
		vm.AssignedHostID = ""
		vm.DiskHostID = ""
		vm.ReservedCPU = 0
		vm.ReservedMemoryMiB = 0
		vm.UpdatedAt = now
		op.Status = model.OperationStatusSucceeded
		op.Phase = "commit_terminated"
		op.LastError = ""
		op.SelectedHostID = ""
		op.UpdatedAt = now
		return db.UpdateVMAndOperation(vm, op)
	}

	if vm.State == model.VMStateRunning || vm.State == model.VMStateInDoubt || vm.HasActiveReservation() {
		vm.State = model.VMStateInDoubt
		vm.UpdatedAt = now
	}
	op.Status = model.OperationStatusFailed
	op.LastError = "reconciled orphaned terminate operation"
	op.UpdatedAt = now
	if vm.UpdatedAt.IsZero() {
		return db.UpdateOperation(op)
	}
	return db.UpdateVMAndOperation(vm, op)
}
