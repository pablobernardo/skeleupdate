package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/pablobernardo/skeleupdate/internal/download"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

// Transaction borrows exclusive installation access during WithTransaction.
// Copies share the same lifetime and only one operation may be in flight.
type Transaction struct{ state *transactionState }

type transactionState struct {
	mu     sync.Mutex
	closed chan struct{}

	cfg                              Layout
	homeParent, launcherParent, home *os.File
	device                           int32
	errs                             download.Errors

	record     Record
	phase      transactionPhase
	recovering bool
	scratch    *Scratch
	versions   *os.File // Update activation keeps the probed directory through retirement.
}

type transactionPhase uint8

const (
	unvalidated transactionPhase = iota
	absent
	managed
	initialIntent
	updateIntent
	rollbackRecovery
	rollbackAuthorized
	rollbackIntent
	cancelIntent
	confirmIntent
	retireEvidence
)

// WithTransaction acquires the parent before observing occupancy, then Home;
// enrollment transfers its already-locked sibling inode into the same scope.
func WithTransaction(ctx context.Context, cfg Layout, errs download.Errors, use func(Transaction) error) (err error) {
	if err := CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	if !release.ValidSegment(cfg.Product) || !release.ValidAssetBasename(cfg.Executable) ||
		!validTransactionPath(cfg.Home) || !validTransactionPath(cfg.Launcher) || cfg.Home == cfg.Launcher {
		return *errs.InvalidConfig
	}
	tx := &transactionState{cfg: cfg, errs: errs, closed: make(chan struct{})}
	homeParentPath := filepath.Dir(cfg.Home)
	tx.homeParent, err = OpenDirectory(homeParentPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.homeParent.Close()) }()
	info, err := tx.homeParent.Stat()
	if err != nil {
		return err
	}
	tx.device = PreparationDevice(info)
	if err := CheckPreparationEntry(tx.homeParent, info, os.ModeDir, 0700, tx.device); err != nil {
		return err
	}
	if err := LockDirectory(tx.homeParent); err != nil {
		return err
	}
	if err := SamePreparationEntry(homeParentPath, info); err != nil {
		return err
	}
	tx.launcherParent, err = OpenWritableDirectory(filepath.Dir(cfg.Launcher), tx.device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.launcherParent.Close()) }()

	tx.home, err = OpenDirectory(cfg.Home)
	if errors.Is(err, os.ErrNotExist) {
		return tx.run(use)
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, tx.home.Close()) }()
	if err := LockDirectory(tx.home); err != nil {
		return err
	}
	if err := CheckDirectory(cfg.Home, tx.home, tx.device); err != nil {
		return err
	}
	return tx.run(use)
}

func validTransactionPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && strings.IndexByte(path, 0) < 0 && path != "/"
}

func (tx *transactionState) run(use func(Transaction) error) (err error) {
	defer func() {
		// Revoke before waiting: a waiter or a copy cannot start a second
		// operation during the drain. Keep both filesystem locks until done.
		close(tx.closed)
		tx.mu.Lock()
		defer tx.mu.Unlock()
		if tx.versions != nil {
			err = errors.Join(err, tx.versions.Close())
		}
		if tx.scratch != nil {
			err = errors.Join(err, tx.scratch.Close())
		}
	}()
	return use(Transaction{state: tx})
}

func (t Transaction) enter() (*transactionState, error) {
	tx := t.state
	if tx == nil {
		return nil, os.ErrClosed
	}
	select {
	case <-tx.closed:
		return nil, os.ErrClosed
	default:
	}
	if !tx.mu.TryLock() {
		return nil, syscall.EWOULDBLOCK
	}
	select {
	case <-tx.closed:
		tx.mu.Unlock()
		return nil, os.ErrClosed
	default:
		return tx, nil
	}
}

// Validate binds subsequent operations to the physically checked and
// reauthorized record. Only recovery can validate an existing rollback intent.
func (t Transaction) Validate(ctx context.Context, policy PreparedPolicy, recovering bool) (Record, LayoutStatus, error) {
	tx, err := t.enter()
	if err != nil {
		return Record{}, 0, err
	}
	defer tx.mu.Unlock()
	return tx.validate(ctx, policy, recovering, "", "", nil)
}

