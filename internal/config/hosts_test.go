package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
)

func TestLoadFileParsesHostsAndCPUOvercommit(t *testing.T) {
	cfg, err := LoadFile(filepath.Join("..", "..", "testdata", "hosts.json"))
	if err != nil {
		t.Fatalf("LoadFile returned error: %v", err)
	}

	if cfg.CPUOvercommitRatio != 2.0 {
		t.Fatalf("CPUOvercommitRatio = %v, want 2.0", cfg.CPUOvercommitRatio)
	}

	if len(cfg.Hosts) != 3 {
		t.Fatalf("len(Hosts) = %d, want 3", len(cfg.Hosts))
	}

	if cfg.Hosts[0].ID != "host-a" {
		t.Fatalf("first host = %q, want host-a", cfg.Hosts[0].ID)
	}
}

func TestLoadFileRejectsInvalidOvercommitRatio(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad-hosts.json")
	writeTestFile(t, path, `{"cpu_overcommit_ratio":0,"hosts":[{"id":"host-a","cpu":4,"memory_mib":4096,"disk_gib":100,"schedulable":true}]}`)

	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("LoadFile should reject non-positive overcommit ratio")
	}
}

func TestSyncHostsPersistsHostsAndMetadataWithoutTouchingVMState(t *testing.T) {
	db := openConfigStore(t)
	defer db.Close()

	if err := db.CreateVM(testVM()); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}

	cfg := FleetConfig{
		CPUOvercommitRatio: 1.5,
		Hosts:              []HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 16384, DiskGiB: 500, Schedulable: true}},
	}
	if err := SyncHosts(db, cfg); err != nil {
		t.Fatalf("SyncHosts returned error: %v", err)
	}

	hosts, err := db.ListHosts()
	if err != nil {
		t.Fatalf("ListHosts returned error: %v", err)
	}
	if len(hosts) != 1 || hosts[0].ID != "host-a" {
		t.Fatalf("hosts = %+v, want persisted host-a", hosts)
	}

	vm, err := db.GetVM("vm-1")
	if err != nil {
		t.Fatalf("GetVM returned error: %v", err)
	}
	if vm.AssignedHostID != "host-z" || vm.ReservedCPU != 2 {
		t.Fatalf("vm mutated during SyncHosts: %+v", vm)
	}

	ratio, err := db.CPUOvercommitRatio()
	if err != nil {
		t.Fatalf("CPUOvercommitRatio returned error: %v", err)
	}
	if ratio != 1.5 {
		t.Fatalf("ratio = %v, want 1.5", ratio)
	}
}

func TestSyncHostsRefreshesExistingHostFields(t *testing.T) {
	db := openConfigStore(t)
	defer db.Close()

	if err := SyncHosts(db, FleetConfig{CPUOvercommitRatio: 1.25, Hosts: []HostConfig{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}}); err != nil {
		t.Fatalf("initial SyncHosts returned error: %v", err)
	}

	if err := SyncHosts(db, FleetConfig{CPUOvercommitRatio: 1.5, Hosts: []HostConfig{{ID: "host-a", CPU: 16, MemoryMiB: 16384, DiskGiB: 200, Schedulable: false}}}); err != nil {
		t.Fatalf("second SyncHosts returned error: %v", err)
	}

	hosts, err := db.ListHosts()
	if err != nil {
		t.Fatalf("ListHosts returned error: %v", err)
	}
	if len(hosts) != 1 {
		t.Fatalf("len(hosts) = %d, want 1", len(hosts))
	}
	if hosts[0].CPU != 16 || hosts[0].Schedulable {
		t.Fatalf("host refresh failed: %+v", hosts[0])
	}
}

func TestSyncHostsRemovesHostsMissingFromLatestConfig(t *testing.T) {
	db := openConfigStore(t)
	defer db.Close()

	if err := SyncHosts(db, FleetConfig{CPUOvercommitRatio: 1.25, Hosts: []HostConfig{
		{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true},
		{ID: "host-b", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true},
	}}); err != nil {
		t.Fatalf("initial SyncHosts returned error: %v", err)
	}

	if err := SyncHosts(db, FleetConfig{CPUOvercommitRatio: 1.5, Hosts: []HostConfig{{ID: "host-a", CPU: 16, MemoryMiB: 16384, DiskGiB: 200, Schedulable: true}}}); err != nil {
		t.Fatalf("second SyncHosts returned error: %v", err)
	}

	hosts, err := db.ListHosts()
	if err != nil {
		t.Fatalf("ListHosts returned error: %v", err)
	}
	if len(hosts) != 1 || hosts[0].ID != "host-a" {
		t.Fatalf("hosts = %+v, want only host-a after replacement sync", hosts)
	}
}

func TestSyncHostsRejectsRemovingReferencedHost(t *testing.T) {
	db := openConfigStore(t)
	defer db.Close()

	if err := SyncHosts(db, FleetConfig{CPUOvercommitRatio: 1.25, Hosts: []HostConfig{
		{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true},
		{ID: "host-b", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true},
	}}); err != nil {
		t.Fatalf("initial SyncHosts returned error: %v", err)
	}
	if err := db.CreateVM(model.VM{ID: "vm-2", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, State: model.VMStateStopped, DiskHostID: "host-b"}); err != nil {
		t.Fatalf("CreateVM returned error: %v", err)
	}

	err := SyncHosts(db, FleetConfig{CPUOvercommitRatio: 1.5, Hosts: []HostConfig{{ID: "host-a", CPU: 16, MemoryMiB: 16384, DiskGiB: 200, Schedulable: true}}})
	if err == nil {
		t.Fatal("SyncHosts should reject removing a referenced host")
	}
}

func openConfigStore(t *testing.T) *store.BoltStore {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "orchestrator.db"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	return db
}

func testVM() model.VM {
	return model.VM{
		ID:                "vm-1",
		CPU:               2,
		MemoryMiB:         2048,
		DiskGiB:           20,
		State:             model.VMStateRunning,
		AssignedHostID:    "host-z",
		ReservedCPU:       2,
		ReservedMemoryMiB: 2048,
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
}
