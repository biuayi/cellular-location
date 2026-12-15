// SPDX-License-Identifier: GPL-2.0-only

package location

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type shardImportStore struct{ rows map[int][]CellSiteRow }

func (s *shardImportStore) ReplaceCellSites(_ context.Context, mcc int, rows []CellSiteRow) error {
	s.rows[mcc] = rows
	return nil
}

func writeImportFixtureShard(t *testing.T, root, rel, row string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := fmt.Fprintf(gz, "%s\n%s\n", header, row); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x  %s\n", sha256.Sum256(buf.Bytes()), rel)
}

func TestImportFilesRequiresCompleteMCCShards(t *testing.T) {
	root := t.TempDir()
	rel1, rel2 := "460/1/data.csv.gz", "460/11/data.csv.gz"
	a := writeImportFixtureShard(t, root, rel1, "LTE,460,1,123,12345,,113.2,23.1,1000,2,,1710000000,1720000000,")
	b := writeImportFixtureShard(t, root, rel2, "LTE,460,11,123,22345,,113.4,23.1,1000,2,,1710000000,1720000000,")
	manifest := filepath.Join(root, "SHA256SUMS")
	writeManifest := func(data string) {
		t.Helper()
		if err := os.WriteFile(manifest, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest(a + b)
	p1, p2 := filepath.Join(root, rel1), filepath.Join(root, rel2)
	ctx := context.Background()
	s := &shardImportStore{rows: make(map[int][]CellSiteRow)}
	if _, err := ImportFiles(ctx, s, []string{p1, p2}); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportFiles(ctx, s, []string{p1}); err == nil || !strings.Contains(err.Error(), rel2) {
		t.Fatalf("expected missing %s, got %v", rel2, err)
	}
	got := make(map[int]int64)
	for _, row := range s.rows[460] {
		got[row.MNC] = row.CellID
	}
	if !maps.Equal(got, map[int]int64{1: 12345, 11: 22345}) {
		t.Fatalf("previous MCC snapshot lost rows: %v", got)
	}

	writeManifest(strings.Repeat("0", 64) + a[64:] + b)
	fresh := &shardImportStore{rows: make(map[int][]CellSiteRow)}
	if _, err := ImportFiles(ctx, fresh, []string{p1, p2}); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected checksum error, got %v", err)
	}
	if _, ok := fresh.rows[460]; ok {
		t.Fatal("invalid snapshot reached store")
	}
}
