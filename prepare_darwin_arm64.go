package skeleupdate

import (
	"bufio"
	"context"
	"debug/macho"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
)

var errPreparedExecutable = errors.New("skeleupdate: invalid prepared Darwin ARM64 executable")

// withPreparedVersion lends only the validated payload to a trusted callback.
// The callback must finish all use synchronously, without publishing or retaining
// any paths. Both configurations and the naming function come from the consumer,
// not the installation record or release metadata.
func withPreparedVersion(ctx context.Context, installation InspectConfig, release AuthenticatedDownloadConfig,
	assetName func(tag, platform string) string, notices []string, transport http.RoundTripper, use func(string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if use == nil || assetName == nil || release.Product != installation.Product ||
		release.AssetName != assetName(release.Tag, "darwin_arm64") {
		return ErrInvalidConfig
	}
	if release.MaxBytes == 0 || release.MaxBytes > maxPreparedArchive {
		release.MaxBytes = maxPreparedArchive
	}
	return withPreparationDir(installation, func(dir string) error {
		archive, err := downloadAuthenticated(ctx, release, transport, dir)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		payload := filepath.Join(dir, "payload")
		if err := os.Mkdir(payload, 0700); err != nil {
			return err
		}
		if err := extractPrepared(ctx, archive, payload, installation.Executable, notices); err != nil {
			return err
		}
		if err := validatePreparedExecutable(ctx, filepath.Join(payload, installation.Executable)); err != nil {
			return fmt.Errorf("validate prepared executable: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return use(payload)
	})
}

// Read only the fixed header and bounded load-command framing. Do not have a
// general Mach-O parser interpret sections, offsets or symbols from these bytes.
func validatePreparedExecutable(ctx context.Context, path string) (err error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errPreparedExecutable
	}
	return validatePreparedMachO(ctx, f, info.Size())
}

func validatePreparedMachO(ctx context.Context, body io.Reader, length int64) error {
	const (
		headerSize       = 32
		commandHeader    = 8
		buildVersionSize = 24
		lcBuildVersion   = 0x32
		platformMacOS    = 1
		cpuSubtypeAll    = 0 // CPU_SUBTYPE_ARM64_ALL
	)
	if length < headerSize || length > maxPreparedTar {
		return errPreparedExecutable
	}
	r := bufio.NewReader(preparedContextReader{ctx, body})
	var raw [headerSize]byte
	word := binary.LittleEndian.Uint32
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return err
	}
	if word(raw[:]) != macho.Magic64 || word(raw[4:]) != uint32(macho.CpuArm64) ||
		word(raw[8:]) != cpuSubtypeAll || word(raw[12:]) != uint32(macho.TypeExec) {
		return errPreparedExecutable
	}
	commands, remaining := int64(word(raw[16:])), int64(word(raw[20:]))
	if remaining > length-headerSize || commands > remaining/commandHeader {
		return errPreparedExecutable
	}

	macOS := false
	for range commands {
		if remaining < commandHeader {
			return errPreparedExecutable
		}
		if _, err := io.ReadFull(r, raw[:commandHeader]); err != nil {
			return err
		}
		command, size := word(raw[:]), int64(word(raw[4:]))
		if size < commandHeader || size%8 != 0 || size > remaining {
			return errPreparedExecutable
		}
		remaining -= size
		unread := size - commandHeader
		switch command {
		case lcBuildVersion:
			if macOS || size < buildVersionSize {
				return errPreparedExecutable
			}
			const buildBody = buildVersionSize - commandHeader
			if _, err := io.ReadFull(r, raw[:buildBody]); err != nil {
				return err
			}
			// Each build-tool entry consists of two uint32s. An exact
			// length rejects truncated or ambiguously framed declarations.
			if word(raw[:]) != platformMacOS || size != buildVersionSize+8*int64(word(raw[12:])) {
				return errPreparedExecutable
			}
			macOS = true
			unread -= buildBody
		case 0x24, 0x25, 0x2f, 0x30: // Legacy LC_VERSION_MIN_* platform declarations.
			return errPreparedExecutable
		}
		if _, err := r.Discard(int(unread)); err != nil {
			return err
		}
	}
	if !macOS || remaining != 0 {
		return errPreparedExecutable
	}
	return nil
}
