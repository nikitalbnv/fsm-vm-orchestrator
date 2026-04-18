package workflow

import (
	"context"
	"errors"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/superfly/fsm"
)

type StopRequest struct {
	OperationID string `json:"operation_id"`
	VMID        string `json:"vm_id"`

	Failure string `json:"failure"`
	Failed  bool   `json:"failed"`
}

func (StopRequest) Name() string { return "vm_workflow" }

type StopResponse struct{}

func (e *Engine) registerStop(ctx context.Context) error {
	start, resume, err := fsm.Register[StopRequest, StopResponse](e.fsm, "stop").
		Start("stopping", e.stopping).
		To("stopped_remote", e.stoppedRemote).
		To("commit_stopped", e.commitStopped).
		End("complete").
		Build(ctx)
	if err != nil {
		return err
	}
	e.stopStart = start
	e.stopResume = resume
	return nil
}

func (e *Engine) RunStop(ctx context.Context, req StopRequest) error {
	request := fsm.NewRequest(&req, &StopResponse{})
	runID, err := e.stopStart(ctx, req.VMID, request)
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
			return errors.New("stop failed")
		}
		return errors.New(op.LastError)
	}
	return nil
}

func (e *Engine) stopping(ctx context.Context, req *fsm.Request[StopRequest, StopResponse]) (*fsm.Response[StopResponse], error) {
	_ = ctx
	vm, _, err := loadVMAndOperation(e.store, req.Msg.VMID, req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusRunning, "stopping", "", vm.AssignedHostID); err != nil {
		return nil, err
	}
	if e.stopFunc != nil {
		if err := e.stopFunc(vm); err != nil {
			req.Msg.Failed = true
			req.Msg.Failure = err.Error()
			if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusFailed, "stopping", req.Msg.Failure, vm.AssignedHostID); err != nil {
				return nil, err
			}
			return fsm.NewResponse(&StopResponse{}), nil
		}
	}
	if err := e.prov.Stop(vm); err != nil {
		return nil, err
	}
	if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusRunning, "stopped_remote", "", vm.AssignedHostID); err != nil {
		return nil, err
	}
	return fsm.NewResponse(&StopResponse{}), nil
}

func (e *Engine) stoppedRemote(ctx context.Context, req *fsm.Request[StopRequest, StopResponse]) (*fsm.Response[StopResponse], error) {
	_ = ctx
	_ = req
	return fsm.NewResponse(&StopResponse{}), nil
}

func (e *Engine) commitStopped(ctx context.Context, req *fsm.Request[StopRequest, StopResponse]) (*fsm.Response[StopResponse], error) {
	_ = ctx
	if req.Msg.Failed {
		return fsm.NewResponse(&StopResponse{}), nil
	}

	vm, _, err := loadVMAndOperation(e.store, req.Msg.VMID, req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	op, err := e.store.GetOperation(req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	vm.State = model.VMStateStopped
	vm.AssignedHostID = ""
	vm.ReservedCPU = 0
	vm.ReservedMemoryMiB = 0
	vm.UpdatedAt = time.Now().UTC()
	op.Status = model.OperationStatusSucceeded
	op.Phase = "commit_stopped"
	op.LastError = ""
	op.SelectedHostID = ""
	op.UpdatedAt = vm.UpdatedAt
	if err := e.store.UpdateVMAndOperation(vm, op); err != nil {
		return nil, err
	}
	return fsm.NewResponse(&StopResponse{}), nil
}
