package install

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/download"
	"github.com/pablobernardo/skeleupdate/internal/testfixture"
)

var (
	errExtractInvalidConfig    = errors.New("extract test: invalid config")
	errExtractChecksumMismatch = errors.New("extract test: checksum mismatch")
	errExtractDownloadTooLarge = errors.New("extract test: download too large")

	extractTestErrors = download.Errors{
		InvalidConfig:    &errExtractInvalidConfig,
		ChecksumMismatch: &errExtractChecksumMismatch,
		DownloadTooLarge: &errExtractDownloadTooLarge,
	}
)

func preparedFixture(t *testing.T, archive []byte) (download.Artifact, string) {
	t.Helper()
	workspace := t.TempDir()
	path := filepath.Join(workspace, "archive")
	if err := os.WriteFile(path, archive, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(workspace, "staged")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return download.Artifact{
		Path: path, Size: int64(len(archive)), SHA256: fmt.Sprintf("%x", sha256.Sum256(archive)),
	}, dir
}

// updatePreparedTestChecksum repairs the USTAR checksum after editing raw fields.
func updatePreparedTestChecksum(header []byte) {
	copy(header[148:156], "        ")
	sum := 0
	for _, c := range header[:512] {
		sum += int(c)
	}
	copy(header[148:156], fmt.Sprintf("%06o\x00 ", sum))
}

func TestExtractPreparedSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []testfixture.PreparedEntry
		notices []string
		padded  bool
	}{
		{"SkeleFoo release layout", testfixture.SkeleFooEntries(), []string{"LICENSE", "LICENSE-TEMPLATES", "THIRD_PARTY_NOTICES"}, false},
		{"consumer names and Python-style padded tar record", []testfixture.PreparedEntry{
			{Header: tar.Header{Name: "other", Mode: 0755}, Body: "not a binary"},
			{Header: tar.Header{Name: "COPYING", Mode: 0644}, Body: "terms"},
		}, []string{"COPYING"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := testfixture.PreparedTar(t, tc.entries)
			if tc.padded {
				// Python USTAR leaves the device fields empty for regular files.
				clear(data[329:345])
				updatePreparedTestChecksum(data[:512])
				data = append(data, make([]byte, 10240-len(data))...)
			}
			gz := testfixture.PreparedGzip(t, data)
			artifact, dir := preparedFixture(t, gz)
			snapshot, err := extractPreparedSnapshot(t.Context(), artifact, dir, tc.entries[0].Header.Name, tc.notices, extractTestErrors)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(snapshot, gz) {
				t.Fatal("extraction did not return the exact authenticated bytes for evidence")
			}
			var names []string
			for i, entry := range tc.entries {
				name := entry.Header.Name
				names = append(names, name)
				path := filepath.Join(dir, name)
				info, err := os.Lstat(path)
				if err != nil {
					t.Fatal(err)
				}
				mode := os.FileMode(0600)
				if i == 0 {
					mode = 0700
				}
				if info.Mode() != mode {
					t.Errorf("%q mode = %v; want regular %#o", name, info.Mode(), mode)
				}
				body, err := os.ReadFile(path)
				if err != nil || string(body) != entry.Body {
					t.Errorf("%q contents = %q, %v; want %q", name, body, err, entry.Body)
				}
			}
			slices.Sort(names)
			testfixture.AssertPreparedNames(t, dir, names...)
			read, err := os.ReadFile(artifact.Path)
			if err != nil || !bytes.Equal(read, gz) {
				t.Fatal("extraction did not preserve the source archive", err)
			}
		})
	}
}

func TestExtractPreparedRejectsInputsAndCollisions(t *testing.T) {
	good := testfixture.PreparedGzip(t, testfixture.PreparedTar(t, testfixture.SkeleFooEntries()[:1]))
	for _, tc := range []struct {
		name string
		exe  string
		more []string
	}{
		{"reserved dot", ".", nil},
		{"reserved parent", "skelefoo", []string{".."}},
		{"empty", "", nil},
		{"nested", "a/b", nil},
		{"backslash", "a\\b", nil},
		{"non-ASCII", "café", nil},
		{"too long", strings.Repeat("a", 101), nil},
		{"duplicate", "skelefoo", []string{"LICENSE", "LICENSE"}},
		{"case collision", "skelefoo", []string{"SkeleFoo"}},
		{"too many notices", "skelefoo", []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			artifact, dir := preparedFixture(t, good)
			if _, err := extractPreparedSnapshot(t.Context(), artifact, dir, tc.exe, tc.more, extractTestErrors); !errors.Is(err, errExtractInvalidConfig) {
				t.Fatalf("got %v; want %v", err, errExtractInvalidConfig)
			}
			testfixture.AssertPreparedNames(t, dir)
		})
	}
	for _, linked := range []bool{false, true} {
		t.Run(fmt.Sprintf("preexisting destination symlink=%t", linked), func(t *testing.T) {
			artifact, dir := preparedFixture(t, good)
			output := filepath.Join(dir, "skelefoo")
			protected := output
			if linked {
				protected = filepath.Join(t.TempDir(), "untouched")
				if err := os.Symlink(protected, output); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(protected, []byte("old"), 0640); err != nil {
				t.Fatal(err)
			}
			if _, err := extractPreparedSnapshot(t.Context(), artifact, dir, "skelefoo", nil, extractTestErrors); !errors.Is(err, os.ErrExist) {
				t.Fatalf("got %v; want os.ErrExist", err)
			}
			contents, err := os.ReadFile(protected)
			if err != nil || string(contents) != "old" {
				t.Fatalf("preexisting file = %q, %v", contents, err)
			}
			info, err := os.Lstat(output)
			if err != nil || (info.Mode()&os.ModeSymlink != 0) != linked {
				t.Fatalf("preexisting entry changed: %v, %v", info, err)
			}
			testfixture.AssertPreparedNames(t, dir, "skelefoo")
		})
	}
}

