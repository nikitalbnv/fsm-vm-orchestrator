package model

import "time"

type VMState string

const (
	VMStateCreated    VMState = "created"
	VMStateRunning    VMState = "running"
	VMStateStopped    VMState = "stopped"
	VMStateFailed     VMState = "failed"
	VMStateInDoubt    VMState = "in_doubt"
	VMStateTerminated VMState = "terminated"
)

type OperationKind string

const (
	OperationKindCreate    OperationKind = "create"
	OperationKindStart     OperationKind = "start"
	OperationKindStop      OperationKind = "stop"
	OperationKindTerminate OperationKind = "terminate"
)

type OperationStatus string

const (
	OperationStatusPending   OperationStatus = "pending"
	OperationStatusRunning   OperationStatus = "running"
	OperationStatusSucceeded OperationStatus = "succeeded"
	OperationStatusFailed    OperationStatus = "failed"
)

type Resources struct {
	CPU       int `json:"cpu"`
	MemoryMiB int `json:"memory_mib"`
	DiskGiB   int `json:"disk_gib"`
}

type VM struct {
	ID                string    `json:"id"`
	CPU               int       `json:"cpu"`
	MemoryMiB         int       `json:"memory_mib"`
	DiskGiB           int       `json:"disk_gib"`
	State             VMState   `json:"state"`
	AssignedHostID    string    `json:"assigned_host_id"`
	DiskHostID        string    `json:"disk_host_id"`
	ReservedCPU       int       `json:"reserved_cpu"`
	ReservedMemoryMiB int       `json:"reserved_memory_mib"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type Operation struct {
	ID             string          `json:"id"`
	VMID           string          `json:"vm_id"`
	Kind           OperationKind   `json:"kind"`
	Status         OperationStatus `json:"status"`
	Phase          string          `json:"phase"`
	FSMRunVersion  string          `json:"fsm_run_version"`
	SelectedHostID string          `json:"selected_host_id"`
	LastError      string          `json:"last_error"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Host struct {
	ID          string `json:"id"`
	CPU         int    `json:"cpu"`
	MemoryMiB   int    `json:"memory_mib"`
	DiskGiB     int    `json:"disk_gib"`
	Schedulable bool   `json:"schedulable"`
}
