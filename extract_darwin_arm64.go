package skeleupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	maxPreparedArchive = 32 << 20 // Compressed bytes retained for authentication.
	maxPreparedTar     = 32 << 20 // All decompressed bytes, including headers and padding.
	maxPreparedNotice  = 1 << 20
	maxPreparedNotices = 8
	preparedTarBlock   = 512
	preparedTarRecord  = 20 * preparedTarBlock
)

// extractPrepared borrows a private staging directory within withPreparationDir.
// The caller obtains artifact through downloadAuthenticated in the same operation,
// owns cleanup, and must not use staged output if extraction fails.
func extractPrepared(ctx context.Context, artifact AuthenticatedArtifact, dir, executable string, notices []string) error {
	_, err := extractPreparedSnapshot(ctx, artifact, dir, executable, notices)
	return err
}

func preparedPayloadNames(executable string, notices []string) (map[string]bool, error) {
	if len(notices) > maxPreparedNotices {
		return nil, ErrInvalidConfig
	}
	expected := make(map[string]bool, len(notices)+1) // true for the executable
	folded := make(map[string]bool, len(notices)+1)
	for i, name := range append([]string{executable}, notices...) {
		// Use the USTAR name field alone. Restrict to ASCII so case folding
		// catches filesystem aliases without depending on Unicode normalization.
		if len(name) > 100 || !validSegment(name) {
			return nil, ErrInvalidConfig
		}
		key := strings.ToLower(name)
		if folded[key] {
			return nil, ErrInvalidConfig
		}
		folded[key] = true
		expected[name] = i == 0
	}

	return expected, nil
}

