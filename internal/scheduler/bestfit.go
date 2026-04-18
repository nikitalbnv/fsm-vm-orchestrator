package scheduler

import (
	"sort"
	"strings"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
)

func Place(hosts []model.Host, vms []model.VM, request model.VM, cpuOvercommitRatio float64) PlacementResult {
	usage := FleetUsage(hosts, vms)
	candidates := make([]Candidate, 0, len(hosts))
	reasons := make([]string, 0)

	for _, host := range hosts {
		if request.DiskHostID != "" && host.ID != request.DiskHostID {
			reasons = append(reasons, "host "+host.ID+" lacks required disk placement")
			continue
		}
		candidate, err := feasibleCandidate(host, usage[host.ID], request, cpuOvercommitRatio)
		if err != nil {
			reasons = append(reasons, err.Error())
			continue
		}
		candidates = append(candidates, candidate)
	}

	if len(candidates) == 0 {
		return PlacementResult{
			Reason:      strings.Join(reasons, "; "),
			Utilization: usage,
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		left := candidates[i]
		right := candidates[j]
		if left.LeftoverMemory != right.LeftoverMemory {
			return left.LeftoverMemory < right.LeftoverMemory
		}
		if left.LeftoverCPU != right.LeftoverCPU {
			return left.LeftoverCPU < right.LeftoverCPU
		}
		if left.LeftoverDisk != right.LeftoverDisk {
			return left.LeftoverDisk < right.LeftoverDisk
		}
		return left.Host.ID < right.Host.ID
	})

	return PlacementResult{
		Ok:          true,
		Host:        candidates[0].Host,
		Candidates:  candidates,
		Utilization: usage,
	}
}
