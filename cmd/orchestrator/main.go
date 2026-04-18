package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/config"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/orchestrator"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/store"
)

var validCommands = map[string]struct{}{
	"host list":    {},
	"vm create":    {},
	"vm start":     {},
	"vm stop":      {},
	"vm terminate": {},
	"vm list":      {},
	"op list":      {},
}

type cliConfig struct {
	DataDir   string
	HostsPath string
	Command   string
	Args      []string
}

func main() {
	if err := runCLI(os.Args[1:], os.Getenv("HOME"), os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func runCLI(args []string, home string, stdout, stderr io.Writer) error {
	cfg, err := parseCLI(args, home)
	if err != nil {
		return err
	}

	db, err := store.Open(filepath.Join(cfg.DataDir, "orchestrator.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	svc, err := orchestrator.NewServiceWithWorkflows(db, filepath.Join(cfg.DataDir, "fsm"))
	if err != nil {
		return err
	}
	defer svc.Close()

	if cfg.HostsPath != "" {
		hostsCfg, err := config.LoadFile(cfg.HostsPath)
		if err != nil {
			return err
		}
		if err := svc.SyncHosts(hostsCfg); err != nil {
			return err
		}
	}

	switch cfg.Command {
	case "host list":
		hosts, err := svc.ListHosts()
		if err != nil {
			return err
		}
		for _, host := range hosts {
			fmt.Fprintf(stdout, "%s\tcpu=%d\tmemory_mib=%d\tdisk_gib=%d\tschedulable=%t\n", host.ID, host.CPU, host.MemoryMiB, host.DiskGiB, host.Schedulable)
		}
	case "vm create":
		if len(cfg.Args) != 4 {
			return errors.New("usage: vm create <id> <cpu> <memory_mib> <disk_gib>")
		}
		cpu, err := strconv.Atoi(cfg.Args[1])
		if err != nil {
			return err
		}
		memory, err := strconv.Atoi(cfg.Args[2])
		if err != nil {
			return err
		}
		disk, err := strconv.Atoi(cfg.Args[3])
		if err != nil {
			return err
		}
		vm, op, err := svc.CreateVM(orchestrator.CreateVMInput{ID: cfg.Args[0], CPU: cpu, MemoryMiB: memory, DiskGiB: disk})
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "created %s\tstate=%s\top=%s\tstatus=%s\n", vm.ID, vm.State, op.ID, op.Status)
	case "vm start":
		if len(cfg.Args) != 1 {
			return errors.New("usage: vm start <id>")
		}
		op, err := svc.StartVM(cfg.Args[0])
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "started %s\top=%s\tstatus=%s\thost=%s\n", cfg.Args[0], op.ID, op.Status, op.SelectedHostID)
	case "vm stop":
		if len(cfg.Args) != 1 {
			return errors.New("usage: vm stop <id>")
		}
		op, err := svc.StopVM(cfg.Args[0])
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "stopped %s\top=%s\tstatus=%s\n", cfg.Args[0], op.ID, op.Status)
	case "vm terminate":
		if len(cfg.Args) != 1 {
			return errors.New("usage: vm terminate <id>")
		}
		op, err := svc.TerminateVM(cfg.Args[0])
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "terminated %s\top=%s\tstatus=%s\n", cfg.Args[0], op.ID, op.Status)
	case "vm list":
		vms, err := svc.ListVMs()
		if err != nil {
			return err
		}
		for _, vm := range vms {
			fmt.Fprintf(stdout, "%s\tstate=%s\thost=%s\tdisk_host=%s\treserved_cpu=%d\treserved_memory_mib=%d\tdisk_gib=%d\n", vm.ID, vm.State, vm.AssignedHostID, vm.DiskHostID, vm.ReservedCPU, vm.ReservedMemoryMiB, vm.DiskGiB)
		}
	case "op list":
		ops, err := svc.ListOperations()
		if err != nil {
			return err
		}
		for _, op := range ops {
			fmt.Fprintf(stdout, "%s\tvm=%s\tkind=%s\tstatus=%s\tphase=%s\thost=%s\trun=%s\terror=%s\n", op.ID, op.VMID, op.Kind, op.Status, op.Phase, op.SelectedHostID, op.FSMRunVersion, op.LastError)
		}
	default:
		return fmt.Errorf("unsupported command %q", cfg.Command)
	}

	_ = stderr
	return nil
}

func parseCLI(args []string, home string) (cliConfig, error) {
	defaultDir, err := defaultDataDir(home)
	if err != nil {
		return cliConfig{}, err
	}

	fs := flag.NewFlagSet("orchestrator", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	dataDir := fs.String("data-dir", defaultDir, "path to orchestrator data")
	hostsPath := fs.String("hosts", "", "path to fleet hosts config")
	if err := fs.Parse(args); err != nil {
		return cliConfig{}, err
	}

	parts := fs.Args()
	if len(parts) < 2 {
		return cliConfig{}, errors.New("usage: orchestrator [-data-dir PATH] <host|vm|op> <command>")
	}

	command := strings.Join(parts[:2], " ")
	if _, ok := validCommands[command]; !ok {
		return cliConfig{}, fmt.Errorf("unknown command %q", command)
	}

	return cliConfig{
		DataDir:   *dataDir,
		HostsPath: *hostsPath,
		Command:   command,
		Args:      parts[2:],
	}, nil
}

func defaultDataDir(home string) (string, error) {
	if home == "" {
		return "", errors.New("HOME is required to derive default data directory")
	}

	return filepath.Join(home, ".local", "share", "orchestrator"), nil
}
