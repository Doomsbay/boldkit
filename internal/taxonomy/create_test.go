package taxonomy

import (
	"os"
	"path/filepath"
	"strings"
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

func TestCreateTaxdumpKeepsEveryRecordLineage(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.tsv")
	rows := [][]string{
		{"Plantae", "Tracheophyta", "Magnoliopsida", "Rosales", "Moraceae", "", "", "Ficus", "Ficus variegata", "F1"},
		{"Animalia", "Mollusca", "Gastropoda", "Littorinimorpha", "Ficidae", "", "", "Ficus", "Ficus variegata", "F2"},
		{"Plantae", "Tracheophyta", "Magnoliopsida", "Rosales", "Moraceae", "", "", "Ficus", "Ficus variegata", "F3"},
		{"Animalia", "Arthropoda", "Insecta", "Ordoprima", "Samefamilia", "", "", "Homonymus", "Homonymus primus", "H1"},
		{"Animalia", "Arthropoda", "Insecta", "Ordosecunda", "Samefamilia", "", "", "Homonymus", "Homonymus secundus", "H2"},
		{"Animalia", "Arthropoda", "Insecta", "Ordoprima", "Samefamilia", "", "", "Homonymus", "Homonymus tertius", "H3"},
	}
	content := "kingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies\tprocessid\n"
	for _, row := range rows {
		content += strings.Join(row, "\t") + "\n"
	}
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "taxdump")
	if err := CreateTaxdump(input, outDir); err != nil {
		t.Fatal(err)
	}
	td, err := LoadTaxDump(filepath.Join(outDir, "nodes.dmp"), filepath.Join(outDir, "names.dmp"))
	if err != nil {
		t.Fatal(err)
	}
	taxids, err := LoadTaxidMap(filepath.Join(outDir, "taxid.map"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		var got []string
		for id := taxids[row[9]]; id != 1; id = td.nodes[id].Parent {
			got = append([]string{td.nodes[id].Name}, got...)
		}
		var want []string
		for _, name := range row[:9] {
			if name != "" {
				want = append(want, name)
			}
		}
		if strings.Join(got, ";") != strings.Join(want, ";") {
			t.Errorf("%s: taxdump lineage %v, want %v", row[9], got, want)
		}
	}
	if taxids["F1"] == taxids["F2"] {
		t.Error("fig and snail Ficus variegata share a TaxID")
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