// ValidateRollback refuses a mismatched pair before authenticating either side.
func (t Transaction) ValidateRollback(ctx context.Context, policy PreparedPolicy, from, to string, unavailable error) (Record, error) {
	tx, err := t.enter()
	if err != nil {
		return Record{}, err
	}
	defer tx.mu.Unlock()
	return tx.validateRollback(ctx, policy, from, to, unavailable)
}

func (tx *transactionState) validateRollback(ctx context.Context, policy PreparedPolicy, from, to string, unavailable error) (Record, error) {
	// A missing error binding must never turn a pair mismatch into success.
	if unavailable == nil {
		unavailable = ErrLayout
	}
	record, _, err := tx.validate(ctx, policy, false, from, to, &unavailable)
	return record, err
}

func (tx *transactionState) validate(ctx context.Context, policy PreparedPolicy, recovering bool, from, to string, unavailable *error) (Record, LayoutStatus, error) {
	if tx.versions != nil || tx.scratch != nil && !tx.scratch.published {
		return Record{}, 0, ErrLayout
	}
	tx.phase = unvalidated
	record, status, versions, err := tx.validateLayout(policy)
	if err != nil {
		return record, status, err
	}
	if status == Absent {
		if unavailable != nil {
			return record, 0, *unavailable
		}
		tx.phase = absent
		return record, status, nil
	}
	if err := func() (err error) {
		defer func() { err = errors.Join(err, versions.Close()) }()
		switch {
		case unavailable != nil && (status != Managed || record.Previous() == "" || from != record.Active() || to != record.Previous()):
			return *unavailable
		case record.RollbackPending() && !recovering:
			status = 0
			return ErrLayout
		}
		if err := ReauthorizeVersions(ctx, versions, policy, record, tx.errs); err != nil {
			status = 0
			return err
		}
		return nil
	}(); err != nil {
		return record, status, err
	}
	tx.record, tx.recovering = record, recovering
	switch {
	case unavailable != nil:
		tx.phase = rollbackAuthorized
	case status == Managed:
		tx.phase = managed
	case record.RollbackPending():
		tx.phase = rollbackRecovery
	case record.Active() == "":
		tx.phase = initialIntent
	default:
		tx.phase = updateIntent
	}
	return record, status, nil
}

func (tx *transactionState) validateLayout(policy PreparedPolicy) (_ Record, _ LayoutStatus, _ *os.File, err error) {
	var record Record
	cfg := tx.cfg
	if policy.Product != cfg.Product || policy.Executable != cfg.Executable || policy.AssetName == nil {
		return record, 0, nil, *tx.errs.InvalidConfig
	}
	if tx.home == nil {
		if err := RequireVacantEntry(tx.launcherParent, filepath.Base(cfg.Launcher)); err != nil {
			return record, 0, nil, fmt.Errorf("skeleupdate: launcher without Home: %w", errors.Join(ErrLayout, err))
		}
		return record, Absent, nil, nil
	}
	if err := CheckDirectory(cfg.Home, tx.home, tx.device); err != nil {
		return record, 0, nil, err
	}
	if err := ValidatePreparationEntry(filepath.Join(cfg.Home, "state"), os.ModeDir, 0700, tx.device); err != nil {
		return record, 0, nil, err
	}
	if err := ValidatePreparationEntry(filepath.Join(cfg.Home, "state", installationRecordName), 0, 0400, tx.device); err != nil {
		return record, 0, nil, err
	}
	// Preserve physical directory errors before inspection can classify the
	// layout as inconsistent. Authenticate relative to this same descriptor.
	versions, err := OpenWritableDirectory(filepath.Join(cfg.Home, "versions"), tx.device)
	if err != nil {
		return record, 0, nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, versions.Close())
		}
	}()
	status, record, err := Classify(cfg)
	if err != nil {
		return record, 0, nil, err
	}
	if status != Managed && status != RecoveryRequired {
		return record, 0, nil, ErrLayout
	}
	if !record.UsesBoundFormat() || record.Active() != "" && record.Pending() != "" &&
		semver.Compare(release.FullVersion(record.Pending()), release.FullVersion(record.Active())) <= 0 {
		return record, 0, nil, ErrLayout
	}
	return record, status, versions, nil
}
