// Package archive parses the restricted gzip/USTAR format used for managed payloads.
package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/pablobernardo/skeleupdate/internal/release"
)

const (
	MaxCompressedBytes = 32 << 20 // Compressed bytes retained for authentication.
	MaxTarBytes        = 32 << 20 // All decompressed bytes, including headers and padding.
	maxNoticeBytes     = 1 << 20
	maxNotices         = 8
	tarBlock           = 512
	tarRecord          = 20 * tarBlock
)

// ErrTooLarge reports that the decompressed archive exceeds MaxTarBytes.
var ErrTooLarge = errors.New("decompressed archive too large")

// PayloadNames validates flat USTAR names and returns a fresh map, or nil on
// invalid input. The executable is the one name mapped to true.
func PayloadNames(executable string, notices []string) map[string]bool {
	if len(notices) > maxNotices {
		return nil
	}
	expected := make(map[string]bool, len(notices)+1) // true for the executable
	folded := make(map[string]bool, len(notices)+1)
	for i, name := range append([]string{executable}, notices...) {
		// Use the USTAR name field alone. Restrict to ASCII so case folding
		// catches filesystem aliases without depending on Unicode normalization.
		if len(name) > 100 || !release.ValidSegment(name) {
			return nil
		}
		key := strings.ToLower(name)
		if folded[key] {
			return nil
		}
		folded[key] = true
		expected[name] = i == 0
	}

	return expected
}

// File is one parsed payload, with its private installation mode.
type File struct {
	Name string
	Data []byte
	Mode fs.FileMode
}

// Read parses one restricted gzip/USTAR snapshot in archive order.
// It consumes entries from the expected map returned by PayloadNames.
func Read(ctx context.Context, data []byte, expected map[string]bool) ([]File, error) {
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
	stream := &io.LimitedReader{R: WithContext(ctx, gz), N: MaxTarBytes + 1}
	files := make([]File, 0, len(expected))
	var block [tarBlock]byte
	for len(expected) > 0 {
		if _, err := io.ReadFull(stream, block[:]); err != nil {
			return nil, err
		}
		header, err := readHeader(block[:])
		if err != nil {
			return nil, err
		}
		executable, ok := expected[header.Name]
		if !ok {
			return nil, fmt.Errorf("unexpected or repeated file %q: %w", header.Name, tar.ErrHeader)
		}
		mode := fs.FileMode(0600)
		if executable {
			if header.Mode != 0755 || header.Size == 0 {
				return nil, fmt.Errorf("invalid executable metadata for %q: %w", header.Name, tar.ErrHeader)
			}
			mode = 0700
		} else if header.Mode != 0644 || header.Size > maxNoticeBytes {
			return nil, fmt.Errorf("invalid notice metadata for %q: %w", header.Name, tar.ErrHeader)
		}
		padding := (tarBlock - header.Size%tarBlock) % tarBlock
		if header.Size+padding+2*tarBlock >= stream.N {
			return nil, ErrTooLarge
		}
		body := make([]byte, header.Size)
		if _, err := io.ReadFull(stream, body); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(stream, block[:padding]); err != nil {
			return nil, err
		}
		if !allZero(block[:padding]) {
			return nil, fmt.Errorf("nonzero tar entry padding: %w", tar.ErrHeader)
		}
		files = append(files, File{Name: header.Name, Data: body, Mode: mode})
		delete(expected, header.Name)
	}

	// Require two end blocks and permit only the zero fill needed to finish
	// an optional 10 KiB tar record. Read to gzip EOF to validate its trailer.
	const endSize = 2 * tarBlock
	tail, err := io.ReadAll(io.LimitReader(stream, tarRecord+tarBlock+1))
	if err != nil {
		return nil, err
	}
	if stream.N == 0 {
		return nil, ErrTooLarge
	}
	if len(tail) < endSize || len(tail)-endSize >= tarRecord || !allZero(tail) ||
		len(tail) != endSize && (MaxTarBytes+1-stream.N)%tarRecord != 0 || source.Len() != 0 {
		return nil, fmt.Errorf("invalid archive terminator or trailing data: %w", tar.ErrHeader)
	}
	return files, nil
}

func readHeader(block []byte) (*tar.Header, error) {
	// Inspect the raw type before archive/tar can consume hidden PAX or GNU
	// extensions. For this flat format, the link, owner names, prefix, and
	// reserved bytes must all be empty, including bytes after any NUL.
	name, _, _ := bytes.Cut(block[:100], []byte{0})
	if !release.ValidSegment(string(name)) || !allZero(block[len(name):100]) ||
		block[156] != tar.TypeReg || !allZero(block[157:257]) || string(block[257:265]) != "ustar\x0000" ||
		!allZero(block[265:329]) || !allZero(block[345:]) {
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

func allZero(data []byte) bool {
	for _, b := range data {
		if b != 0 {
			return false
		}
	}
	return true
}

// WithContext checks cancellation between reads and caps the size of each read.
func WithContext(ctx context.Context, r io.Reader) io.Reader {
	return contextReader{ctx, r}
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p[:min(len(p), 32<<10)])
}
