package taxonomy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateTaxdumpMatchesTaxonKit(t *testing.T) {
	outDir := t.TempDir()
	keep := filepath.Join(outDir, "notes.txt")
	if err := os.WriteFile(keep, []byte("user file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CreateTaxdump(filepath.Join("testdata", "taxdump", "input.tsv"), outDir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"nodes.dmp", "names.dmp", "taxid.map"} {
		want, err := os.ReadFile(filepath.Join("testdata", "taxdump", name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(outDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from TaxonKit output:\ngot:\n%s\nwant:\n%s", name, got, want)
		}
	}
	for _, name := range []string{"merged.dmp", "delnodes.dmp"} {
		info, err := os.Stat(filepath.Join(outDir, name))
		if err != nil || info.Size() != 0 {
			t.Errorf("%s: want empty file, got %v %v", name, info, err)
		}
	}
	if got, err := os.ReadFile(keep); err != nil || string(got) != "user file" {
		t.Errorf("unrelated file in taxdump dir changed: %q %v", got, err)
	}
}

func TestCreateTaxdumpMalformedInputKeepsExistingTaxdump(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.tsv")
	header := "kingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies\tprocessid\n"
	if err := os.WriteFile(input, []byte(header+"Animalia\tArthropoda\tP1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "taxdump")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := map[string]string{"nodes.dmp": "old nodes", "names.dmp": "old names", "taxid.map": "old map"}
	for name, content := range old {
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := CreateTaxdump(input, outDir); err == nil {
		t.Fatal("expected an error for a row with too few columns")
	}
	for name, content := range old {
		got, err := os.ReadFile(filepath.Join(outDir, name))
		if err != nil || string(got) != content {
			t.Errorf("%s changed after failed run: %q %v", name, got, err)
		}
	}
}