func TestExtractPreparedRejectsUnboundSources(t *testing.T) {
	good := testfixture.PreparedGzip(t, testfixture.PreparedTar(t, testfixture.SkeleFooEntries()[:1]))
	for _, tc := range []struct {
		name  string
		alter func(*testing.T, *download.Artifact)
		want  error
	}{
		{"zero artifact", func(_ *testing.T, a *download.Artifact) { *a = download.Artifact{} }, errExtractInvalidConfig},
		{"size changed", func(t *testing.T, a *download.Artifact) {
			if err := os.Truncate(a.Path, a.Size+1); err != nil {
				t.Fatal(err)
			}
		}, errExtractChecksumMismatch},
		{"oversized snapshot", func(_ *testing.T, a *download.Artifact) { a.Size = (32 << 20) + 1 }, errExtractDownloadTooLarge},
		{"same-size mutation", func(t *testing.T, a *download.Artifact) {
			data := bytes.Clone(good)
			data[len(data)-1] ^= 1
			if err := os.WriteFile(a.Path, data, 0600); err != nil {
				t.Fatal(err)
			}
		}, errExtractChecksumMismatch},
		{"source symlink to exact bytes", func(t *testing.T, a *download.Artifact) {
			link := a.Path + "-link"
			if err := os.Symlink(a.Path, link); err != nil {
				t.Fatal(err)
			}
			a.Path = link
		}, nil},
		{"FIFO source with no writer", func(t *testing.T, a *download.Artifact) {
			a.Path += "-fifo"
			if err := syscall.Mkfifo(a.Path, 0600); err != nil {
				t.Fatal(err)
			}
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			artifact, dir := preparedFixture(t, good)
			tc.alter(t, &artifact)
			_, err := extractPreparedSnapshot(t.Context(), artifact, dir, "skelefoo", nil, extractTestErrors)
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("expected source rejection (identity %v), got %v", tc.want, err)
			}
			testfixture.AssertPreparedNames(t, dir)
		})
	}
	t.Run("canceled", func(t *testing.T) {
		artifact, dir := preparedFixture(t, good)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := extractPreparedSnapshot(ctx, artifact, dir, "skelefoo", nil, extractTestErrors); !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v; want context.Canceled", err)
		}
		testfixture.AssertPreparedNames(t, dir)
	})
	t.Run("destination directory symlink", func(t *testing.T) {
		artifact, dir := preparedFixture(t, good)
		link := dir + "-link"
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		if _, err := extractPreparedSnapshot(t.Context(), artifact, link, "skelefoo", nil, extractTestErrors); err == nil {
			t.Fatal("followed destination directory symlink")
		}
		testfixture.AssertPreparedNames(t, dir)
	})
}

