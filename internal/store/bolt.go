package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/model"
	"github.com/nikitalbnv/fsm-vm-orchestrator/internal/scheduler"
	bbolt "go.etcd.io/bbolt"
)

type CreateOrReuseResult struct {
	Operation model.Operation
	Reused    bool
}

type StartReservationResult struct {
	Operation model.Operation
	VM        model.VM
	Placement scheduler.PlacementResult
}

var (
	bucketHosts      = []byte("hosts")
	bucketVMs        = []byte("vms")
	bucketProvider   = []byte("provider_machines")
	bucketOperations = []byte("operations")
	bucketMetadata   = []byte("metadata")
	bucketActiveOps  = []byte("active_ops")
	keyCPUOvercommit = []byte("cpu_overcommit_ratio")
)

type BoltStore struct {
	db *bbolt.DB
}

func Open(path string) (*BoltStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}

	db, err := bbolt.Open(path, 0o600, nil)
	if err != nil {
		return nil, fmt.Errorf("open bolt db: %w", err)
	}

	store := &BoltStore{db: db}
	if err := store.init(); err != nil {
		_ = db.Close()
		return nil, err
	}

	return store, nil
}

func (s *BoltStore) init() error {
	return s.db.Update(func(tx *bbolt.Tx) error {
		for _, bucket := range [][]byte{bucketHosts, bucketVMs, bucketProvider, bucketOperations, bucketMetadata, bucketActiveOps} {
			if _, err := tx.CreateBucketIfNotExists(bucket); err != nil {
				return fmt.Errorf("create bucket %s: %w", string(bucket), err)
			}
		}
		return nil
	})
}

func (s *BoltStore) Close() error {
	return s.db.Close()
}

func (s *BoltStore) WithTx(fn func(tx Tx) error) error {
	return s.db.Update(func(btx *bbolt.Tx) error {
		return fn(&boltTx{tx: btx})
	})
}

func (s *BoltStore) UpsertHost(host model.Host) error {
	return s.WithTx(func(tx Tx) error { return tx.UpsertHost(host) })
}

func (s *BoltStore) ListHosts() ([]model.Host, error) {
	return listBucket[model.Host](s.db, bucketHosts)
}

func (s *BoltStore) CreateVM(vm model.VM) error {
	return s.WithTx(func(tx Tx) error { return tx.CreateVM(vm) })
}

func (s *BoltStore) UpsertProviderMachine(machine model.ProviderMachine) error {
	return s.WithTx(func(tx Tx) error { return tx.UpsertProviderMachine(machine) })
}

func (s *BoltStore) GetProviderMachine(vmID string) (model.ProviderMachine, error) {
	return getOne[model.ProviderMachine](s.db, bucketProvider, vmID)
}

func (s *BoltStore) UpdateVM(vm model.VM) error {
	return s.WithTx(func(tx Tx) error { return tx.UpdateVM(vm) })
}

func (s *BoltStore) GetVM(id string) (model.VM, error) {
	return getOne[model.VM](s.db, bucketVMs, id)
}

func (s *BoltStore) ListVMs() ([]model.VM, error) {
	return listBucket[model.VM](s.db, bucketVMs)
}

func (s *BoltStore) CreateOperation(op model.Operation) error {
	return s.WithTx(func(tx Tx) error { return tx.CreateOperation(op) })
}

func (s *BoltStore) UpdateOperation(op model.Operation) error {
	return s.WithTx(func(tx Tx) error { return tx.UpdateOperation(op) })
}

func (s *BoltStore) UpdateVMAndOperation(vm model.VM, op model.Operation) error {
	return s.WithTx(func(tx Tx) error {
		if err := tx.UpdateVM(vm); err != nil {
			return err
		}
		return tx.UpdateOperation(op)
	})
}

func (s *BoltStore) GetOperation(id string) (model.Operation, error) {
	return getOne[model.Operation](s.db, bucketOperations, id)
}

func (s *BoltStore) ListOperations() ([]model.Operation, error) {
	return listBucket[model.Operation](s.db, bucketOperations)
}

func (s *BoltStore) ListActiveOperations() ([]model.Operation, error) {
	all, err := s.ListOperations()
	if err != nil {
		return nil, err
	}

	active := make([]model.Operation, 0)
	for _, op := range all {
		if isActiveStatus(op.Status) {
			active = append(active, op)
		}
	}

	return active, nil
}

func (s *BoltStore) SetCPUOvercommitRatio(ratio float64) error {
	return s.WithTx(func(tx Tx) error { return tx.SetCPUOvercommitRatio(ratio) })
}

func (s *BoltStore) CPUOvercommitRatio() (float64, error) {
	var ratio float64
	err := s.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketMetadata)
		raw := bucket.Get(keyCPUOvercommit)
		if raw == nil {
			return ErrNotFound
		}
		return json.Unmarshal(raw, &ratio)
	})
	if err != nil {
		return 0, err
	}
	return ratio, nil
}

