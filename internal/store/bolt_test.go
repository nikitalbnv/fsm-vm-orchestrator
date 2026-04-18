package store

import (
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
)

func TestBoltStorePersistsAndReloadsVMsHostsAndOperations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orchestrator.db")

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}

	host := model.Host{ID: "host-a", CPU: 8, MemoryMiB: 16384, DiskGiB: 500, Schedulable: true}
	if err := db.UpsertHost(host); err != nil {
		t.Fatalf("UpsertHost returned error: %v", err)
	}

	vm := model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated}
	if err := db.CreateVM(vm); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}

	op := model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindCreate, Status: model.OperationStatusSucceeded}
	if err := db.CreateOperation(op); err != nil {
		t.Fatalf("CreateOperation returned error: %v", err)
	}

	providerMachine := model.ProviderMachine{VMID: "vm-1", HostID: "host-a", State: model.ProviderStateRunning}
	if err := db.UpsertProviderMachine(providerMachine); err != nil {
		t.Fatalf("UpsertProviderMachine returned error: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatalf("re-open returned error: %v", err)
	}
	defer db.Close()

	hosts, err := db.ListHosts()
	if err != nil {
		t.Fatalf("ListHosts returned error: %v", err)
	}
	if len(hosts) != 1 || hosts[0].ID != "host-a" {
		t.Fatalf("hosts = %+v, want one persisted host", hosts)
	}

	loadedVM, err := db.GetVM("vm-1")
	if err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
	if loadedVM.State != model.VMStateCreated {
		t.Fatalf("loaded VM state = %s, want %s", loadedVM.State, model.VMStateCreated)
	}

	ops, err := db.ListOperations()
	if err != nil {
		t.Fatalf("ListOperations returned error: %v", err)
	}
	if len(ops) != 1 || ops[0].ID != "op-1" {
		t.Fatalf("operations = %+v, want persisted op", ops)
	}

	loadedProvider, err := db.GetProviderMachine("vm-1")
	if err != nil {
		t.Fatalf("GetProviderMachine returned error: %v", err)
	}
	if loadedProvider.State != model.ProviderStateRunning || loadedProvider.HostID != "host-a" {
		t.Fatalf("provider machine = %+v, want running on host-a", loadedProvider)
	}
}

func TestBoltStoreUpdatesVM(t *testing.T) {
	db := openTestStore(t)
	defer db.Close()

	vm := model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated}
	if err := db.CreateVM(vm); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}

	vm.State = model.VMStateRunning
	vm.AssignedHostID = "host-a"
	vm.ReservedCPU = 2
	vm.ReservedMemoryMiB = 2048
	if err := db.UpdateVM(vm); err != nil {
		t.Fatalf("UpdateVM returned error: %v", err)
	}

	loadedVM, err := db.GetVM("vm-1")
	if err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
	if loadedVM.State != model.VMStateRunning || loadedVM.AssignedHostID != "host-a" {
		t.Fatalf("loaded VM = %+v, want running on host-a", loadedVM)
	}
}

func TestBoltStoreEnforcesSingleActiveOperationPerVM(t *testing.T) {
	db := openTestStore(t)
	defer db.Close()

	first := model.Operation{ID: "op-1", VMID: "vm-1", Kind: model.OperationKindStart, Status: model.OperationStatusRunning}
	if err := db.CreateOperation(first); err != nil {
		t.Fatalf("CreateOperation returned error: %v", err)
	}

	second := model.Operation{ID: "op-2", VMID: "vm-1", Kind: model.OperationKindStop, Status: model.OperationStatusPending}
	if err := db.CreateOperation(second); err == nil {
		t.Fatal("CreateOperation should reject a second active operation")
	}

	first.Status = model.OperationStatusSucceeded
	if err := db.UpdateOperation(first); err != nil {
		t.Fatalf("UpdateOperation returned error: %v", err)
	}

	if err := db.CreateOperation(second); err != nil {
		t.Fatalf("CreateOperation after completion returned error: %v", err)
	}
}

func TestBoltStoreWithTxCommitsMultipleWritesAtomically(t *testing.T) {
	db := openTestStore(t)
	defer db.Close()

	err := db.WithTx(func(tx Tx) error {
		if err := tx.UpsertHost(model.Host{ID: "host-a", CPU: 8, MemoryMiB: 16384, DiskGiB: 500, Schedulable: true}); err != nil {
			return err
		}
		if err := tx.CreateVM(model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateCreated}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx returned error: %v", err)
	}

	hosts, err := db.ListHosts()
	if err != nil {
		t.Fatalf("ListHosts returned error: %v", err)
	}
	if len(hosts) != 1 {
		t.Fatalf("len(hosts) = %d, want 1", len(hosts))
	}

	if _, err := db.GetVM("vm-1"); err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
}

func openTestStore(t *testing.T) *BoltStore {
	t.Helper()

	db, err := Open(filepath.Join(t.TempDir(), "orchestrator.db"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}

	return db
}
