package pipeline

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
)

func TestPackageReleaseRejectsExistingOutputsBeforeMovingInputs(t *testing.T) {
	for _, output := range []string{"taxdump", "markers", "taxonomy", "manifest", "checksums"} {
		t.Run(output, func(t *testing.T) {
			cfg := newPackageFixture(t, output == "taxonomy")
			if err := os.MkdirAll(cfg.ReleaseDir, 0o755); err != nil {
				t.Fatal(err)
			}
			paths := map[string]string{
				"taxdump":   packageTaxdumpArchivePath(cfg.TaxdumpDir, cfg.ReleaseDir, cfg.Snapshot),
				"markers":   packageMarkerPath(cfg.MarkerDir, cfg.ReleaseDir, cfg.Snapshot),
				"taxonomy":  packageTaxonkitGzipPath(cfg.TaxonkitOut, cfg.ReleaseDir, cfg.Snapshot),
				"manifest":  filepath.Join(cfg.ReleaseDir, "manifest.json"),
				"checksums": filepath.Join(cfg.ReleaseDir, "SHA256SUMS.txt"),
			}
			path := paths[output]
			previous := "previous release"
			if output == "taxdump" {
				previous = ""
			}
			if err := os.WriteFile(path, []byte(previous), 0o644); err != nil {
				t.Fatal(err)
			}
			before := packageSourceContents(t, cfg)
			err := PackageRelease(cfg)
			if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "force") {
				t.Fatalf("expected existing-output error identifying %s, got %v", path, err)
			}
			assertPackageSources(t, before)
			got, err := os.ReadFile(path)
			if err != nil || string(got) != previous {
				t.Fatalf("existing output changed: %q, %v", got, err)
			}
			entries, err := os.ReadDir(cfg.ReleaseDir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("rejection created or moved outputs: %v, %v", entries, err)
			}
		})
	}
}

func TestPackageReleasePublishesCurrentInputs(t *testing.T) {
	for _, tc := range []struct {
		name       string
		compressed bool
		force      bool
	}{
		{name: "plain taxonomy"},
		{name: "gzip taxonomy", compressed: true},
		{name: "replace existing release", force: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := newPackageFixture(t, tc.compressed)
			cfg.Force = tc.force
			if tc.force {
				if err := os.MkdirAll(cfg.ReleaseDir, 0o755); err != nil {
					t.Fatal(err)
				}
				for _, path := range []string{
					packageTaxdumpArchivePath(cfg.TaxdumpDir, cfg.ReleaseDir, cfg.Snapshot),
					packageMarkerPath(cfg.MarkerDir, cfg.ReleaseDir, cfg.Snapshot),
					packageTaxonkitGzipPath(cfg.TaxonkitOut, cfg.ReleaseDir, cfg.Snapshot),
					filepath.Join(cfg.ReleaseDir, "manifest.json"),
					filepath.Join(cfg.ReleaseDir, "SHA256SUMS.txt"),
				} {
					if err := os.WriteFile(path, []byte("previous release"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := PackageRelease(cfg); err != nil {
				t.Fatal(err)
			}
			assertArchiveMember(t, packageMarkerPath(cfg.MarkerDir, cfg.ReleaseDir, cfg.Snapshot), "markers/COI-5P.fasta", ">P1\nACGT\n")
			assertArchiveMember(t, packageTaxdumpArchivePath(cfg.TaxdumpDir, cfg.ReleaseDir, cfg.Snapshot), "taxdump/taxid.map", "P1\t1\n")
			assertPackageGzip(t, packageTaxonkitGzipPath(cfg.TaxonkitOut, cfg.ReleaseDir, cfg.Snapshot), "species\tprocessid\nCanis lupus\tP1\n")
			for _, path := range []string{cfg.TaxdumpDir, cfg.MarkerDir, cfg.TaxonkitOut, filepath.Join(cfg.ReleaseDir, "taxdump"), filepath.Join(cfg.ReleaseDir, "markers")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("expected packaged source to be removed: %s, %v", path, err)
				}
			}
		})
	}
}

func TestPackageReleaseRejectsNonRegularOutputsWithForce(t *testing.T) {
	for _, kind := range []string{"directory", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			cfg := newPackageFixture(t, false)
			cfg.Force = true
			if err := os.MkdirAll(cfg.ReleaseDir, 0o755); err != nil {
				t.Fatal(err)
			}
			path := packageMarkerPath(cfg.MarkerDir, cfg.ReleaseDir, cfg.Snapshot)
			if kind == "directory" {
				if err := os.Mkdir(path, 0o755); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink("missing", path); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			before := packageSourceContents(t, cfg)
			if err := PackageRelease(cfg); err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("expected output conflict error, got %v", err)
			}
			assertPackageSources(t, before)
		})
	}
}

