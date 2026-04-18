package provider

import (
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
)

type DurableProvider struct {
	store *store.BoltStore
}

func New(db *store.BoltStore) *DurableProvider {
	return &DurableProvider{store: db}
}

func (p *DurableProvider) EnsureRunning(vm model.VM) error {
	hostID := vm.AssignedHostID
	if hostID == "" {
		hostID = vm.DiskHostID
	}
	return p.store.UpsertProviderMachine(model.ProviderMachine{
		VMID:      vm.ID,
		HostID:    hostID,
		State:     model.ProviderStateRunning,
		UpdatedAt: time.Now().UTC(),
	})
}

func (p *DurableProvider) Stop(vm model.VM) error {
	machine, err := p.store.GetProviderMachine(vm.ID)
	if err != nil {
		machine = model.ProviderMachine{VMID: vm.ID, HostID: vm.AssignedHostID}
	}
	machine.State = model.ProviderStateStopped
	machine.UpdatedAt = time.Now().UTC()
	if machine.HostID == "" {
		machine.HostID = vm.AssignedHostID
	}
	return p.store.UpsertProviderMachine(machine)
}

func (p *DurableProvider) Delete(vm model.VM) error {
	machine, err := p.store.GetProviderMachine(vm.ID)
	if err != nil {
		machine = model.ProviderMachine{VMID: vm.ID, HostID: vm.DiskHostID}
	}
	machine.State = model.ProviderStateDeleted
	machine.UpdatedAt = time.Now().UTC()
	if machine.HostID == "" {
		machine.HostID = vm.DiskHostID
	}
	return p.store.UpsertProviderMachine(machine)
}

func (p *DurableProvider) Status(vmID string) (model.ProviderMachine, error) {
	return p.store.GetProviderMachine(vmID)
}
