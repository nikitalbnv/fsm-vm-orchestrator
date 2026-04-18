package scheduler

import (
	"fmt"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
)

type PlacementResult struct {
	Ok          bool
	Host        model.Host
	Reason      string
	Candidates  []Candidate
	Utilization map[string]model.Resources
}

type Candidate struct {
	Host           model.Host
	LeftoverCPU    int
	LeftoverMemory int
	LeftoverDisk   int
}

func FleetUsage(hosts []model.Host, vms []model.VM) map[string]model.Resources {
	usage := make(map[string]model.Resources, len(hosts))
	for _, host := range hosts {
		usage[host.ID] = model.Resources{}
	}

	for _, vm := range vms {
		diskHostID := vm.DiskHostID
		if diskHostID == "" {
			diskHostID = vm.AssignedHostID
		}
		if diskHostID != "" && vm.State != model.VMStateTerminated {
			hostUsage := usage[diskHostID]
			hostUsage.DiskGiB += vm.DiskGiB
			usage[diskHostID] = hostUsage
		}
		if !vm.HasActiveReservation() {
			continue
		}
		hostUsage := usage[vm.AssignedHostID]
		vmUsage := vm.ResourceUsage()
		hostUsage.CPU += vmUsage.CPU
		hostUsage.MemoryMiB += vmUsage.MemoryMiB
		usage[vm.AssignedHostID] = hostUsage
	}

	return usage
}

func feasibleCandidate(host model.Host, current model.Resources, request model.VM, cpuOvercommitRatio float64) (Candidate, error) {
	if !host.Schedulable {
		return Candidate{}, fmt.Errorf("host %s is unschedulable", host.ID)
	}

	effectiveCPU := int(float64(host.CPU) * cpuOvercommitRatio)
	leftoverCPU := effectiveCPU - current.CPU - request.CPU
	if leftoverCPU < 0 {
		return Candidate{}, fmt.Errorf("host %s lacks cpu", host.ID)
	}

	leftoverMemory := host.MemoryMiB - current.MemoryMiB - request.MemoryMiB
	if leftoverMemory < 0 {
		return Candidate{}, fmt.Errorf("host %s lacks memory", host.ID)
	}

	leftoverDisk := host.DiskGiB - current.DiskGiB - request.DiskGiB
	if leftoverDisk < 0 {
		return Candidate{}, fmt.Errorf("host %s lacks disk", host.ID)
	}

	return Candidate{
		Host:           host,
		LeftoverCPU:    leftoverCPU,
		LeftoverMemory: leftoverMemory,
		LeftoverDisk:   leftoverDisk,
	}, nil
}
