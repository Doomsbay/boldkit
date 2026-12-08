package io

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestPackageDirGzipPublishesValidArchive(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "library")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "blast.fasta"), []byte(">P1\nACGT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "library.tar.gz")

	if err := PackageDirGzip(srcDir, dest, false); err != nil {
		t.Fatalf("PackageDirGzip: %v", err)
	}

	f, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	tr := tar.NewReader(gzipB(t, f))
	var names []string
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("walk archive: %v", err)
		}
		names = append(names, hdr.Name)
	}
	if len(names) != 1 || names[0] != "library/blast.fasta" {
		t.Fatalf("archive entries = %v, want [library/blast.fasta]", names)
	}
	if _, err := os.Lstat(dest + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temp file left behind after publish")
	}
}

func TestPackageDirGzipFailureKeepsPreviousArchive(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "library")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "blast.fasta"), []byte(">P1\nACGT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root can read unreadable files")
	}
	if err := os.WriteFile(filepath.Join(srcDir, "unreadable.fasta"), []byte(">P2\nACGT\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "library.tar.gz")
	previous := []byte("previous archive")
	if err := os.WriteFile(dest, previous, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := PackageDirGzip(srcDir, dest, true); err == nil {
		t.Fatal("expected packaging failure on unreadable source entry")
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(previous) {
		t.Errorf("previous archive replaced by partial output: %q", got)
	}
	if _, err := os.Lstat(dest + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temp file left behind after failed packaging")
	}
}

func TestPackageDirGzipSkipsExistingArchive(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "library.tar.gz")
	if err := os.WriteFile(dest, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := PackageDirGzip(filepath.Join(dir, "missing-src"), dest, false); err != nil {
		t.Fatalf("skip-if-exists must not touch the source: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep me" {
		t.Errorf("existing archive modified on skip: %q", got)
	}
}

func gzipB(t *testing.T, r io.Reader) io.Reader {
	t.Helper()
	gz, err := gzip.NewReader(r)
	if err != nil {
		t.Fatalf("open gzip: %v", err)
	}
	return gz
}

func TestPackageDirGzipStoresSymlinksAndSkipsSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	srcDir := filepath.Join(dir, "bold-taxdump")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "nodes.dmp"), []byte("1\t|\t1\t|\tno rank\t|\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nodes.dmp", filepath.Join(srcDir, "nodes.latest.dmp")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(srcDir, "progress.fifo"), 0o644); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	dest := filepath.Join(dir, "bold-taxdump.tar.gz")

	done := make(chan error, 1)
	go func() { done <- PackageDirGzip(srcDir, dest, false) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("PackageDirGzip: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("PackageDirGzip blocked on a named pipe")
	}

	f, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	tr := tar.NewReader(gzipB(t, f))
	entries := map[string]*tar.Header{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("walk archive: %v", err)
		}
		entries[hdr.Name] = hdr
	}
	link, ok := entries["bold-taxdump/nodes.latest.dmp"]
	if !ok || link.Typeflag != tar.TypeSymlink || link.Linkname != "nodes.dmp" {
		t.Fatalf("symlink entry = %+v, want a link to nodes.dmp", link)
	}
	if _, ok := entries["bold-taxdump/nodes.dmp"]; !ok {
		t.Fatalf("regular file missing: %v", entries)
	}
	if _, ok := entries["bold-taxdump/progress.fifo"]; ok {
		t.Fatalf("named pipe should be skipped: %v", entries)
	}
}
