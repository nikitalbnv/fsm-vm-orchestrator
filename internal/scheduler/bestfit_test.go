package scheduler

import (
	"testing"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
)

func TestPlaceRejectsNoFitWithReasons(t *testing.T) {
	hosts := []model.Host{{ID: "host-a", CPU: 2, MemoryMiB: 1024, DiskGiB: 20, Schedulable: true}}
	vms := []model.VM{{ID: "vm-1", DiskGiB: 10, AssignedHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 1024, State: model.VMStateRunning}}
	request := model.VM{ID: "vm-2", CPU: 2, MemoryMiB: 2048, DiskGiB: 15}

	result := Place(hosts, vms, request, 1.0)
	if result.Ok {
		t.Fatal("Place should reject no-fit request")
	}
	if result.Reason == "" {
		t.Fatal("Place should report rejection reason")
	}
}

func TestPlaceChoosesExactFit(t *testing.T) {
	hosts := []model.Host{
		{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true},
		{ID: "host-b", CPU: 4, MemoryMiB: 4096, DiskGiB: 40, Schedulable: true},
	}
	request := model.VM{ID: "vm-1", CPU: 4, MemoryMiB: 4096, DiskGiB: 40}

	result := Place(hosts, nil, request, 1.0)
	if !result.Ok {
		t.Fatalf("Place rejected exact fit: %s", result.Reason)
	}
	if result.Host.ID != "host-b" {
		t.Fatalf("selected host = %s, want host-b", result.Host.ID)
	}
}

func TestPlaceChoosesSingleCandidate(t *testing.T) {
	hosts := []model.Host{
		{ID: "host-a", CPU: 2, MemoryMiB: 2048, DiskGiB: 10, Schedulable: false},
		{ID: "host-b", CPU: 4, MemoryMiB: 4096, DiskGiB: 40, Schedulable: true},
	}
	request := model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20}

	result := Place(hosts, nil, request, 1.0)
	if !result.Ok || result.Host.ID != "host-b" {
		t.Fatalf("result = %+v, want host-b", result)
	}
}

func TestPlaceUsesDeterministicBestFitRanking(t *testing.T) {
	hosts := []model.Host{
		{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true},
		{ID: "host-b", CPU: 8, MemoryMiB: 6144, DiskGiB: 100, Schedulable: true},
		{ID: "host-c", CPU: 8, MemoryMiB: 6144, DiskGiB: 90, Schedulable: true},
	}
	request := model.VM{ID: "vm-1", CPU: 2, MemoryMiB: 2048, DiskGiB: 20}

	result := Place(hosts, nil, request, 1.0)
	if !result.Ok {
		t.Fatalf("Place rejected request: %s", result.Reason)
	}
	if result.Host.ID != "host-c" {
		t.Fatalf("selected host = %s, want host-c", result.Host.ID)
	}
}

func TestFleetUsageDerivesReservationAndDiskAccounting(t *testing.T) {
	hosts := []model.Host{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 100, Schedulable: true}}
	vms := []model.VM{
		{ID: "vm-running", DiskGiB: 20, AssignedHostID: "host-a", DiskHostID: "host-a", ReservedCPU: 2, ReservedMemoryMiB: 1024, State: model.VMStateRunning},
		{ID: "vm-stopped", DiskGiB: 15, DiskHostID: "host-a", State: model.VMStateStopped},
	}

	usage := FleetUsage(hosts, vms)
	got := usage["host-a"]
	if got.CPU != 2 || got.MemoryMiB != 1024 || got.DiskGiB != 35 {
		t.Fatalf("usage = %+v, want cpu=2 mem=1024 disk=35", got)
	}
}

func TestPlaceCountsStoppedVMDisksAgainstHostCapacity(t *testing.T) {
	hosts := []model.Host{{ID: "host-a", CPU: 8, MemoryMiB: 8192, DiskGiB: 30, Schedulable: true}}
	vms := []model.VM{{ID: "vm-stopped", DiskGiB: 20, DiskHostID: "host-a", State: model.VMStateStopped}}
	request := model.VM{ID: "vm-2", CPU: 2, MemoryMiB: 1024, DiskGiB: 15}

	result := Place(hosts, vms, request, 1.0)
	if result.Ok {
		t.Fatalf("result = %+v, want no fit because stopped VM disk remains allocated", result)
	}
}
