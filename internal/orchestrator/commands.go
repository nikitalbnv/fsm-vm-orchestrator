package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/workflow"
)

func (s *Service) CreateVM(input CreateVMInput) (model.VM, model.Operation, error) {
	now := time.Now().UTC()
	vm := model.VM{
		ID:        input.ID,
		CPU:       input.CPU,
		MemoryMiB: input.MemoryMiB,
		DiskGiB:   input.DiskGiB,
		State:     model.VMStateCreated,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := model.ValidateMachineSpec(vm); err != nil {
		return model.VM{}, model.Operation{}, err
	}

	op := newOperation(vm.ID, model.OperationKindCreate)
	op.Status = model.OperationStatusSucceeded
	op.Phase = "complete"
	op.UpdatedAt = now
	err := s.store.WithTx(func(tx store.Tx) error {
		if err := tx.CreateVM(vm); err != nil {
			return err
		}
		return tx.CreateOperation(op)
	})
	if err != nil {
		return model.VM{}, model.Operation{}, err
	}
	return vm, op, err
}

func (s *Service) StartVM(vmID string) (model.Operation, error) {
	vm, err := s.store.GetVM(vmID)
	if err != nil {
		return model.Operation{}, err
	}
	if err := model.CanStart(vm); err != nil {
		return model.Operation{}, err
	}
	op, reused, err := s.ensureOperation(vmID, model.OperationKindStart)
	if err != nil {
		return model.Operation{}, err
	}
	if reused {
		return op, nil
	}
	if s.wf != nil {
		if err := s.wf.RunStart(context.Background(), workflow.StartRequest{OperationID: op.ID, VMID: vmID}); err != nil {
			loaded, loadErr := s.store.GetOperation(op.ID)
			if loadErr == nil {
				op = loaded
			}
			return op, err
		}
		loaded, loadErr := s.store.GetOperation(op.ID)
		if loadErr == nil {
			op = loaded
		}
	}
	return op, nil
}

func (s *Service) StopVM(vmID string) (model.Operation, error) {
	vm, err := s.store.GetVM(vmID)
	if err != nil {
		return model.Operation{}, err
	}
	if err := model.CanStop(vm); err != nil {
		return model.Operation{}, err
	}
	op, reused, err := s.ensureOperation(vmID, model.OperationKindStop)
	if err != nil {
		return model.Operation{}, err
	}
	if reused {
		return op, nil
	}
	if s.wf != nil {
		if err := s.wf.RunStop(context.Background(), workflow.StopRequest{OperationID: op.ID, VMID: vmID}); err != nil {
			loaded, loadErr := s.store.GetOperation(op.ID)
			if loadErr == nil {
				op = loaded
			}
			return op, err
		}
		loaded, loadErr := s.store.GetOperation(op.ID)
		if loadErr == nil {
			op = loaded
		}
	}
	return op, nil
}

func (s *Service) TerminateVM(vmID string) (model.Operation, error) {
	vm, err := s.store.GetVM(vmID)
	if err != nil {
		return model.Operation{}, err
	}
	if err := model.CanTerminate(vm); err != nil {
		return model.Operation{}, err
	}
	op, reused, err := s.ensureOperation(vmID, model.OperationKindTerminate)
	if err != nil {
		return model.Operation{}, err
	}
	if reused {
		return op, nil
	}
	if s.wf != nil {
		if err := s.wf.RunTerminate(context.Background(), workflow.TerminateRequest{OperationID: op.ID, VMID: vmID}); err != nil {
			loaded, loadErr := s.store.GetOperation(op.ID)
			if loadErr == nil {
				op = loaded
			}
			return op, err
		}
		loaded, loadErr := s.store.GetOperation(op.ID)
		if loadErr == nil {
			op = loaded
		}
	}
	return op, nil
}

func (s *Service) ensureOperation(vmID string, kind model.OperationKind) (model.Operation, bool, error) {
	result, err := s.store.CreateOrReuseActiveOperation(newOperation(vmID, kind))
	if err != nil {
		if errors.Is(err, store.ErrActiveOperation) {
			active, activeErr := s.findActiveOperation(vmID)
			if activeErr != nil {
				return model.Operation{}, false, activeErr
			}
			if active != nil {
				return model.Operation{}, false, fmt.Errorf("%w: vm %s has active %s", ErrConflictingOperation, vmID, active.Kind)
			}
		}
		return model.Operation{}, false, err
	}
	return result.Operation, result.Reused, nil
}

func (s *Service) findActiveOperation(vmID string) (*model.Operation, error) {
	active, err := s.store.ListActiveOperations()
	if err != nil {
		return nil, err
	}
	for _, op := range active {
		if op.VMID == vmID {
			copy := op
			return &copy, nil
		}
	}
	return nil, nil
}

func newOperation(vmID string, kind model.OperationKind) model.Operation {
	now := time.Now().UTC()
	return model.Operation{
		ID:        makeOperationID(kind, vmID),
		VMID:      vmID,
		Kind:      kind,
		Status:    model.OperationStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func isConflict(err error) bool {
	return errors.Is(err, store.ErrActiveOperation)
}
