package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Doomsbay/BoldKit/internal/extract"
)

func TestRunRebuildsLaterStepsAfterARebuild(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "snapshot.tsv")
	cfg := Config{
		Input:       input,
		TaxonkitOut: filepath.Join(dir, "taxonkit_input.tsv"),
		TaxdumpDir:  filepath.Join(dir, "bold-taxdump"),
		MarkerDir:   filepath.Join(dir, "marker_fastas"),
		ReleaseDir:  filepath.Join(dir, "releases"),
		TotalRows:   -1,
		Workers:     1,
		Extract:     extract.CurationConfig{Protocol: extract.ProtocolNone}.Normalized(),
	}
	writeSnapshot := func(genus, seq string) {
		t.Helper()
		content := "processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies\tmarker_code\tnuc\n" +
			"P1\tBOLD:AAA0001\tAnimalia\tArthropoda\tInsecta\tDiptera\tTabanidae\t\t\t" + genus + "\t" + genus + " agrestis\tCOI-5P\t" + seq + "\n"
		if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeSnapshot("Atylotus", "ACGT")
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}
	writeSnapshot("Hybomitra", "TTTT")
	if err := os.Remove(cfg.TaxonkitOut); err != nil {
		t.Fatal(err)
	}
	if err := Run(cfg); err != nil {
		t.Fatal(err)
	}

	names, err := os.ReadFile(filepath.Join(cfg.TaxdumpDir, "names.dmp"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(names), "Hybomitra agrestis") || strings.Contains(string(names), "Atylotus") {
		t.Errorf("taxdump not rebuilt from the new taxonomy:\n%s", names)
	}
	fasta, err := os.ReadFile(filepath.Join(cfg.MarkerDir, "COI-5P.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	if string(fasta) != ">P1\nTTTT\n" {
		t.Errorf("marker FASTA not rebuilt: %q", fasta)
	}
}
