package install

import (
	"bufio"
	"context"
	"debug/macho"
	"encoding/binary"
	"errors"
	"io"

	"github.com/pablobernardo/skeleupdate/internal/archive"
)

// ErrPreparedExecutable reports an incompatible or malformed prepared executable.
var ErrPreparedExecutable = errors.New("skeleupdate: invalid prepared Darwin ARM64 executable")

// ValidatePreparedMachO reads only the fixed header and bounded load-command framing. Do not have a
// general Mach-O parser interpret sections, offsets or symbols from these bytes.
func ValidatePreparedMachO(ctx context.Context, body io.Reader, length int64) error {
	const (
		headerSize       = 32
		commandHeader    = 8
		buildVersionSize = 24
		lcBuildVersion   = 0x32
		platformMacOS    = 1
		cpuSubtypeAll    = 0 // CPU_SUBTYPE_ARM64_ALL
	)
	if length < headerSize || length > archive.MaxTarBytes {
		return ErrPreparedExecutable
	}
	r := bufio.NewReader(archive.WithContext(ctx, body))
	var raw [headerSize]byte
	word := binary.LittleEndian.Uint32
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return err
	}
	if word(raw[:]) != macho.Magic64 || word(raw[4:]) != uint32(macho.CpuArm64) ||
		word(raw[8:]) != cpuSubtypeAll || word(raw[12:]) != uint32(macho.TypeExec) {
		return ErrPreparedExecutable
	}
	commands, remaining := int64(word(raw[16:])), int64(word(raw[20:]))
	if remaining > length-headerSize || commands > remaining/commandHeader {
		return ErrPreparedExecutable
	}

	macOS := false
	for range commands {
		if remaining < commandHeader {
			return ErrPreparedExecutable
		}
		if _, err := io.ReadFull(r, raw[:commandHeader]); err != nil {
			return err
		}
		command, size := word(raw[:]), int64(word(raw[4:]))
		if size < commandHeader || size%8 != 0 || size > remaining {
			return ErrPreparedExecutable
		}
		remaining -= size
		unread := size - commandHeader
		switch command {
		case lcBuildVersion:
			if macOS || size < buildVersionSize {
				return ErrPreparedExecutable
			}
			const buildBody = buildVersionSize - commandHeader
			if _, err := io.ReadFull(r, raw[:buildBody]); err != nil {
				return err
			}
			// Each build-tool entry consists of two uint32s. An exact
			// length rejects truncated or ambiguously framed declarations.
			if word(raw[:]) != platformMacOS || size != buildVersionSize+8*int64(word(raw[12:])) {
				return ErrPreparedExecutable
			}
			macOS = true
			unread -= buildBody
		case 0x24, 0x25, 0x2f, 0x30: // Legacy LC_VERSION_MIN_* platform declarations.
			return ErrPreparedExecutable
		}
		if _, err := r.Discard(int(unread)); err != nil {
			return err
		}
	}
	if !macOS || remaining != 0 {
		return ErrPreparedExecutable
	}
	return nil
}
