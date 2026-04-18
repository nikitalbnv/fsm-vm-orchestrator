package store

import "github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"

type Tx interface {
	UpsertHost(host model.Host) error
	DeleteHost(id string) error
	ListHosts() ([]model.Host, error)
	ListVMs() ([]model.VM, error)
	UpsertProviderMachine(machine model.ProviderMachine) error
	CreateVM(vm model.VM) error
	UpdateVM(vm model.VM) error
	CreateOperation(op model.Operation) error
	UpdateOperation(op model.Operation) error
	SetCPUOvercommitRatio(ratio float64) error
}
