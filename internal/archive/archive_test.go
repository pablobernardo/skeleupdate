package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"strings"
	"testing"
)

func TestPayloadNames(t *testing.T) {
	longest := strings.Repeat("a", 100)
	notices := []string{"A", "B", "C", "D", "E", "F", "G", "H"}
	want := map[string]bool{longest: true, "A": false, "B": false, "C": false, "D": false, "E": false, "F": false, "G": false, "H": false}
	if got := PayloadNames(longest, notices); !maps.Equal(got, want) {
		t.Fatalf("names = %v; want %v", got, want)
	}
	for _, tc := range []struct {
		name, exe string
		notices   []string
	}{
		{"too many notices", "demo", append(notices, "I")},
		{"name too long", longest + "a", nil},
		{"traversal", "demo", []string{"../LICENSE"}},
		{"non-ASCII", "démo", nil},
		{"case alias", "demo", []string{"DEMO"}},
		{"duplicate", "demo", []string{"LICENSE", "LICENSE"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := PayloadNames(tc.exe, tc.notices); got != nil {
				t.Fatalf("accepted invalid names: %v", got)
			}
		})
	}
}

func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestRead(t *testing.T) {
	var raw bytes.Buffer
	w := tar.NewWriter(&raw)
	for _, h := range []*tar.Header{
		{Name: "LICENSE", Mode: 0644, Format: tar.FormatUSTAR},
		{Name: "demo", Mode: 0755, Size: 1, Format: tar.FormatUSTAR},
	} {
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	good := gzipBytes(t, raw.Bytes())
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"two end blocks", good},
		{"zero-filled record", gzipBytes(t, append(bytes.Clone(raw.Bytes()), make([]byte, 10240-raw.Len())...))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := Read(t.Context(), tc.data, PayloadNames("demo", []string{"LICENSE"}))
			want := []File{{Name: "LICENSE", Data: []byte{}, Mode: 0600}, {Name: "demo", Data: []byte("x"), Mode: 0700}}
			if err != nil || !reflect.DeepEqual(files, want) {
				t.Fatalf("Read = %#v, %v; want %#v", files, err, want)
			}
		})
	}
	badHeader := bytes.Clone(good)
	badHeader[3] = 0x08 // Optional gzip name is not allowed.
	badCRC := bytes.Clone(good)
	badCRC[len(badCRC)-8] ^= 1
	badPadding := bytes.Clone(raw.Bytes())
	badPadding[1025] = 1
	patchHeader := func(at int, value byte) []byte {
		data := bytes.Clone(raw.Bytes())
		data[at] = value
		copy(data[148:156], "        ")
		sum := 0
		for _, b := range data[:512] {
			sum += int(b)
		}
		copy(data[148:156], fmt.Sprintf("%06o\x00 ", sum))
		return gzipBytes(t, data)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		data []byte
		want error
	}{
		{"optional gzip header", t.Context(), badHeader, gzip.ErrHeader},
		{"extra gzip member", t.Context(), append(bytes.Clone(good), good...), tar.ErrHeader},
		{"bad gzip CRC", t.Context(), badCRC, gzip.ErrChecksum},
		{"truncated gzip trailer", t.Context(), good[:len(good)-1], io.ErrUnexpectedEOF},
		{"missing notice", t.Context(), gzipBytes(t, raw.Bytes()[512:]), tar.ErrHeader},
		{"hidden name suffix", t.Context(), patchHeader(40, 'x'), tar.ErrHeader},
		{"PAX header type", t.Context(), patchHeader(156, tar.TypeXHeader), tar.ErrHeader},
		{"nonzero body padding", t.Context(), gzipBytes(t, badPadding), tar.ErrHeader},
		{"single end block", t.Context(), gzipBytes(t, raw.Bytes()[:raw.Len()-512]), tar.ErrHeader},
		{"cancellation on read", canceled, good, context.Canceled},
		{"gzip header checked before read", canceled, badHeader, gzip.ErrHeader},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := Read(tc.ctx, tc.data, PayloadNames("demo", []string{"LICENSE"}))
			if files != nil || !errors.Is(err, tc.want) {
				t.Fatalf("Read = %v, %v; want nil, %v", files, err, tc.want)
			}
		})
	}
}

func TestReadChecksLimitsBeforeBody(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		size, mode int64
		want       error
	}{
		{"notice at limit", "LICENSE", 1 << 20, 0644, io.EOF},
		{"notice over limit", "LICENSE", 1<<20 + 1, 0644, tar.ErrHeader},
		{"tar at limit", "demo", (32 << 20) - 1536, 0755, io.EOF},
		{"tar over limit with padding", "demo", (32 << 20) - 1535, 0755, ErrTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Write only the header to distinguish size rejection from a missing body.
			var raw bytes.Buffer
			if err := tar.NewWriter(&raw).WriteHeader(&tar.Header{Name: tc.file, Mode: tc.mode, Size: tc.size, Format: tar.FormatUSTAR}); err != nil {
				t.Fatal(err)
			}
			files, err := Read(t.Context(), gzipBytes(t, raw.Bytes()), PayloadNames("demo", []string{"LICENSE"}))
			if files != nil || !errors.Is(err, tc.want) {
				t.Fatalf("Read = %v, %v; want nil, %v", files, err, tc.want)
			}
		})
	}
}