func TestExtractPreparedRejectsArchiveEntries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func([]testfixture.PreparedEntry) []testfixture.PreparedEntry
	}{
		{"missing", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry { return e[:1] }},
		{"extra", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			return append(e, testfixture.PreparedEntry{Header: tar.Header{Name: "EXTRA", Mode: 0644}, Body: "extra"})
		}},
		{"duplicate", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry { e[1] = e[0]; return e }},
		{"absolute", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			e[1].Header.Name = "/LICENSE"
			return e
		}},
		{"traversal", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			e[1].Header.Name = "../LICENSE"
			return e
		}},
		{"wrong case", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			e[1].Header.Name = "license"
			return e
		}},
		{"symlink", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			e[1] = testfixture.PreparedEntry{Header: tar.Header{Name: "LICENSE", Typeflag: tar.TypeSymlink, Linkname: "skelefoo"}}
			return e
		}},
		{"privileged mode", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry { e[0].Header.Mode = 04755; return e }},
		{"notice executable", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry { e[1].Header.Mode = 0755; return e }},
		{"nonzero owner", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry { e[1].Header.Uid = 501; return e }},
		{"owner name", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry { e[1].Header.Uname = "root"; return e }},
		{"empty executable", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry { e[0].Body = ""; return e }},
		{"PAX extended header", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			e[1].Header.Format = tar.FormatPAX
			e[1].Header.PAXRecords = map[string]string{"VENDOR.hidden": "value"}
			return e
		}},
		{"GNU header", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			e[1].Header.Format = tar.FormatGNU
			return e
		}},
		{"oversized notice", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			e[1].Body = strings.Repeat("a", (1<<20)+1)
			return e
		}},
		{"oversized decompressed archive", func(e []testfixture.PreparedEntry) []testfixture.PreparedEntry {
			e[0].Body = strings.Repeat("a", 32<<20)
			return e
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := testfixture.PreparedTar(t, tc.alter(testfixture.SkeleFooEntries()[:2]))
			artifact, dir := preparedFixture(t, testfixture.PreparedGzip(t, data))
			if _, err := extractPreparedSnapshot(t.Context(), artifact, dir, "skelefoo", []string{"LICENSE"}, extractTestErrors); err == nil {
				t.Fatal("accepted incompatible archive entry")
			}
			testfixture.AssertPreparedNames(t, dir)
		})
	}
}

func TestExtractPreparedRejectsArchiveFraming(t *testing.T) {
	// Recompute the tar checksum so these expose hidden data, not a bad checksum.
	patch := func(at, width int, value byte) func([]byte) []byte {
		return func(data []byte) []byte {
			for i := range data[at : at+width] {
				data[at+i] = value
			}
			updatePreparedTestChecksum(data[:512])
			return data
		}
	}
	for _, tc := range []struct {
		name  string
		alter func([]byte) []byte
	}{
		{"hidden name suffix", patch(40, 1, 'x')},
		{"hidden numeric suffix", patch(110, 1, 0)},
		{"unterminated numeric field", patch(115, 1, '0')},
		{"all-NUL UID", patch(108, 8, 0)},
		{"all-space GID", patch(116, 8, ' ')},
		{"hidden link target", patch(160, 1, 'x')},
		{"USTAR prefix", patch(345, 1, 'x')},
		{"wrong USTAR version", patch(264, 1, '1')},
		{"reserved extension byte", patch(510, 1, 'x')},
		{"hard link", patch(156, 1, tar.TypeLink)},
		{"FIFO entry", patch(156, 1, tar.TypeFifo)},
		{"device entry", patch(156, 1, tar.TypeChar)},
		{"directory entry", patch(156, 1, tar.TypeDir)},
		{"sparse entry", patch(156, 1, tar.TypeGNUSparse)},
		{"bad tar checksum", func(b []byte) []byte { b[148] = '7'; return b }},
		{"nonzero file padding", func(b []byte) []byte { b[1023] = 1; return b }},
		{"one end block", func(b []byte) []byte { return b[:len(b)-512] }},
		{"truncated payload", func(b []byte) []byte { return b[:513] }},
		{"nonzero tar trailer", func(b []byte) []byte { return append(b, bytes.Repeat([]byte{1}, 512)...) }},
		{"partial zero trailer", func(b []byte) []byte { return append(b, 0) }},
		{"excess zero trailer", func(b []byte) []byte { return append(b, make([]byte, 20480-len(b))...) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := testfixture.PreparedTar(t, testfixture.SkeleFooEntries()[:1])
			artifact, dir := preparedFixture(t, testfixture.PreparedGzip(t, tc.alter(data)))
			if _, err := extractPreparedSnapshot(t.Context(), artifact, dir, "skelefoo", nil, extractTestErrors); err == nil {
				t.Error("accepted malformed tar framing")
			}
			testfixture.AssertPreparedNames(t, dir)
		})
	}
	for _, tc := range []struct {
		name  string
		alter func([]byte) []byte
	}{
		{"concatenated gzip member", func(b []byte) []byte { return append(b, b...) }},
		{"trailing compressed byte", func(b []byte) []byte { return append(b, 0) }},
		{"truncated gzip trailer", func(b []byte) []byte { return b[:len(b)-1] }},
		{"bad gzip checksum", func(b []byte) []byte { b[len(b)-8] ^= 1; return b }},
		{"reserved gzip flag", func(b []byte) []byte { b[3] = 0x80; return b }},
		{"gzip filename", func(b []byte) []byte {
			b[3] = 0x08
			return append(append(bytes.Clone(b[:10]), "archive\x00"...), b[10:]...)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := testfixture.PreparedGzip(t, testfixture.PreparedTar(t, testfixture.SkeleFooEntries()[:1]))
			artifact, dir := preparedFixture(t, tc.alter(data))
			if _, err := extractPreparedSnapshot(t.Context(), artifact, dir, "skelefoo", nil, extractTestErrors); err == nil {
				t.Fatal("accepted malformed gzip framing")
			}
			testfixture.AssertPreparedNames(t, dir)
		})
	}
}
