package workflow

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/provider"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
	"github.com/sirupsen/logrus"
	"github.com/superfly/fsm"
)

type Engine struct {
	store *store.BoltStore
	fsm   *fsm.Manager
	prov  *provider.DurableProvider

	createStart     fsm.Start[CreateRequest, CreateResponse]
	startStart      fsm.Start[StartRequest, StartResponse]
	stopStart       fsm.Start[StopRequest, StopResponse]
	terminateStart  fsm.Start[TerminateRequest, TerminateResponse]
	createResume    fsm.Resume
	startResume     fsm.Resume
	stopResume      fsm.Resume
	terminateResume fsm.Resume

	bootFunc   func(model.VM) error
	stopFunc   func(model.VM) error
	deleteFunc func(model.VM) error
}

type CreateRequest struct {
	OperationID string   `json:"operation_id"`
	VM          model.VM `json:"vm"`
}

func (CreateRequest) Name() string { return "vm_workflow" }

type CreateResponse struct{}

func NewEngine(dataDir string, db *store.BoltStore) (*Engine, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create workflow dir: %w", err)
	}
	manager, err := fsm.New(fsm.Config{
		Logger: logrus.New(),
		DBPath: dataDir,
	})
	if err != nil {
		return nil, fmt.Errorf("create fsm manager: %w", err)
	}

	engine := &Engine{store: db, fsm: manager, prov: provider.New(db)}
	if err := engine.registerCreate(context.Background()); err != nil {
		manager.Shutdown(time.Second)
		return nil, err
	}
	if err := engine.registerStart(context.Background()); err != nil {
		manager.Shutdown(time.Second)
		return nil, err
	}
	if err := engine.registerStop(context.Background()); err != nil {
		manager.Shutdown(time.Second)
		return nil, err
	}
	if err := engine.registerTerminate(context.Background()); err != nil {
		manager.Shutdown(time.Second)
		return nil, err
	}
	return engine, nil
}

func (e *Engine) Close() {
	e.fsm.Shutdown(time.Second)
}

func (e *Engine) SetBootFunc(fn func(model.VM) error) {
	e.bootFunc = fn
}

func (e *Engine) SetStopFunc(fn func(model.VM) error) {
	e.stopFunc = fn
}

func (e *Engine) SetDeleteFunc(fn func(model.VM) error) {
	e.deleteFunc = fn
}

func (e *Engine) ResumeAll(ctx context.Context) error {
	for _, resume := range []fsm.Resume{e.createResume, e.startResume, e.stopResume, e.terminateResume} {
		if resume == nil {
			continue
		}
		if err := resume(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) Active(ctx context.Context, id string) (fsm.ActiveSet, error) {
	return e.fsm.Active(ctx, id)
}

func (e *Engine) RunCreate(ctx context.Context, req CreateRequest) error {
	request := fsm.NewRequest(&req, &CreateResponse{})
	if _, err := e.createStart(ctx, req.VM.ID, request); err != nil {
		return err
	}
	return e.fsm.WaitByID(ctx, req.VM.ID)
}

func loadVMAndOperation(db *store.BoltStore, vmID, opID string) (model.VM, model.Operation, error) {
	vm, err := db.GetVM(vmID)
	if err != nil {
		return model.VM{}, model.Operation{}, err
	}
	op, err := db.GetOperation(opID)
	if err != nil {
		return model.VM{}, model.Operation{}, err
	}
	return vm, op, nil
}

func updateOperationPhase(db *store.BoltStore, opID string, status model.OperationStatus, phase, lastError, hostID string) error {
	op, err := db.GetOperation(opID)
	if err != nil {
		return err
	}
	op.Status = status
	op.Phase = phase
	op.LastError = lastError
	op.SelectedHostID = hostID
	op.UpdatedAt = time.Now().UTC()
	return db.UpdateOperation(op)
}