func TestPackageReleaseKeepsGzipTaxonomyAlreadyAtDestination(t *testing.T) {
	cfg := newPackageFixture(t, true)
	cfg.Snapshot = ""
	if err := os.MkdirAll(cfg.ReleaseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(cfg.ReleaseDir, filepath.Base(cfg.TaxonkitOut))
	if err := os.Rename(cfg.TaxonkitOut, dest); err != nil {
		t.Fatal(err)
	}
	cfg.TaxonkitOut = dest
	if err := PackageRelease(cfg); err != nil {
		t.Fatal(err)
	}
	assertPackageGzip(t, dest, "species\tprocessid\nCanis lupus\tP1\n")
}

func TestPackageReleaseRejectsMissingInputsBeforeAnyWork(t *testing.T) {
	cfg := newPackageFixture(t, false)
	if err := os.Remove(filepath.Join(cfg.TaxdumpDir, "names.dmp")); err != nil {
		t.Fatal(err)
	}

	err := PackageRelease(cfg)
	if err == nil || !strings.Contains(err.Error(), "names.dmp") {
		t.Fatalf("expected missing-input error identifying names.dmp, got %v", err)
	}
	if _, err := os.Stat(cfg.ReleaseDir); !os.IsNotExist(err) {
		t.Fatalf("release dir created before input check: %v", err)
	}
	for _, path := range []string{
		filepath.Join(cfg.TaxdumpDir, "nodes.dmp"),
		filepath.Join(cfg.TaxdumpDir, "taxid.map"),
		filepath.Join(cfg.MarkerDir, "COI-5P.fasta"),
		cfg.TaxonkitOut,
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("input disturbed by rejected run: %s: %v", path, err)
		}
	}
}

func TestPackageReleasePartWayFailureKeepsInputsForRerun(t *testing.T) {
	cfg := newPackageFixture(t, false)
	if os.Geteuid() == 0 {
		t.Skip("root can read unreadable files")
	}
	poison := filepath.Join(cfg.MarkerDir, "unreadable.txt")
	if err := os.WriteFile(poison, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}

	err := PackageRelease(cfg)
	if err == nil {
		t.Fatal("expected marker archive failure")
	}
	for _, path := range []string{
		filepath.Join(cfg.TaxdumpDir, "nodes.dmp"),
		filepath.Join(cfg.TaxdumpDir, "names.dmp"),
		filepath.Join(cfg.TaxdumpDir, "taxid.map"),
		filepath.Join(cfg.MarkerDir, "COI-5P.fasta"),
		cfg.TaxonkitOut,
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("input moved before packaging finished: %s: %v", path, err)
		}
	}
	entries, err := os.ReadDir(cfg.ReleaseDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(packageTaxdumpArchivePath(cfg.TaxdumpDir, cfg.ReleaseDir, cfg.Snapshot)) {
		t.Fatalf("unexpected partial release contents: %v", entries)
	}

	if err := os.Remove(poison); err != nil {
		t.Fatal(err)
	}
	cfg.Force = true
	if err := PackageRelease(cfg); err != nil {
		t.Fatalf("rerun after failure: %v", err)
	}
	assertArchiveMember(t, packageMarkerPath(cfg.MarkerDir, cfg.ReleaseDir, cfg.Snapshot), "markers/COI-5P.fasta", ">P1\nACGT\n")
	assertPackageGzip(t, packageTaxonkitGzipPath(cfg.TaxonkitOut, cfg.ReleaseDir, cfg.Snapshot), "species\tprocessid\nCanis lupus\tP1\n")
	for _, path := range []string{cfg.TaxdumpDir, cfg.MarkerDir, cfg.TaxonkitOut} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected input consumed by successful rerun: %s, %v", path, err)
		}
	}
}

func TestPackageReleaseMetadataNamesAndChecksums(t *testing.T) {
	cfg := newPackageFixture(t, true)
	if err := os.MkdirAll(cfg.ReleaseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.ReleaseDir, "stale.fixture.tar.gz"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := PackageRelease(cfg); err != nil {
		t.Fatal(err)
	}

	want := map[string]bool{
		"taxdump.fixture.tar.gz":  false,
		"markers.fixture.tar.gz":  false,
		"taxonomy.fixture.tsv.gz": false,
		"manifest.json":           false,
		"SHA256SUMS.txt":          false,
		"stale.fixture.tar.gz":    false,
	}
	entries, err := os.ReadDir(cfg.ReleaseDir)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]struct{})
	for _, entry := range entries {
		seen[entry.Name()] = struct{}{}
		if _, ok := want[entry.Name()]; !ok {
			t.Errorf("unexpected release file: %s", entry.Name())
		}
	}
	for name := range want {
		if _, ok := seen[name]; !ok {
			t.Errorf("missing release file: %s", name)
		}
	}

	var manifest struct {
		SnapshotID string `json:"snapshot_id"`
		CommitHash string `json:"commit_hash"`
	}
	manifestBytes, err := os.ReadFile(filepath.Join(cfg.ReleaseDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}
	if manifest.SnapshotID != cfg.Snapshot {
		t.Errorf("manifest snapshot_id = %q, want %q", manifest.SnapshotID, cfg.Snapshot)
	}
	if manifest.CommitHash == "" {
		t.Error("manifest commit_hash is empty")
	}

	sumBytes, err := os.ReadFile(filepath.Join(cfg.ReleaseDir, "SHA256SUMS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(sumBytes)), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 checksum entries, got %d:\n%s", len(lines), sumBytes)
	}
	listed := make(map[string]string)
	for _, line := range lines {
		parts := strings.Fields(line)
		if len(parts) != 2 {
			t.Fatalf("malformed checksum line: %q", line)
		}
		listed[parts[1]] = parts[0]
	}
	if _, ok := listed["stale.fixture.tar.gz"]; ok {
		t.Error("stale archive listed in SHA256SUMS")
	}
	if _, ok := listed["manifest.json"]; !ok {
		t.Error("manifest.json missing from SHA256SUMS")
	}
	for name, sum := range listed {
		got, err := boldio.SHA256File(filepath.Join(cfg.ReleaseDir, name))
		if err != nil {
			t.Fatalf("checksum %s: %v", name, err)
		}
		if got != sum {
			t.Errorf("checksum mismatch for %s: listed %s, actual %s", name, sum, got)
		}
	}
}

