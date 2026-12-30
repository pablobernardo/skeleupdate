//go:build darwin || linux

package skeleupdate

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

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/release"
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

// The existing private preparation path still accepts only its legacy format.
// Schema 2 inspection does not opt a layout into any write path.
func readInstallationRecord(cfg InspectConfig) (installationRecord, error) {
	state, err := readInspectionRecord(cfg)
	if err == nil && state.Schema != 1 {
		return installationRecord{}, installation.ErrLayout
	}
	return state, err
}

func readInspectionRecord(cfg InspectConfig) (installationRecord, error) {
	var state installationRecord
	dir := filepath.Join(cfg.Home, "state")
	if _, err := installation.Entry(dir, os.ModeDir); err != nil {
		return state, err
	}
	path := filepath.Join(dir, "installation.json")
	info, err := installation.Entry(path, 0)
	if err != nil {
		return state, err
	}
	// Do not follow a replacement symlink or wait for a FIFO writer.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return state, err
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
		return state, err
	}
	if len(data) > installationRecordLimit || json.Unmarshal(data, &state) != nil || !state.validFor(cfg) {
		return state, installation.ErrLayout
	}
	// Reject alternative spellings, unknown or duplicate keys, and null fields.
	canonical, _ := json.Marshal(state) // All fields have scalar JSON types.
	if !bytes.Equal(data, canonical) {
		return state, installation.ErrLayout
	}
	return state, nil
}

func (state installationRecord) usesBoundFormat() bool {
	return state.Schema == 2
}

func (state installationRecord) validFor(cfg InspectConfig) bool {
	if state.Product != cfg.Product ||
		state.Pending != "" && (!installationTag(state.Pending) || strings.EqualFold(state.Active, state.Pending)) {
		return false
	}

	switch {
	case state.Schema == 1:
		return state.Home == "" && state.Launcher == "" && state.Executable == "" &&
			state.Previous == "" && !state.Rollback && installationTag(state.Active)
	case state.usesBoundFormat():
		if state.Home != cfg.Home || state.Launcher != cfg.Launcher || state.Executable != cfg.Executable {
			return false
		}
		if state.Rollback && (state.Active == "" || state.Previous == "" || state.Pending != "") {
			return false
		}
		if state.Active == "" {
			return state.Pending != "" && state.Previous == ""
		}
		return installationTag(state.Active) && (state.Previous == "" ||
			installationTag(state.Previous) && !strings.EqualFold(state.Previous, state.Active) &&
				!strings.EqualFold(state.Previous, state.Pending))
	default:
		return false
	}
}

func installationTag(tag string) bool {
	return len(tag) <= 255 && release.FullVersion(tag) != ""
}
