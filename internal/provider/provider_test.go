package provider

import (
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
)

func TestDurableProviderPersistsLifecycleState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orchestrator.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	defer db.Close()

	p := New(db)
	vm := model.VM{ID: "vm-1", AssignedHostID: "host-a", DiskHostID: "host-a"}

	if err := p.EnsureRunning(vm); err != nil {
		t.Fatalf("EnsureRunning returned error: %v", err)
	}
	machine, err := p.Status("vm-1")
	if err != nil {
		t.Fatalf("Status after EnsureRunning returned error: %v", err)
	}
	if machine.State != model.ProviderStateRunning || machine.HostID != "host-a" {
		t.Fatalf("machine after start = %+v, want running on host-a", machine)
	}

	if err := p.Stop(vm); err != nil {
		t.Fatalf("Stop returned error: %v", err)
	}
	machine, err = p.Status("vm-1")
	if err != nil {
		t.Fatalf("Status after Stop returned error: %v", err)
	}
	if machine.State != model.ProviderStateStopped {
		t.Fatalf("machine after stop = %+v, want stopped", machine)
	}

	if err := p.Delete(vm); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
	machine, err = p.Status("vm-1")
	if err != nil {
		t.Fatalf("Status after Delete returned error: %v", err)
	}
	if machine.State != model.ProviderStateDeleted {
		t.Fatalf("machine after delete = %+v, want deleted", machine)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatalf("re-open returned error: %v", err)
	}
	defer db.Close()

	reloaded, err := New(db).Status("vm-1")
	if err != nil {
		t.Fatalf("Status after reopen returned error: %v", err)
	}
	if reloaded.State != model.ProviderStateDeleted {
		t.Fatalf("reloaded machine = %+v, want deleted", reloaded)
	}
}

func TestDurableProviderReturnsNotFoundForUnknownVM(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "orchestrator.db"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	defer db.Close()

	_, err = New(db).Status("missing")
	if err == nil {
		t.Fatal("Status should return not found for unknown VM")
	}
}