func TestPackageTaxonkitGzipFailureKeepsPreviousFile(t *testing.T) {
	tmp := t.TempDir()
	releaseDir := filepath.Join(tmp, "releases")
	if err := os.MkdirAll(releaseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(tmp, "taxonomy.tsv")
	if err := os.WriteFile(src, []byte("species\tprocessid\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(releaseDir, "taxonomy.fixture.tsv.gz")
	previous := []byte("previous gzip")
	if err := os.WriteFile(dest, previous, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/full", dest+".tmp"); err != nil {
		t.Skipf("/dev/full unavailable: %v", err)
	}

	if err := packageTaxonkitGzip(src, dest, true); err == nil {
		t.Fatal("expected gzip finalize failure")
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(previous) {
		t.Fatalf("previous gzip replaced by failed run: %q, %v", got, err)
	}
	if _, err := os.Lstat(dest + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temp file left behind: %v", err)
	}
}

func newPackageFixture(t *testing.T, compressed bool) ReleaseConfig {
	t.Helper()
	dir := t.TempDir()
	cfg := ReleaseConfig{
		TaxdumpDir:  filepath.Join(dir, "taxdump"),
		MarkerDir:   filepath.Join(dir, "markers"),
		TaxonkitOut: filepath.Join(dir, "taxonomy.tsv"),
		ReleaseDir:  filepath.Join(dir, "releases"),
		Snapshot:    "fixture",
		MoveInputs:  true,
	}
	for _, path := range []string{cfg.TaxdumpDir, cfg.MarkerDir} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{
		filepath.Join(cfg.TaxdumpDir, "nodes.dmp"):   "1\t|\t1\t|\tspecies\t|\n",
		filepath.Join(cfg.TaxdumpDir, "names.dmp"):   "1\t|\tCanis lupus\t|\t\t|\tscientific name\t|\n",
		filepath.Join(cfg.TaxdumpDir, "taxid.map"):   "P1\t1\n",
		filepath.Join(cfg.MarkerDir, "COI-5P.fasta"): ">P1\nACGT\n",
		cfg.TaxonkitOut: "species\tprocessid\nCanis lupus\tP1\n",
	} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if compressed {
		path := cfg.TaxonkitOut + ".gz"
		if err := packageTaxonkitGzip(cfg.TaxonkitOut, path, false); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(cfg.TaxonkitOut); err != nil {
			t.Fatal(err)
		}
		cfg.TaxonkitOut = path
	}
	return cfg
}

func packageSourceContents(t *testing.T, cfg ReleaseConfig) map[string]string {
	t.Helper()
	contents := make(map[string]string)
	for _, path := range []string{cfg.TaxonkitOut, filepath.Join(cfg.TaxdumpDir, "nodes.dmp"), filepath.Join(cfg.TaxdumpDir, "names.dmp"), filepath.Join(cfg.TaxdumpDir, "taxid.map"), filepath.Join(cfg.MarkerDir, "COI-5P.fasta")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		contents[path] = string(data)
	}
	return contents
}

func assertPackageSources(t *testing.T, contents map[string]string) {
	t.Helper()
	for path, want := range contents {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("source changed: %s: %q, %v", path, got, err)
		}
	}
}

func assertPackageGzip(t *testing.T, path, want string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	got, err := io.ReadAll(gz)
	if err != nil || string(got) != want {
		t.Fatalf("gzip contents: %q, %v", got, err)
	}
}

func assertArchiveMember(t *testing.T, path, member, want string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	reader := tar.NewReader(gz)
	found := false
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == member {
			got, err := io.ReadAll(reader)
			if err != nil || string(got) != want {
				t.Fatalf("archive member %s: %q, %v", member, got, err)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("missing archive member %s", member)
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		t.Fatal(err)
	}
}
