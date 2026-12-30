package install

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/pablobernardo/skeleupdate/internal/archive"
	"github.com/pablobernardo/skeleupdate/internal/download"
	"golang.org/x/sys/unix"
)

// preparedPayloadNames validates the executable and notice names for extraction.
// errs must bind the root sentinel pointers.
func preparedPayloadNames(executable string, notices []string, errs download.Errors) (map[string]bool, error) {
	expected := archive.PayloadNames(executable, notices)
	if expected == nil {
		return nil, *errs.InvalidConfig
	}
	return expected, nil
}

// ExtractPreparedSnapshot returns exactly the verified snapshot parsed into the
// staged files, not a second read of the mutable download path. The artifact
// must already have been authenticated, and errs must bind the root sentinel
// pointers.
func ExtractPreparedSnapshot(ctx context.Context, artifact download.Artifact, dir, executable string, notices []string, errs download.Errors) (_ []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	expected, err := preparedPayloadNames(executable, notices, errs)
	if err != nil {
		return nil, err
	}
	snapshot, err := preparedArchiveSnapshot(ctx, artifact, errs)
	if err != nil {
		return nil, fmt.Errorf("snapshot preparation archive: %w", err)
	}
	files, err := readPreparedArchive(ctx, snapshot, expected, errs)
	if err != nil {
		return nil, fmt.Errorf("read preparation archive: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	staging, err := os.OpenFile(dir, PreparationDirFlags, 0)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, staging.Close()) }()
	for _, file := range files {
		if err := writePreparedFile(ctx, int(staging.Fd()), file); err != nil {
			return nil, fmt.Errorf("stage %q: %w", file.Name, err)
		}
	}
	return snapshot, ctx.Err()
}

func preparedArchiveSnapshot(ctx context.Context, file download.Artifact, errs download.Errors) (_ []byte, err error) {
	if file.Path == "" || file.Size <= 0 || file.SHA256 == "" {
		return nil, *errs.InvalidConfig
	}
	if file.Size > archive.MaxCompressedBytes {
		return nil, *errs.DownloadTooLarge
	}
	before, err := Entry(file.Path, 0)
	if err != nil {
		return nil, err
	}
	source, err := os.OpenFile(file.Path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	opened, err := source.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(opened, before) {
		return nil, fmt.Errorf("archive identity changed: %w", *errs.ChecksumMismatch)
	}
	if opened.Size() != file.Size {
		return nil, *errs.ChecksumMismatch
	}

	// Read at most one byte past the authenticated size to detect growth.
	// Hash the same in-memory bytes that will be parsed; never reopen the path.
	data := make([]byte, file.Size+1)
	hash := sha256.New()
	n, err := io.ReadFull(io.TeeReader(archive.WithContext(ctx, source), hash), data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if int64(n) != file.Size || hex.EncodeToString(hash.Sum(nil)) != file.SHA256 {
		return nil, *errs.ChecksumMismatch
	}
	return data[:n], nil
}

// readPreparedArchive parses a snapshot and maps archive size rejection to the download sentinel.
// errs must bind the root sentinel pointers.
func readPreparedArchive(ctx context.Context, data []byte, expected map[string]bool, errs download.Errors) ([]archive.File, error) {
	files, err := archive.Read(ctx, data, expected)
	if err == archive.ErrTooLarge {
		return nil, *errs.DownloadTooLarge
	}
	return files, err
}

// writePreparedFile creates a new file under the staging directory descriptor.
func writePreparedFile(ctx context.Context, dir int, file archive.File) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	fd, err := unix.Openat(dir, file.Name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	out := os.NewFile(uintptr(fd), file.Name)
	defer func() { err = errors.Join(err, out.Close()) }()
	if _, err := io.Copy(out, archive.WithContext(ctx, bytes.NewReader(file.Data))); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return out.Chmod(file.Mode)
}
