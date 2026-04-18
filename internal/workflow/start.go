package workflow

import (
	"context"
	"errors"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/superfly/fsm"
)

type StartRequest struct {
	OperationID string `json:"operation_id"`
	VMID        string `json:"vm_id"`

	SelectedHostID string `json:"selected_host_id"`
	Failure        string `json:"failure"`
	NoFit          bool   `json:"no_fit"`
	BootFailed     bool   `json:"boot_failed"`
}

func (StartRequest) Name() string { return "vm_workflow" }

type StartResponse struct{}

func (e *Engine) registerStart(ctx context.Context) error {
	start, resume, err := fsm.Register[StartRequest, StartResponse](e.fsm, "start").
		Start("scheduling", e.scheduling).
		To("reserve_and_boot", e.reserveAndBoot).
		To("commit_running", e.commitRunning).
		To("cleanup_failed_start", e.cleanupFailedStart).
		End("complete").
		Build(ctx)
	if err != nil {
		return err
	}
	e.startStart = start
	e.startResume = resume
	return nil
}

func (e *Engine) RunStart(ctx context.Context, req StartRequest) error {
	request := fsm.NewRequest(&req, &StartResponse{})
	runID, err := e.startStart(ctx, req.VMID, request)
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
			return errors.New("start failed")
		}
		return errors.New(op.LastError)
	}
	return nil
}

func (e *Engine) scheduling(ctx context.Context, req *fsm.Request[StartRequest, StartResponse]) (*fsm.Response[StartResponse], error) {
	_ = ctx
	reservation, err := e.store.ScheduleAndReserveStart(req.Msg.OperationID)
	if err != nil {
		req.Msg.NoFit = true
		req.Msg.Failure = err.Error()
		op, getErr := e.store.GetOperation(req.Msg.OperationID)
		if getErr != nil {
			return nil, getErr
		}
		op.Status = model.OperationStatusFailed
		op.Phase = "scheduling"
		op.ErrorCode = model.OperationErrorSystem
		op.LastError = req.Msg.Failure
		op.SelectedHostID = ""
		op.UpdatedAt = time.Now().UTC()
		if updateErr := e.store.UpdateOperation(op); updateErr != nil {
			return nil, updateErr
		}
		return fsm.NewResponse(&StartResponse{}), nil
	}
	if !reservation.Placement.Ok {
		req.Msg.NoFit = true
		req.Msg.Failure = reservation.Placement.Reason
		return fsm.NewResponse(&StartResponse{}), nil
	}

	req.Msg.SelectedHostID = reservation.Placement.Host.ID
	return fsm.NewResponse(&StartResponse{}), nil
}

func (e *Engine) reserveAndBoot(ctx context.Context, req *fsm.Request[StartRequest, StartResponse]) (*fsm.Response[StartResponse], error) {
	_ = ctx
	if req.Msg.NoFit {
		return fsm.NewResponse(&StartResponse{}), nil
	}

	vm, _, err := loadVMAndOperation(e.store, req.Msg.VMID, req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	if vm.AssignedHostID != req.Msg.SelectedHostID || !vm.HasActiveReservation() {
		return nil, errors.New("start reservation missing before boot")
	}
	if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusRunning, "booting", "", req.Msg.SelectedHostID); err != nil {
		return nil, err
	}

	if e.bootFunc != nil {
		if err := e.bootFunc(vm); err != nil {
			req.Msg.BootFailed = true
			req.Msg.Failure = err.Error()
			return fsm.NewResponse(&StartResponse{}), nil
		}
	}
	if err := e.prov.EnsureRunning(vm); err != nil {
		return nil, err
	}
	if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusRunning, "booted", "", req.Msg.SelectedHostID); err != nil {
		return nil, err
	}

	return fsm.NewResponse(&StartResponse{}), nil
}

func (e *Engine) commitRunning(ctx context.Context, req *fsm.Request[StartRequest, StartResponse]) (*fsm.Response[StartResponse], error) {
	_ = ctx
	if req.Msg.NoFit || req.Msg.BootFailed {
		return fsm.NewResponse(&StartResponse{}), nil
	}

	vm, _, err := loadVMAndOperation(e.store, req.Msg.VMID, req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	op, err := e.store.GetOperation(req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	vm.State = model.VMStateRunning
	vm.UpdatedAt = time.Now().UTC()
	op.Status = model.OperationStatusSucceeded
	op.Phase = "commit_running"
	op.ErrorCode = ""
	op.LastError = ""
	op.SelectedHostID = req.Msg.SelectedHostID
	op.UpdatedAt = vm.UpdatedAt
	if err := e.store.UpdateVMAndOperation(vm, op); err != nil {
		return nil, err
	}
	return fsm.NewResponse(&StartResponse{}), nil
}

func (e *Engine) cleanupFailedStart(ctx context.Context, req *fsm.Request[StartRequest, StartResponse]) (*fsm.Response[StartResponse], error) {
	_ = ctx
	if !req.Msg.BootFailed {
		return fsm.NewResponse(&StartResponse{}), nil
	}

	vm, _, err := loadVMAndOperation(e.store, req.Msg.VMID, req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	op, err := e.store.GetOperation(req.Msg.OperationID)
	if err != nil {
		return nil, err
	}
	vm.State = model.VMStateFailed
	vm.AssignedHostID = ""
	vm.ReservedCPU = 0
	vm.ReservedMemoryMiB = 0
	vm.UpdatedAt = time.Now().UTC()
	op.Status = model.OperationStatusFailed
	op.Phase = "cleanup_failed_start"
	op.ErrorCode = model.OperationErrorUnknown
	op.LastError = req.Msg.Failure
	op.SelectedHostID = ""
	op.UpdatedAt = vm.UpdatedAt
	if err := e.store.UpdateVMAndOperation(vm, op); err != nil {
		return nil, err
	}
	return fsm.NewResponse(&StartResponse{}), nil
}
