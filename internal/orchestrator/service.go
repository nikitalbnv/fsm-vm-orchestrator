package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/config"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/recovery"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/workflow"
)

var ErrConflictingOperation = errors.New("orchestrator: conflicting active operation")

type Service struct {
	store *store.BoltStore
	wf    *workflow.Engine
}

type CreateVMInput struct {
	ID        string
	CPU       int
	MemoryMiB int
	DiskGiB   int
}

func NewService(db *store.BoltStore) *Service {
	return &Service{store: db}
}

func NewServiceWithWorkflows(db *store.BoltStore, dataDir string) (*Service, error) {
	wf, err := workflow.NewEngine(dataDir, db)
	if err != nil {
		return nil, err
	}
	if err := recovery.Reconcile(context.Background(), db, wf.Active); err != nil {
		wf.Close()
		return nil, err
	}
	if err := wf.ResumeAll(context.Background()); err != nil {
		wf.Close()
		return nil, err
	}
	return &Service{store: db, wf: wf}, nil
}

func (s *Service) Close() {
	if s.wf != nil {
		s.wf.Close()
	}
}

func (s *Service) ListVMs() ([]model.VM, error) {
	return s.store.ListVMs()
}

func (s *Service) ListHosts() ([]model.Host, error) {
	return s.store.ListHosts()
}

func (s *Service) GetVM(id string) (model.VM, error) {
	return s.store.GetVM(id)
}

func (s *Service) ListOperations() ([]model.Operation, error) {
	return s.store.ListOperations()
}

func (s *Service) ListActiveOperations() ([]model.Operation, error) {
	return s.store.ListActiveOperations()
}

func (s *Service) SyncHosts(cfg config.FleetConfig) error {
	return config.SyncHosts(s.store, cfg)
}

func (s *Service) SetBootFunc(fn func(model.VM) error) {
	if s.wf != nil {
		s.wf.SetBootFunc(fn)
	}
}

func (s *Service) SetStopFunc(fn func(model.VM) error) {
	if s.wf != nil {
		s.wf.SetStopFunc(fn)
	}
}

func (s *Service) SetDeleteFunc(fn func(model.VM) error) {
	if s.wf != nil {
		s.wf.SetDeleteFunc(fn)
	}
}

func makeOperationID(kind model.OperationKind, vmID string) string {
	return fmt.Sprintf("%s-%s-%d", kind, vmID, time.Now().UnixNano())
}