// Return exactly the verified snapshot parsed into the staged files, not a
// second read of the mutable download path.
func extractPreparedSnapshot(ctx context.Context, artifact AuthenticatedArtifact, dir, executable string, notices []string) (_ []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	expected, err := preparedPayloadNames(executable, notices)
	if err != nil {
		return nil, err
	}
	snapshot, err := preparedArchiveSnapshot(ctx, artifact.Artifact())
	if err != nil {
		return nil, fmt.Errorf("snapshot preparation archive: %w", err)
	}
	files, err := readPreparedArchive(ctx, snapshot, expected)
	if err != nil {
		return nil, fmt.Errorf("read preparation archive: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	staging, err := os.OpenFile(dir, preparationDirFlags, 0)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, staging.Close()) }()
	for _, file := range files {
		if err := writePreparedFile(ctx, int(staging.Fd()), file); err != nil {
			return nil, fmt.Errorf("stage %q: %w", file.name, err)
		}
	}
	return snapshot, ctx.Err()
}

func preparedArchiveSnapshot(ctx context.Context, file DownloadedArtifact) (_ []byte, err error) {
	if file.Path == "" || file.Size <= 0 || file.SHA256 == "" {
		return nil, ErrInvalidConfig
	}
	if file.Size > maxPreparedArchive {
		return nil, ErrDownloadTooLarge
	}
	before, err := installationEntry(file.Path, 0)
	if err != nil {
		return nil, err
	}
	archive, err := os.OpenFile(file.Path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, archive.Close()) }()
	opened, err := archive.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(opened, before) {
		return nil, fmt.Errorf("archive identity changed: %w", ErrChecksumMismatch)
	}
	if opened.Size() != file.Size {
		return nil, ErrChecksumMismatch
	}

	// Read at most one byte past the authenticated size to detect growth.
	// Hash the same in-memory bytes that will be parsed; never reopen the path.
	data := make([]byte, file.Size+1)
	hash := sha256.New()
	n, err := io.ReadFull(io.TeeReader(preparedContextReader{ctx, archive}, hash), data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if int64(n) != file.Size || hex.EncodeToString(hash.Sum(nil)) != file.SHA256 {
		return nil, ErrChecksumMismatch
	}
	return data[:n], nil
}

type preparedFile struct {
	name string
	data []byte
	mode os.FileMode
}

func readPreparedArchive(ctx context.Context, data []byte, expected map[string]bool) ([]preparedFile, error) {
	// No optional gzip header fields: the release has no filename, extra
	// records, or comments. The standard reader handles DEFLATE and the CRC.
	if len(data) < 10 || data[3] != 0 {
		return nil, gzip.ErrHeader
	}
	source := bytes.NewReader(data) // ByteReader avoids read-ahead into a second member.
	gz, err := gzip.NewReader(source)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	gz.Multistream(false)
	stream := &io.LimitedReader{R: preparedContextReader{ctx, gz}, N: maxPreparedTar + 1}
	files := make([]preparedFile, 0, len(expected))
	var block [preparedTarBlock]byte
	for len(expected) > 0 {
		if _, err := io.ReadFull(stream, block[:]); err != nil {
			return nil, err
		}
		header, err := readPreparedHeader(block[:])
		if err != nil {
			return nil, err
		}
		executable, ok := expected[header.Name]
		if !ok {
			return nil, fmt.Errorf("unexpected or repeated file %q: %w", header.Name, tar.ErrHeader)
		}
		mode := os.FileMode(0600)
		if executable {
			if header.Mode != 0755 || header.Size == 0 {
				return nil, fmt.Errorf("invalid executable metadata for %q: %w", header.Name, tar.ErrHeader)
			}
			mode = 0700
		} else if header.Mode != 0644 || header.Size > maxPreparedNotice {
			return nil, fmt.Errorf("invalid notice metadata for %q: %w", header.Name, tar.ErrHeader)
		}
		padding := (preparedTarBlock - header.Size%preparedTarBlock) % preparedTarBlock
		if header.Size+padding+2*preparedTarBlock >= stream.N {
			return nil, ErrDownloadTooLarge
		}
		body := make([]byte, header.Size)
		if _, err := io.ReadFull(stream, body); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(stream, block[:padding]); err != nil {
			return nil, err
		}
		if !preparedZero(block[:padding]) {
			return nil, fmt.Errorf("nonzero tar entry padding: %w", tar.ErrHeader)
		}
		files = append(files, preparedFile{name: header.Name, data: body, mode: mode})
		delete(expected, header.Name)
	}

	// Require two end blocks and permit only the zero fill needed to finish
	// an optional 10 KiB tar record. Read to gzip EOF to validate its trailer.
	const endSize = 2 * preparedTarBlock
	tail, err := io.ReadAll(io.LimitReader(stream, preparedTarRecord+preparedTarBlock+1))
	if err != nil {
		return nil, err
	}
	if stream.N == 0 {
		return nil, ErrDownloadTooLarge
	}
	if len(tail) < endSize || len(tail)-endSize >= preparedTarRecord || !preparedZero(tail) ||
		len(tail) != endSize && (maxPreparedTar+1-stream.N)%preparedTarRecord != 0 || source.Len() != 0 {
		return nil, fmt.Errorf("invalid archive terminator or trailing data: %w", tar.ErrHeader)
	}
	return files, nil
}

func readPreparedHeader(block []byte) (*tar.Header, error) {
	// Inspect the raw type before archive/tar can consume hidden PAX or GNU
	// extensions. For this flat format, the link, owner names, prefix, and
	// reserved bytes must all be empty, including bytes after any NUL.
	name, _, _ := bytes.Cut(block[:100], []byte{0})
	if !validSegment(string(name)) || !preparedZero(block[len(name):100]) ||
		block[156] != tar.TypeReg || !preparedZero(block[157:257]) || string(block[257:265]) != "ustar\x0000" ||
		!preparedZero(block[265:329]) || !preparedZero(block[345:]) {
		return nil, tar.ErrHeader
	}
	// The standard reader checks numeric values and the header checksum, but
	// accepts non-USTAR encodings and can ignore bytes after an embedded NUL.
	// Only the two device fields can be empty in a regular-file header.
	const deviceFieldsOffset = 329
	for _, span := range [][2]int{
		{100, 108}, {108, 116}, {116, 124}, {124, 136},
		{136, 148}, {148, 156}, {deviceFieldsOffset, 337}, {337, 345},
	} {
		field := block[span[0]:span[1]]
		if last := field[len(field)-1]; last != 0 && last != ' ' {
			return nil, tar.ErrHeader
		}
		digits := bytes.TrimLeft(bytes.TrimRight(field, " \x00"), " ")
		if len(digits) == 0 && span[0] < deviceFieldsOffset {
			return nil, tar.ErrHeader
		}
		for _, b := range digits {
			if b < '0' || b > '7' {
				return nil, tar.ErrHeader
			}
		}
	}
	h, err := tar.NewReader(bytes.NewReader(block)).Next()
	if err != nil {
		return nil, err
	}
	if h.Size < 0 || h.Uid != 0 || h.Gid != 0 || h.Devmajor != 0 || h.Devminor != 0 {
		return nil, tar.ErrHeader
	}
	return h, nil
}

func preparedZero(data []byte) bool {
	for _, b := range data {
		if b != 0 {
			return false
		}
	}
	return true
}

func writePreparedFile(ctx context.Context, dir int, file preparedFile) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	fd, err := unix.Openat(dir, file.name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	out := os.NewFile(uintptr(fd), file.name)
	defer func() { err = errors.Join(err, out.Close()) }()
	if _, err := io.Copy(out, preparedContextReader{ctx, bytes.NewReader(file.data)}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return out.Chmod(file.mode)
}

type preparedContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r preparedContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p[:min(len(p), 32<<10)])
}