func (s *BoltStore) CreateOrReuseActiveOperation(op model.Operation) (CreateOrReuseResult, error) {
	result := CreateOrReuseResult{}
	err := s.db.Update(func(btx *bbolt.Tx) error {
		activeBucket := btx.Bucket(bucketActiveOps)
		if activeID := activeBucket.Get([]byte(op.VMID)); activeID != nil {
			existing, err := getOneTx[model.Operation](btx, bucketOperations, string(activeID))
			if err != nil {
				return err
			}
			if existing.Kind == op.Kind && isActiveStatus(existing.Status) {
				result.Operation = existing
				result.Reused = true
				return nil
			}
			return fmt.Errorf("create operation for vm %s: %w", op.VMID, ErrActiveOperation)
		}

		if err := (&boltTx{tx: btx}).CreateOperation(op); err != nil {
			return err
		}
		result.Operation = op
		return nil
	})
	return result, err
}

func (s *BoltStore) SetOperationFSMRunVersion(opID, version string) error {
	return s.db.Update(func(btx *bbolt.Tx) error {
		op, err := getOneTx[model.Operation](btx, bucketOperations, opID)
		if err != nil {
			return err
		}
		op.FSMRunVersion = version
		op.UpdatedAt = time.Now().UTC()
		return (&boltTx{tx: btx}).UpdateOperation(op)
	})
}

func (s *BoltStore) ScheduleAndReserveStart(opID string) (StartReservationResult, error) {
	result := StartReservationResult{}
	err := s.db.Update(func(btx *bbolt.Tx) error {
		op, err := getOneTx[model.Operation](btx, bucketOperations, opID)
		if err != nil {
			return err
		}
		vm, err := getOneTx[model.VM](btx, bucketVMs, op.VMID)
		if err != nil {
			return err
		}
		hosts, err := listBucketTx[model.Host](btx, bucketHosts)
		if err != nil {
			return err
		}
		vms, err := listBucketTx[model.VM](btx, bucketVMs)
		if err != nil {
			return err
		}
		filteredVMs := make([]model.VM, 0, len(vms))
		for _, existing := range vms {
			if existing.ID == vm.ID {
				continue
			}
			filteredVMs = append(filteredVMs, existing)
		}
		ratio, err := cpuOvercommitRatioTx(btx)
		if err != nil {
			return err
		}

		placement := scheduler.Place(hosts, filteredVMs, vm, ratio)
		now := time.Now().UTC()
		if !placement.Ok {
			op.Status = model.OperationStatusFailed
			op.Phase = "scheduling"
			op.ErrorCode = model.OperationErrorNoFit
			op.LastError = placement.Reason
			op.SelectedHostID = ""
			op.UpdatedAt = now
			if err := (&boltTx{tx: btx}).UpdateOperation(op); err != nil {
				return err
			}
			result.Operation = op
			result.VM = vm
			result.Placement = placement
			return nil
		}

		vm.AssignedHostID = placement.Host.ID
		if vm.DiskHostID == "" {
			vm.DiskHostID = placement.Host.ID
		}
		vm.ReservedCPU = vm.CPU
		vm.ReservedMemoryMiB = vm.MemoryMiB
		vm.UpdatedAt = now
		op.Status = model.OperationStatusRunning
		op.Phase = "reserve_and_boot"
		op.ErrorCode = ""
		op.LastError = ""
		op.SelectedHostID = placement.Host.ID
		op.UpdatedAt = now
		if err := (&boltTx{tx: btx}).UpdateVM(vm); err != nil {
			return err
		}
		if err := (&boltTx{tx: btx}).UpdateOperation(op); err != nil {
			return err
		}
		result.Operation = op
		result.VM = vm
		result.Placement = placement
		return nil
	})
	return result, err
}

type boltTx struct {
	tx *bbolt.Tx
}

func (tx *boltTx) UpsertHost(host model.Host) error {
	return putJSON(tx.tx.Bucket(bucketHosts), host.ID, host)
}

func (tx *boltTx) DeleteHost(id string) error {
	bucket := tx.tx.Bucket(bucketHosts)
	if bucket.Get([]byte(id)) == nil {
		return fmt.Errorf("delete host %s: %w", id, ErrNotFound)
	}
	return bucket.Delete([]byte(id))
}

func (tx *boltTx) ListHosts() ([]model.Host, error) {
	return listBucketTx[model.Host](tx.tx, bucketHosts)
}

func (tx *boltTx) ListVMs() ([]model.VM, error) {
	return listBucketTx[model.VM](tx.tx, bucketVMs)
}

func (tx *boltTx) UpsertProviderMachine(machine model.ProviderMachine) error {
	return putJSON(tx.tx.Bucket(bucketProvider), machine.VMID, machine)
}

func (tx *boltTx) CreateVM(vm model.VM) error {
	bucket := tx.tx.Bucket(bucketVMs)
	if bucket.Get([]byte(vm.ID)) != nil {
		return fmt.Errorf("create vm %s: %w", vm.ID, ErrConflict)
	}
	return putJSON(bucket, vm.ID, vm)
}

