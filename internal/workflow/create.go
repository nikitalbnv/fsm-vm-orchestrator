package workflow

import (
	"context"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/superfly/fsm"
)

func (e *Engine) registerCreate(ctx context.Context) error {
	start, resume, err := fsm.Register[CreateRequest, CreateResponse](e.fsm, "create").
		Start("persist_created", e.persistCreated).
		End("complete").
		Build(ctx)
	if err != nil {
		return err
	}
	e.createStart = start
	e.createResume = resume
	return nil
}

func (e *Engine) persistCreated(ctx context.Context, req *fsm.Request[CreateRequest, CreateResponse]) (*fsm.Response[CreateResponse], error) {
	_ = ctx
	if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusRunning, "persist_created", "", ""); err != nil {
		return nil, err
	}

	if err := e.store.UpdateVM(req.Msg.VM); err != nil {
		return nil, err
	}
	if err := updateOperationPhase(e.store, req.Msg.OperationID, model.OperationStatusSucceeded, "complete", "", ""); err != nil {
		return nil, err
	}
	return fsm.NewResponse(&CreateResponse{}), nil
}
