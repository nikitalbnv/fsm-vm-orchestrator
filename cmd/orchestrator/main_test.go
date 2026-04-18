package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultDataDir(t *testing.T) {
	home := "/tmp/test-home"
	want := filepath.Join(home, ".local", "share", "orchestrator")

	got, err := defaultDataDir(home)
	if err != nil {
		t.Fatalf("defaultDataDir returned error: %v", err)
	}

	if got != want {
		t.Fatalf("defaultDataDir = %q, want %q", got, want)
	}
}

func TestDefaultDataDirRequiresHome(t *testing.T) {
	_, err := defaultDataDir("")
	if err == nil {
		t.Fatal("defaultDataDir should reject empty home")
	}
}

func TestParseCLIUsesDataDirFlagAndNestedCommand(t *testing.T) {
	cfg, err := parseCLI([]string{"-data-dir", "/tmp/data", "-hosts", "/tmp/hosts.json", "vm", "list"}, "/tmp/home")
	if err != nil {
		t.Fatalf("parseCLI returned error: %v", err)
	}

	if cfg.DataDir != "/tmp/data" {
		t.Fatalf("DataDir = %q, want /tmp/data", cfg.DataDir)
	}
	if cfg.HostsPath != "/tmp/hosts.json" {
		t.Fatalf("HostsPath = %q, want /tmp/hosts.json", cfg.HostsPath)
	}

	if cfg.Command != "vm list" {
		t.Fatalf("Command = %q, want %q", cfg.Command, "vm list")
	}
}

func TestParseCLIUsesDefaultDataDir(t *testing.T) {
	cfg, err := parseCLI([]string{"host", "list"}, "/tmp/home")
	if err != nil {
		t.Fatalf("parseCLI returned error: %v", err)
	}

	want := filepath.Join("/tmp/home", ".local", "share", "orchestrator")
	if cfg.DataDir != want {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, want)
	}

	if cfg.Command != "host list" {
		t.Fatalf("Command = %q, want %q", cfg.Command, "host list")
	}
}

func TestRunCLIListsImportedHosts(t *testing.T) {
	dataDir := t.TempDir()
	hostsPath := filepath.Join("..", "..", "testdata", "hosts.json")

	stdout := &bytes.Buffer{}
	stderr := &bytes.Buffer{}
	err := runCLI([]string{"-data-dir", dataDir, "-hosts", hostsPath, "host", "list"}, "/tmp/home", stdout, stderr)
	if err != nil {
		t.Fatalf("runCLI returned error: %v, stderr=%s", err, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty stderr on success", stderr.String())
	}
	if !strings.Contains(stdout.String(), "host-a") {
		t.Fatalf("stdout = %q, want host-a", stdout.String())
	}
}

func TestRunCLIRunsVMLifecycle(t *testing.T) {
	dataDir := t.TempDir()
	hostsPath := filepath.Join("..", "..", "testdata", "hosts.json")

	for _, args := range [][]string{
		{"-data-dir", dataDir, "-hosts", hostsPath, "vm", "create", "vm-1", "2", "2048", "20"},
		{"-data-dir", dataDir, "-hosts", hostsPath, "vm", "start", "vm-1"},
		{"-data-dir", dataDir, "-hosts", hostsPath, "vm", "list"},
	} {
		stdout := &bytes.Buffer{}
		stderr := &bytes.Buffer{}
		if err := runCLI(args, "/tmp/home", stdout, stderr); err != nil {
			t.Fatalf("runCLI(%v) returned error: %v, stderr=%s", args, err, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("runCLI(%v) stderr = %q, want empty stderr on success", args, stderr.String())
		}
		if args[2] == "vm" && args[3] == "list" {
			if !strings.Contains(stdout.String(), "vm-1") || !strings.Contains(stdout.String(), "running") {
				t.Fatalf("vm list stdout = %q, want running vm-1", stdout.String())
			}
		}
	}
}

func TestParseCLIRejectsUnknownCommand(t *testing.T) {
	_, err := parseCLI([]string{"bogus"}, "/tmp/home")
	if err == nil {
		t.Fatal("parseCLI should reject unknown commands")
	}
}