func (tx *boltTx) UpdateVM(vm model.VM) error {
	bucket := tx.tx.Bucket(bucketVMs)
	if bucket.Get([]byte(vm.ID)) == nil {
		return fmt.Errorf("update vm %s: %w", vm.ID, ErrNotFound)
	}
	return putJSON(bucket, vm.ID, vm)
}

func (tx *boltTx) CreateOperation(op model.Operation) error {
	activeBucket := tx.tx.Bucket(bucketActiveOps)
	if isActiveStatus(op.Status) && activeBucket.Get([]byte(op.VMID)) != nil {
		return fmt.Errorf("create operation for vm %s: %w", op.VMID, ErrActiveOperation)
	}

	bucket := tx.tx.Bucket(bucketOperations)
	if bucket.Get([]byte(op.ID)) != nil {
		return fmt.Errorf("create operation %s: %w", op.ID, ErrConflict)
	}
	if err := putJSON(bucket, op.ID, op); err != nil {
		return err
	}
	return tx.syncActiveOperation(op)
}

func (tx *boltTx) UpdateOperation(op model.Operation) error {
	bucket := tx.tx.Bucket(bucketOperations)
	currentRaw := bucket.Get([]byte(op.ID))
	if currentRaw == nil {
		return fmt.Errorf("update operation %s: %w", op.ID, ErrNotFound)
	}

	var current model.Operation
	if err := json.Unmarshal(currentRaw, &current); err != nil {
		return fmt.Errorf("decode operation %s: %w", op.ID, err)
	}

	activeBucket := tx.tx.Bucket(bucketActiveOps)
	if isActiveStatus(op.Status) {
		if existing := activeBucket.Get([]byte(op.VMID)); existing != nil && string(existing) != op.ID {
			return fmt.Errorf("update operation for vm %s: %w", op.VMID, ErrActiveOperation)
		}
	}
	if op.FSMRunVersion == "" {
		op.FSMRunVersion = current.FSMRunVersion
	}

	if err := putJSON(bucket, op.ID, op); err != nil {
		return err
	}
	if err := tx.syncActiveOperation(current); err != nil {
		return err
	}
	return tx.syncActiveOperation(op)
}

func (tx *boltTx) syncActiveOperation(op model.Operation) error {
	bucket := tx.tx.Bucket(bucketActiveOps)
	key := []byte(op.VMID)
	if isActiveStatus(op.Status) {
		return bucket.Put(key, []byte(op.ID))
	}

	current := bucket.Get(key)
	if current != nil && string(current) == op.ID {
		return bucket.Delete(key)
	}

	return nil
}

func (tx *boltTx) SetCPUOvercommitRatio(ratio float64) error {
	raw, err := json.Marshal(ratio)
	if err != nil {
		return err
	}
	return tx.tx.Bucket(bucketMetadata).Put(keyCPUOvercommit, raw)
}

func listBucket[T any](db *bbolt.DB, bucketName []byte) ([]T, error) {
	items := make([]T, 0)
	err := db.View(func(tx *bbolt.Tx) error {
		var err error
		items, err = listBucketTx[T](tx, bucketName)
		return err
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(items, func(i, j int) bool {
		left, _ := json.Marshal(items[i])
		right, _ := json.Marshal(items[j])
		return string(left) < string(right)
	})

	return items, nil
}

func getOne[T any](db *bbolt.DB, bucketName []byte, id string) (T, error) {
	var item T
	err := db.View(func(tx *bbolt.Tx) error {
		var err error
		item, err = getOneTx[T](tx, bucketName, id)
		return err
	})
	if err != nil {
		return item, err
	}
	return item, nil
}

func listBucketTx[T any](tx *bbolt.Tx, bucketName []byte) ([]T, error) {
	bucket := tx.Bucket(bucketName)
	items := make([]T, 0)
	err := bucket.ForEach(func(_, value []byte) error {
		var item T
		if err := json.Unmarshal(value, &item); err != nil {
			return err
		}
		items = append(items, item)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool {
		left, _ := json.Marshal(items[i])
		right, _ := json.Marshal(items[j])
		return string(left) < string(right)
	})
	return items, nil
}

func getOneTx[T any](tx *bbolt.Tx, bucketName []byte, id string) (T, error) {
	var item T
	bucket := tx.Bucket(bucketName)
	raw := bucket.Get([]byte(id))
	if raw == nil {
		return item, ErrNotFound
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, err
	}
	return item, nil
}

func cpuOvercommitRatioTx(tx *bbolt.Tx) (float64, error) {
	bucket := tx.Bucket(bucketMetadata)
	raw := bucket.Get(keyCPUOvercommit)
	if raw == nil {
		return 0, ErrNotFound
	}
	var ratio float64
	if err := json.Unmarshal(raw, &ratio); err != nil {
		return 0, err
	}
	return ratio, nil
}

func putJSON(bucket *bbolt.Bucket, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return bucket.Put([]byte(key), raw)
}

func isActiveStatus(status model.OperationStatus) bool {
	return status == model.OperationStatusPending || status == model.OperationStatusRunning
}
