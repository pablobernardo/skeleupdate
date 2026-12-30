//go:build darwin || linux

package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const installationRecordLimit = 4096

type installationRecord struct {
	Schema     int    `json:"schema"`
	Product    string `json:"product"`
	Home       string `json:"home,omitempty"`
	Launcher   string `json:"launcher,omitempty"`
	Executable string `json:"executable,omitempty"`
	Active     string `json:"active"`
	Previous   string `json:"previous,omitempty"`
	Pending    string `json:"pending,omitempty"`
	Rollback   bool   `json:"rollback,omitempty"`
}

// Layout binds a record to the configured installation and launcher.
type Layout struct {
	Product    string
	Executable string
	Home       string
	Launcher   string
}

// Record is a comparable snapshot. Its zero value is not a storage record.
type Record struct{ wire installationRecord }

func (r Record) Active() string        { return r.wire.Active }
func (r Record) Previous() string      { return r.wire.Previous }
func (r Record) Pending() string       { return r.wire.Pending }
func (r Record) RollbackPending() bool { return r.wire.Rollback }
func (r Record) UsesBoundFormat() bool { return r.wire.Schema == 2 }

// readRecord reads and validates the canonical record without authorizing writes.
func readRecord(cfg Layout) (Record, error) {
	var state installationRecord
	dir := filepath.Join(cfg.Home, "state")
	if _, err := Entry(dir, os.ModeDir); err != nil {
		return Record{}, err
	}
	path := filepath.Join(dir, "installation.json")
	info, err := Entry(path, 0)
	if err != nil {
		return Record{}, err
	}
	// Do not follow a replacement symlink or wait for a FIFO writer.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Record{}, err
	}
	opened, err := f.Stat()
	if err == nil && (!opened.Mode().IsRegular() || !os.SameFile(opened, info)) {
		err = fmt.Errorf("skeleupdate: installation record changed during inspection: %q", path)
	}
	var data []byte
	if err == nil {
		data, err = io.ReadAll(io.LimitReader(f, installationRecordLimit+1))
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return Record{}, err
	}
	if len(data) > installationRecordLimit || json.Unmarshal(data, &state) != nil || !state.validFor(cfg) {
		return Record{}, ErrLayout
	}
	// Reject alternative spellings, unknown or duplicate keys, and null fields.
	canonical, _ := json.Marshal(state) // All fields have scalar JSON types.
	if !bytes.Equal(data, canonical) {
		return Record{}, ErrLayout
	}
	return Record{wire: state}, nil
}

func (state installationRecord) validFor(cfg Layout) bool {
	if state.Product != cfg.Product ||
		state.Pending != "" && (!InstallationTag(state.Pending) || strings.EqualFold(state.Active, state.Pending)) {
		return false
	}

	switch {
	case state.Schema == 1:
		return state.Home == "" && state.Launcher == "" && state.Executable == "" &&
			state.Previous == "" && !state.Rollback && InstallationTag(state.Active)
	case state.Schema == 2:
		if state.Home != cfg.Home || state.Launcher != cfg.Launcher || state.Executable != cfg.Executable {
			return false
		}
		if state.Rollback && (state.Active == "" || state.Previous == "" || state.Pending != "") {
			return false
		}
		if state.Active == "" {
			return state.Pending != "" && state.Previous == ""
		}
		return InstallationTag(state.Active) && (state.Previous == "" ||
			InstallationTag(state.Previous) && !strings.EqualFold(state.Previous, state.Active) &&
				!strings.EqualFold(state.Previous, state.Pending))
	default:
		return false
	}
}

// EncodeForStorage validates before encoding and applies the same limit as the
// reader. It does not open or write anything.
func (r Record) EncodeForStorage(cfg Layout, invalidConfig *error) ([]byte, error) {
	if !r.UsesBoundFormat() || !r.wire.validFor(cfg) {
		return nil, ErrLayout
	}
	data, err := json.Marshal(r.wire)
	if err != nil {
		return nil, err
	}
	if len(data) > installationRecordLimit {
		return nil, fmt.Errorf("skeleupdate: installation record exceeds %d bytes: %w", installationRecordLimit, *invalidConfig)
	}
	return data, nil
}

// Transitions return a new value (or the invalid zero value). The caller
// checks storage eligibility at the original write boundary.
func InitialPending(cfg Layout, tag string) Record {
	r := Record{wire: installationRecord{
		Schema: 2, Product: cfg.Product, Home: cfg.Home, Launcher: cfg.Launcher, Executable: cfg.Executable, Pending: tag,
	}}
	return r.checked()
}

func (r Record) BeginUpdate(tag string) Record {
	if !r.confirmed() || tag == "" {
		return Record{}
	}
	r.wire.Pending = tag
	return r.checked()
}

func (r Record) beginRollback() Record {
	if !r.confirmed() || r.Previous() == "" {
		return Record{}
	}
	r.wire.Rollback = true
	return r
}

func (r Record) CancelIntent() Record {
	if !r.hasIntent() || r.Active() == "" {
		return Record{}
	}
	r.wire.Pending, r.wire.Rollback = "", false
	return r
}

func (r Record) confirmIntent() Record {
	if !r.hasIntent() {
		return Record{}
	}
	if r.RollbackPending() {
		r.wire.Active, r.wire.Previous, r.wire.Rollback = r.wire.Previous, r.wire.Active, false
	} else {
		r.wire.Previous, r.wire.Active, r.wire.Pending = r.wire.Active, r.wire.Pending, ""
	}
	return r
}

func (r Record) confirmed() bool {
	return r.UsesBoundFormat() && r.Active() != "" && r.Pending() == "" && !r.RollbackPending()
}

func (r Record) hasIntent() bool {
	return r.UsesBoundFormat() && (r.Pending() != "" || r.RollbackPending())
}

func (r Record) checked() Record {
	w := r.wire
	if !w.validFor(Layout{Product: w.Product, Home: w.Home, Launcher: w.Launcher, Executable: w.Executable}) {
		return Record{}
	}
	return r
}
