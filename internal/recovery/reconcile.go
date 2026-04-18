package recovery

import (
	"context"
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
		if vm.HasActiveReservation() && vm.State != model.VMStateRunning {
			vm.State = model.VMStateInDoubt
			vm.UpdatedAt = time.Now().UTC()
		}
		op.LastError = "reconciled orphaned start operation"
	case model.OperationKindStop:
		if vm.State == model.VMStateRunning || vm.State == model.VMStateInDoubt {
			vm.State = model.VMStateInDoubt
			vm.UpdatedAt = time.Now().UTC()
		}
		op.LastError = "reconciled orphaned stop operation"
	case model.OperationKindTerminate:
		if vm.State == model.VMStateRunning || vm.State == model.VMStateInDoubt || vm.HasActiveReservation() {
			vm.State = model.VMStateInDoubt
			vm.UpdatedAt = time.Now().UTC()
		}
		op.LastError = "reconciled orphaned terminate operation"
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
