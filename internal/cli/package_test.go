package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackageKeepsInputsByDefault(t *testing.T) {
	dir := t.TempDir()
	taxonkit := filepath.Join(dir, "taxonkit_input.tsv")
	taxdump := filepath.Join(dir, "bold-taxdump")
	markerDir := filepath.Join(dir, "marker_fastas")
	releases := filepath.Join(dir, "releases")
	inputs := map[string]string{
		taxonkit:                                 "processid\tkingdom\nP1\tAnimalia\n",
		filepath.Join(taxdump, "nodes.dmp"):      "1\t|\t1\t|\tno rank\t|\n",
		filepath.Join(taxdump, "names.dmp"):      "1\t|\troot\t|\t\t|\tscientific name\t|\n",
		filepath.Join(taxdump, "taxid.map"):      "P1\t1\n",
		filepath.Join(markerDir, "COI-5P.fasta"): ">P1\nACGT\n",
	}
	for path, content := range inputs {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runPackage([]string{"-taxonkit-output", taxonkit, "-taxdump-dir", taxdump, "-marker-dir", markerDir, "-releases-dir", releases, "-snapshot-id", "BOLD_Public.test"})

	for path, want := range inputs {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("input %s changed or removed: %q, %v", path, got, err)
		}
	}
	for _, name := range []string{"bold-taxdump.BOLD_Public.test.tar.gz", "marker_fastas.BOLD_Public.test.tar.gz", "taxonkit_input.BOLD_Public.test.tsv.gz", "manifest.json", "SHA256SUMS.txt"} {
		if _, err := os.Stat(filepath.Join(releases, name)); err != nil {
			t.Fatalf("missing release artifact: %v", err)
		}
	}
}
