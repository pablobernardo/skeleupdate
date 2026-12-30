// Package testfixture provides fixtures shared by package tests.
package testfixture

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"slices"
	"testing"
)

type PreparedEntry struct {
	Header tar.Header
	Body   string
}

func SkeleFooEntries() []PreparedEntry {
	return []PreparedEntry{
		{tar.Header{Name: "skelefoo", Mode: 0755}, "synthetic executable"},
		{tar.Header{Name: "LICENSE", Mode: 0644}, "license"},
		{tar.Header{Name: "LICENSE-TEMPLATES", Mode: 0644}, "templates"},
		{tar.Header{Name: "THIRD_PARTY_NOTICES", Mode: 0644}, "notices"},
	}
}

func PreparedTar(t *testing.T, entries []PreparedEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := tar.NewWriter(&out)
	for _, entry := range entries {
		h := entry.Header
		if h.Format == tar.FormatUnknown {
			h.Format = tar.FormatUSTAR
		}
		h.Size = int64(len(entry.Body))
		if err := writer.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(entry.Body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func PreparedGzip(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := gzip.NewWriter(&out)
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func AssertPreparedNames(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, want) {
		t.Fatalf("staged names = %q; want %q", names, want)
	}
}
