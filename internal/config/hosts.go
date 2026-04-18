package config

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
)

type HostConfig struct {
	ID          string `json:"id"`
	CPU         int    `json:"cpu"`
	MemoryMiB   int    `json:"memory_mib"`
	DiskGiB     int    `json:"disk_gib"`
	Schedulable bool   `json:"schedulable"`
}

type FleetConfig struct {
	CPUOvercommitRatio float64      `json:"cpu_overcommit_ratio"`
	Hosts              []HostConfig `json:"hosts"`
}

func LoadFile(path string) (FleetConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return FleetConfig{}, fmt.Errorf("read fleet config: %w", err)
	}

	var cfg FleetConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return FleetConfig{}, fmt.Errorf("decode fleet config: %w", err)
	}
	if err := validateFleetConfig(cfg); err != nil {
		return FleetConfig{}, err
	}

	return cfg, nil
}

func SyncHosts(db *store.BoltStore, cfg FleetConfig) error {
	if err := validateFleetConfig(cfg); err != nil {
		return err
	}

	return db.WithTx(func(tx store.Tx) error {
		existingHosts, err := tx.ListHosts()
		if err != nil {
			return err
		}
		vms, err := tx.ListVMs()
		if err != nil {
			return err
		}
		nextHosts := make(map[string]struct{}, len(cfg.Hosts))
		for _, host := range cfg.Hosts {
			nextHosts[host.ID] = struct{}{}
		}
		for _, host := range existingHosts {
			if _, ok := nextHosts[host.ID]; ok {
				continue
			}
			for _, vm := range vms {
				if vm.AssignedHostID == host.ID || vm.DiskHostID == host.ID {
					return fmt.Errorf("host %s still referenced by vm %s", host.ID, vm.ID)
				}
			}
			if err := tx.DeleteHost(host.ID); err != nil {
				return err
			}
		}
		if err := tx.SetCPUOvercommitRatio(cfg.CPUOvercommitRatio); err != nil {
			return err
		}
		for _, host := range cfg.Hosts {
			if err := tx.UpsertHost(model.Host{
				ID:          host.ID,
				CPU:         host.CPU,
				MemoryMiB:   host.MemoryMiB,
				DiskGiB:     host.DiskGiB,
				Schedulable: host.Schedulable,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func validateFleetConfig(cfg FleetConfig) error {
	if cfg.CPUOvercommitRatio <= 0 {
		return fmt.Errorf("cpu_overcommit_ratio must be positive")
	}
	if len(cfg.Hosts) == 0 {
		return fmt.Errorf("at least one host is required")
	}

	seen := make(map[string]struct{}, len(cfg.Hosts))
	for _, host := range cfg.Hosts {
		if host.ID == "" {
			return fmt.Errorf("host id is required")
		}
		if _, ok := seen[host.ID]; ok {
			return fmt.Errorf("duplicate host id %q", host.ID)
		}
		seen[host.ID] = struct{}{}
		if host.CPU <= 0 || host.MemoryMiB <= 0 || host.DiskGiB <= 0 {
			return fmt.Errorf("host %s resources must be positive", host.ID)
		}
	}

	return nil
}
