package workflow

import (
	"context"
	"errors"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/superfly/fsm"
)

type TerminateRequest struct {
	OperationID string `json:"operation_id"`
	VMID        string `json:"vm_id"`

	Failure string `json:"failure"`
	Failed  bool   `json:"failed"`
}

func (TerminateRequest) Name() string { return "vm_workflow" }

type TerminateResponse struct{}

func (e *Engine) registerTerminate(ctx context.Context) error {
	start, resume, err := fsm.Register[TerminateRequest, TerminateResponse](e.fsm, "terminate").
		Start("cleanup_active", e.cleanupActiveForTerminate).
		To("delete_confirmed", e.deleteConfirmed).
		To("commit_terminated", e.commitTerminated).
		End("complete").
		Build(ctx)
	if err != nil {
		return err
	}
	e.terminateStart = start
	e.terminateResume = resume
	return nil
}

func (e *Engine) RunTerminate(ctx context.Context, req TerminateRequest) error {
	request := fsm.NewRequest(&req, &TerminateResponse{})
	runID, err := e.terminateStart(ctx, req.VMID, request)
	if err != nil {
		return err
	}
	if err := e.store.SetOperationFSMRunVersion(req.OperationID, runID.String()); err != nil {
		return err
	}
	if err := e.fsm.WaitByID(ctx, req.VMID); err != nil {
		return err
	}
	op, err := e.store.GetOperation(req.OperationID)
	if err != nil {
		return err
	}
	if op.Status == model.OperationStatusFailed {
		if op.LastError == "" {
			return errors.New("terminate failed")
		}
		return errors.New(op.LastError)
	}
	return nil
}

func (e *Engine) cleanupActiveForTerminate(ctx context.Context, req *fsm.Request[TerminateRequest, TerminateResponse]) (*fsm.Response[TerminateResponse], error) {
	_ = ctx
	vm, _, err := loadVMAndOperation(e.store, req.Msg.VMID, req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusRunning, "cleanup_active", "", vm.AssignedHostID); err != nil {
		return nil, err
	}

	if vm.State == model.VMStateRunning && e.stopFunc != nil {
		if err := e.stopFunc(vm); err != nil {
			req.Msg.Failed = true
			req.Msg.Failure = err.Error()
			if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusFailed, "cleanup_active", req.Msg.Failure, vm.AssignedHostID); err != nil {
				return nil, err
			}
			return fsm.NewResponse(&TerminateResponse{}), nil
		}
	}
	if vm.State == model.VMStateRunning {
		if err := e.prov.Stop(vm); err != nil {
			return nil, err
		}
		if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusRunning, "stop_confirmed", "", vm.AssignedHostID); err != nil {
			return nil, err
		}
	}
	if e.deleteFunc != nil {
		if err := e.deleteFunc(vm); err != nil {
			req.Msg.Failed = true
			req.Msg.Failure = err.Error()
			if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusFailed, "cleanup_active", req.Msg.Failure, vm.AssignedHostID); err != nil {
				return nil, err
			}
			return fsm.NewResponse(&TerminateResponse{}), nil
		}
	}
	if err := e.prov.Delete(vm); err != nil {
		return nil, err
	}
	if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusRunning, "delete_confirmed", "", vm.AssignedHostID); err != nil {
		return nil, err
	}

	return fsm.NewResponse(&TerminateResponse{}), nil
}

func (e *Engine) deleteConfirmed(ctx context.Context, req *fsm.Request[TerminateRequest, TerminateResponse]) (*fsm.Response[TerminateResponse], error) {
	_ = ctx
	_ = req
	return fsm.NewResponse(&TerminateResponse{}), nil
}

func (e *Engine) commitTerminated(ctx context.Context, req *fsm.Request[TerminateRequest, TerminateResponse]) (*fsm.Response[TerminateResponse], error) {
	_ = ctx
	if req.Msg.Failed {
		return fsm.NewResponse(&TerminateResponse{}), nil
	}

	vm, _, err := loadVMAndOperation(e.store, req.Msg.VMID, req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	op, err := e.store.GetOperation(req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	vm.State = model.VMStateTerminated
	vm.AssignedHostID = ""
	vm.DiskHostID = ""
	vm.ReservedCPU = 0
	vm.ReservedMemoryMiB = 0
	vm.UpdatedAt = time.Now().UTC()
	op.Status = model.OperationStatusSucceeded
	op.Phase = "commit_terminated"
	op.LastError = ""
	op.SelectedHostID = ""
	op.UpdatedAt = vm.UpdatedAt
	if err := e.store.UpdateVMAndOperation(vm, op); err != nil {
		return nil, err
	}
	return fsm.NewResponse(&TerminateResponse{}), nil
}
