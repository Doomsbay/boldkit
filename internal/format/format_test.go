package format

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	"github.com/Doomsbay/BoldKit/internal/util"
)

func TestFormatFastaRejectsUnknownClassifierBeforeCreatingOutput(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "formatted")
	for _, classifiers := range [][]string{
		{"dnasketch"},
		{"blast", "dnasketch"},
		{"blast", ""},
	} {
		cfg := FormatConfig{
			Classifiers: classifiers,
			Input:       filepath.Join(dir, "input.fasta"),
			OutDir:      outDir,
		}
		if err := FormatFasta(cfg); err == nil {
			t.Fatalf("classifiers %v: expected error", classifiers)
		}
		if _, err := os.Stat(outDir); !os.IsNotExist(err) {
			t.Fatalf("classifiers %v: output directory was created", classifiers)
		}
	}
}

func TestValidateClassifiersAcceptsCaseVariants(t *testing.T) {
	for _, classifiers := range [][]string{
		{"BLAST"},
		{"Blast", "Kraken2"},
		{"sintax", "rdp", "idtaxa", "protax"},
	} {
		if err := ValidateClassifiers(classifiers); err != nil {
			t.Fatalf("classifiers %v: %v", classifiers, err)
		}
	}
}

func TestOpenFormatWritersSetupFailureKeepsDirectoryClean(t *testing.T) {
	for _, tc := range []struct {
		classifier string
		fasta      string
		mapping    string
	}{
		{"blast", "blast.fasta", "blast_seqid2taxid.map"},
		{"rdp", "rdp_train_seqs.fasta", "rdp_taxonomy.txt"},
		{"idtaxa", "idtaxa_seqs.fasta", "idtaxa_lineage.tsv"},
		{"protax", "protax_seqs.fasta", "protax_seqid2tax.tsv"},
	} {
		t.Run(tc.classifier, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, tc.mapping+".tmp"), 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := openFormatWriters(dir, []string{tc.classifier}); err == nil {
				t.Fatal("expected setup error")
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if entry.Name() == tc.mapping+".tmp" {
					continue
				}
				if strings.HasSuffix(entry.Name(), ".tmp") {
					t.Fatalf("temp file left behind after setup failure: %s", entry.Name())
				}
			}
			fds, err := os.ReadDir("/proc/self/fd")
			if err != nil {
				t.Skip("file descriptor inspection unavailable")
			}
			for _, entry := range fds {
				target, err := os.Readlink(filepath.Join("/proc/self/fd", entry.Name()))
				if err == nil && strings.HasPrefix(target, dir+string(os.PathSeparator)) {
					t.Fatalf("file left open after setup failure: %s", target)
				}
			}
		})
	}
}

func TestCommitFormatWritersPropagatesFlushError(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "blast.fasta")
	if err := os.Symlink("/dev/full", dest+".tmp"); err != nil {
		t.Skipf("/dev/full unavailable: %v", err)
	}
	af, err := boldio.CreateAtomic(dest)
	if err != nil {
		t.Fatal(err)
	}
	buf := bufio.NewWriterSize(af, 64)
	if _, err := buf.WriteString(">P1\nACGT\n"); err != nil {
		t.Fatal(err)
	}
	writers := &formatWriters{blastFasta: writerHandle{w: buf, a: af}}
	if err := commitFormatWriters(writers); err == nil || !strings.Contains(err.Error(), "flush blast.fasta") {
		t.Fatalf("expected flush error, got %v", err)
	}
	af.Abort()
}

func TestFormatFastaFailedRerunKeepsEarlierOutputs(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, protaxHomonymTaxa, map[string]int{"P1": 7})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1\nACGTAA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	previous := ">P1\nACGTAA\n"
	if err := os.WriteFile(filepath.Join(outDir, "blast.fasta"), []byte(previous), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "blast_seqid2taxid.map"), []byte("P1\t7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/full", filepath.Join(outDir, "sintax.fasta.tmp")); err != nil {
		t.Skipf("/dev/full unavailable: %v", err)
	}

	cfg := FormatConfig{
		Classifiers:  []string{"blast", "sintax"},
		RequireRanks: util.SplitList("kingdom,phylum,class,order,family,genus,species"),
		Input:        input,
		OutDir:       outDir,
		TaxdumpDir:   taxdumpDir,
	}
	if err := FormatFasta(cfg); err == nil {
		t.Fatal("expected failure when an output cannot be flushed")
	}

	got, err := os.ReadFile(filepath.Join(outDir, "blast.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != previous {
		t.Errorf("blast.fasta replaced on failed rerun: %q", got)
	}
	gotMap, err := os.ReadFile(filepath.Join(outDir, "blast_seqid2taxid.map"))
	if err != nil {
		t.Fatal(err)
	}
	if string(gotMap) != "P1\t7\n" {
		t.Errorf("blast map replaced on failed rerun: %q", gotMap)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") && entry.Name() != "sintax.fasta.tmp" {
			t.Errorf("temp file left behind after failed rerun: %s", entry.Name())
		}
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().IsRegular() && info.Size() == 0 {
			t.Errorf("zero-byte output left behind: %s", entry.Name())
		}
	}
}

type taxonFixture struct {
	id     int
	parent int
	rank   string
	name   string
}

func writeTaxdumpFixture(t *testing.T, dir string, taxa []taxonFixture, idMap map[string]int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var nodes, names strings.Builder
	for _, tx := range taxa {
		id := strconv.Itoa(tx.id)
		nodes.WriteString(id + "\t|\t" + strconv.Itoa(tx.parent) + "\t|\t" + tx.rank + "\t|\n")
		names.WriteString(id + "\t|\t" + tx.name + "\t|\t\t|\tscientific name\t|\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "nodes.dmp"), []byte(nodes.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "names.dmp"), []byte(names.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	var m strings.Builder
	for id, taxid := range idMap {
		m.WriteString(id + "\t" + strconv.Itoa(taxid) + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "taxid.map"), []byte(m.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

var protaxHomonymTaxa = []taxonFixture{
	{1, 1, "kingdom", "Animalia"},
	{2, 1, "phylum", "Arthropoda"},
	{3, 2, "class", "Insecta"},
	{4, 3, "order", "Lepidoptera"},
	{5, 4, "family", "FamilyA"},
	{6, 5, "genus", "Polyneura"},
	{7, 6, "species", "Polyneura alpha"},
	{11, 11, "kingdom", "Plantae"},
	{12, 11, "phylum", "AlgaePhylum"},
	{13, 12, "class", "AlgaeClass"},
	{14, 13, "order", "AlgaeOrder"},
	{15, 14, "family", "FamilyB"},
	{16, 15, "genus", "Polyneura"},
	{17, 16, "species", "Polyneura beta"},
}

func TestFormatProtaxCSVGolden(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, protaxHomonymTaxa, map[string]int{"P1": 7, "P2": 17})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1\nNNACGT-AANN\n>P2\nACGTAA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers:  []string{"protax"},
		RequireRanks: util.SplitList("kingdom,phylum,class,order,family,genus,species"),
		Input:        input,
		OutDir:       outDir,
		TaxdumpDir:   taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "protax_refs.csv"))
	if err != nil {
		t.Fatal(err)
	}
	want := "phylum,class,order,family,genus,species,dna_barcode\n" +
		"Arthropoda,Insecta,Lepidoptera,FamilyA,Polyneura,Polyneura_alpha,NNACGT-AANN\n" +
		"AlgaePhylum,AlgaeClass,AlgaeOrder,FamilyB,FamilyB_Polyneura,Polyneura_beta,ACGTAA\n"
	if string(got) != want {
		t.Fatalf("protax refs csv:\ngot:  %q\nwant: %q", got, want)
	}

	fasta, err := os.ReadFile(filepath.Join(outDir, "protax_seqs.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fasta), ">P2\nACGTAA\n") {
		t.Fatalf("existing protax fasta changed: %q", fasta)
	}
}

func TestFormatProtaxCSVEmptyRankCells(t *testing.T) {
	dir := t.TempDir()
	taxa := append([]taxonFixture{}, protaxHomonymTaxa...)
	taxa = append(taxa,
		taxonFixture{25, 3, "family", "FamilyC"},
		taxonFixture{26, 25, "genus", "GenusC"},
		taxonFixture{27, 26, "species", "GenusC gamma"},
	)
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, taxa, map[string]int{"P3": 27})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P3\nACGTA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers:  []string{"protax"},
		RequireRanks: util.SplitList("kingdom,phylum,class,family,genus,species"),
		Input:        input,
		OutDir:       outDir,
		TaxdumpDir:   taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "protax_refs.csv"))
	if err != nil {
		t.Fatal(err)
	}
	want := "phylum,class,order,family,genus,species,dna_barcode\n" +
		"Arthropoda,Insecta,,FamilyC,GenusC,GenusC_gamma,ACGTA\n"
	if string(got) != want {
		t.Fatalf("protax refs csv:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestFormatProtaxCSVNamesUniqueAcrossRanks(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, protaxHomonymTaxa, map[string]int{"P1": 7, "P1b": 7, "P2": 17})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1\nACGT\n>P1b\nACGA\n>P2\nACGTAA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers:  []string{"protax"},
		RequireRanks: util.SplitList("kingdom,phylum,class,order,family,genus,species"),
		Input:        input,
		OutDir:       outDir,
		TaxdumpDir:   taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	f, err := os.Open(filepath.Join(outDir, "protax_refs.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(records) != 4 {
		t.Fatalf("expected header + 3 rows, got %d", len(records))
	}
	if strings.Join(records[0], ",") != "phylum,class,order,family,genus,species,dna_barcode" {
		t.Fatalf("unexpected header: %v", records[0])
	}
	nameColumn := make(map[string]int)
	for _, row := range records[1:] {
		if len(row) != 7 {
			t.Fatalf("expected 7 fields, got %d: %v", len(row), row)
		}
		for i := 0; i < 6; i++ {
			if row[i] == "" {
				continue
			}
			if col, ok := nameColumn[row[i]]; ok && col != i {
				t.Fatalf("name %q used at both columns %d and %d", row[i], col, i)
			}
			nameColumn[row[i]] = i
		}
	}
}

func TestFormatRdpDisambiguatesHomonyms(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, protaxHomonymTaxa, map[string]int{"P1": 7, "P2": 17})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1\nACGT\n>P2\nACGTAA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers:  []string{"rdp"},
		RequireRanks: util.SplitList("kingdom,phylum,class,order,family,genus,species"),
		Input:        input,
		OutDir:       outDir,
		TaxdumpDir:   taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	fasta, err := os.ReadFile(filepath.Join(outDir, "rdp_train_seqs.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fasta), ";FamilyA;Polyneura;Polyneura_alpha") {
		t.Fatalf("animal lineage missing or renamed: %q", fasta)
	}
	if !strings.Contains(string(fasta), ";FamilyB;FamilyB_Polyneura;Polyneura_beta") {
		t.Fatalf("homonym genus was not disambiguated: %q", fasta)
	}

	taxonomy, err := os.ReadFile(filepath.Join(outDir, "rdp_taxonomy.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(taxonomy), "FamilyB_Polyneura") {
		t.Fatalf("disambiguated genus missing from taxonomy: %q", taxonomy)
	}
}

func TestFormatRdpKeepsLineageInHeaders(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "formatted")
	taxdumpDir := filepath.Join(dir, "taxdump")
	if err := os.MkdirAll(taxdumpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	taxa := []struct {
		id   int
		rank string
		name string
	}{
		{1, "kingdom", "Animalia"},
		{2, "phylum", "Chordata"},
		{3, "class", "Mammalia"},
		{4, "order", "Primates"},
		{5, "family", "Muridae"},
		{6, "genus", "Mus"},
		{7, "species", "Mus musculus"},
	}
	var nodes, names strings.Builder
	for i, tx := range taxa {
		parent := tx.id
		if i > 0 {
			parent = taxa[i-1].id
		}
		id := strconv.Itoa(tx.id)
		nodes.WriteString(id + "\t|\t" + strconv.Itoa(parent) + "\t|\t" + tx.rank + "\t|\n")
		names.WriteString(id + "\t|\t" + tx.name + "\t|\t\t|\tscientific name\t|\n")
	}
	if err := os.WriteFile(filepath.Join(taxdumpDir, "nodes.dmp"), []byte(nodes.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taxdumpDir, "names.dmp"), []byte(names.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taxdumpDir, "taxid.map"), []byte("P1\t7\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1 desc\nACGT\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := FormatConfig{
		Classifiers:  []string{"rdp"},
		RequireRanks: util.SplitList("kingdom,phylum,class,order,family,genus,species"),
		Input:        input,
		OutDir:       outDir,
		TaxdumpDir:   taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "rdp_train_seqs.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	want := ">P1\tRoot;Animalia;Chordata;Mammalia;Primates;Muridae;Mus;Mus_musculus\nACGT\n"
	if string(got) != want {
		t.Fatalf("rdp train seqs:\ngot:  %q\nwant: %q", got, want)
	}

	taxonomy, err := os.ReadFile(filepath.Join(outDir, "rdp_taxonomy.txt"))
	if err != nil {
		t.Fatal(err)
	}
	taxLines := strings.Split(strings.TrimSpace(string(taxonomy)), "\n")
	if len(taxLines) != len(taxa)+1 {
		t.Fatalf("expected %d taxonomy lines, got %d: %q", len(taxa)+1, len(taxLines), taxonomy)
	}
	if taxLines[0] != "0*Root*-1*0*rootrank" {
		t.Fatalf("unexpected root taxonomy line: %q", taxLines[0])
	}
}

var sparseOrderTaxa = []taxonFixture{
	{1, 1, "kingdom", "Animalia"},
	{2, 1, "phylum", "Arthropoda"},
	{3, 2, "class", "Insecta"},
	{25, 3, "family", "FamilyC"},
	{26, 25, "genus", "GenusC"},
	{27, 26, "species", "GenusC gamma"},
}

func TestFormatEmptyRequireRanksKeepsSparseLineage(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, sparseOrderTaxa, map[string]int{"P3": 27})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P3\nACGTA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers: []string{"blast", "sintax", "idtaxa", "protax"},
		Input:       input,
		OutDir:      outDir,
		TaxdumpDir:  taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	blast, err := os.ReadFile(filepath.Join(outDir, "blast.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(blast), ">P3\n") {
		t.Fatalf("record with missing order rank dropped under empty require-ranks: %q", blast)
	}

	idtaxa, err := os.ReadFile(filepath.Join(outDir, "idtaxa_lineage.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	wantIDtaxa := "P3\tRoot;Animalia;Arthropoda;Insecta;FamilyC;GenusC;GenusC_gamma\n"
	if string(idtaxa) != wantIDtaxa {
		t.Fatalf("idtaxa lineage:\ngot:  %q\nwant: %q", idtaxa, wantIDtaxa)
	}

	protaxMap, err := os.ReadFile(filepath.Join(outDir, "protax_seqid2tax.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	wantProtax := "P3\tAnimalia;Arthropoda;Insecta;FamilyC;GenusC;GenusC_gamma\n"
	if string(protaxMap) != wantProtax {
		t.Fatalf("protax map:\ngot:  %q\nwant: %q", protaxMap, wantProtax)
	}

	sintax, err := os.ReadFile(filepath.Join(outDir, "sintax.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sintax), ">P3;tax=") || !strings.Contains(string(sintax), "GenusC_gamma") {
		t.Fatalf("sintax record missing: %q", sintax)
	}
}

func TestFormatDefaultRequireRanksDropsSparseLineage(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, sparseOrderTaxa, map[string]int{"P3": 27})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P3\nACGTA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers:  []string{"blast", "sintax"},
		RequireRanks: util.SplitList("kingdom,phylum,class,order,family,genus,species"),
		Input:        input,
		OutDir:       outDir,
		TaxdumpDir:   taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	for _, name := range []string{"blast.fasta", "sintax.fasta"} {
		got, err := os.ReadFile(filepath.Join(outDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("%s should be empty when the default rank filter rejects the only record: %q", name, got)
		}
	}
}

func TestFormatRdpUnclassifiedNodesForMissingRanks(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, sparseOrderTaxa, map[string]int{"P3": 27})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P3\nACGTA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers: []string{"rdp"},
		Input:       input,
		OutDir:      outDir,
		TaxdumpDir:  taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	fasta, err := os.ReadFile(filepath.Join(outDir, "rdp_train_seqs.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	want := ">P3\tRoot;Animalia;Arthropoda;Insecta;Insecta_unclassified_order;FamilyC;GenusC;GenusC_gamma\nACGTA\n"
	if string(fasta) != want {
		t.Fatalf("rdp train seqs:\ngot:  %q\nwant: %q", fasta, want)
	}

	taxonomy, err := os.ReadFile(filepath.Join(outDir, "rdp_taxonomy.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(taxonomy), "*Insecta_unclassified_order*") {
		t.Fatalf("unclassified order node missing from taxonomy: %q", taxonomy)
	}
}

func TestFormatRendersPerClassifierSequences(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, protaxHomonymTaxa, map[string]int{"P1": 7})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1\nNN-ACGTR-AANN\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers: []string{"blast", "kraken2", "sintax", "rdp", "idtaxa", "protax"},
		Input:       input,
		OutDir:      outDir,
		TaxdumpDir:  taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	for _, tc := range []struct {
		file string
		want string
	}{
		{"blast.fasta", ">P1\nACGTRAA\n"},
		{"kraken2.fasta", ">P1|kraken:taxid|7\nACGTRAA\n"},
		{"sintax.fasta", ">P1;tax=d:Animalia,p:Arthropoda,c:Insecta,o:Lepidoptera,f:FamilyA,g:Polyneura,s:Polyneura_alpha\nACGTRAA\n"},
		{"idtaxa_seqs.fasta", ">P1\nACGTRAA\n"},
		{"idtaxa_lineage.tsv", "P1\tRoot;Animalia;Arthropoda;Insecta;Lepidoptera;FamilyA;Polyneura;Polyneura_alpha\n"},
		{"rdp_train_seqs.fasta", ">P1\tRoot;Animalia;Arthropoda;Insecta;Lepidoptera;FamilyA;Polyneura;Polyneura_alpha\nACGTRAA\n"},
		{"protax_seqs.fasta", ">P1\nNNNACGTR-AANN\n"},
		{"protax_seqid2tax.tsv", "P1\tAnimalia;Arthropoda;Insecta;Lepidoptera;FamilyA;Polyneura;Polyneura_alpha\n"},
		{"protax_refs.csv", "phylum,class,order,family,genus,species,dna_barcode\nArthropoda,Insecta,Lepidoptera,FamilyA,Polyneura,Polyneura_alpha,NNNACGTR-AANN\n"},
	} {
		got, err := os.ReadFile(filepath.Join(outDir, tc.file))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("%s:\ngot:  %q\nwant: %q", tc.file, got, tc.want)
		}
	}
}

func TestFormatSintaxDisambiguatesHomonyms(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, protaxHomonymTaxa, map[string]int{"P1": 7, "P2": 17})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1\nACGT\n>P2\nACGTAA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers: []string{"sintax"},
		Input:       input,
		OutDir:      outDir,
		TaxdumpDir:  taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "sintax.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	want := ">P1;tax=d:Animalia,p:Arthropoda,c:Insecta,o:Lepidoptera,f:FamilyA,g:Polyneura,s:Polyneura_alpha\nACGT\n" +
		">P2;tax=d:Plantae,p:AlgaePhylum,c:AlgaeClass,o:AlgaeOrder,f:FamilyB,g:FamilyB_Polyneura,s:Polyneura_beta\nACGTAA\n"
	if string(got) != want {
		t.Fatalf("sintax fasta:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestFormatSintaxPrefixesFollowRankNames(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, sparseOrderTaxa, map[string]int{"P3": 27})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P3\nACGTA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers: []string{"sintax"},
		Input:       input,
		OutDir:      outDir,
		TaxdumpDir:  taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "sintax.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	want := ">P3;tax=d:Animalia,p:Arthropoda,c:Insecta,f:FamilyC,g:GenusC,s:GenusC_gamma\nACGTA\n"
	if string(got) != want {
		t.Fatalf("sintax fasta:\ngot:  %q\nwant: %q", got, want)
	}
}

var placeholderSpeciesTaxa = []taxonFixture{
	{1, 1, "kingdom", "Animalia"},
	{2, 1, "phylum", "Arthropoda"},
	{3, 2, "class", "Insecta"},
	{4, 3, "order", "Lepidoptera"},
	{5, 4, "family", "FamilyA"},
	{6, 5, "genus", "Aus"},
	{8, 6, "species", "Aus sp."},
}

func TestFormatPlaceholderPolicyGenusSuppressesSpecies(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, placeholderSpeciesTaxa, map[string]int{"P8": 8})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P8\nACGTA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers:       []string{"sintax"},
		PlaceholderPolicy: "genus",
		Input:             input,
		OutDir:            outDir,
		TaxdumpDir:        taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "sintax.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	want := ">P8;tax=d:Animalia,p:Arthropoda,c:Insecta,o:Lepidoptera,f:FamilyA,g:Aus\nACGTA\n"
	if string(got) != want {
		t.Fatalf("sintax fasta:\ngot:  %q\nwant: %q", got, want)
	}

	keepCfg := cfg
	keepCfg.PlaceholderPolicy = "keep"
	keepDir := filepath.Join(dir, "formatted-keep")
	keepCfg.OutDir = keepDir
	if err := FormatFasta(keepCfg); err != nil {
		t.Fatalf("FormatFasta keep: %v", err)
	}
	kept, err := os.ReadFile(filepath.Join(keepDir, "sintax.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	wantKeep := ">P8;tax=d:Animalia,p:Arthropoda,c:Insecta,o:Lepidoptera,f:FamilyA,g:Aus,s:Aus_sp.\nACGTA\n"
	if string(kept) != wantKeep {
		t.Fatalf("keep-policy sintax fasta:\ngot:  %q\nwant: %q", kept, wantKeep)
	}
}

func TestFormatPlaceholderPolicyExcludeDropsRecords(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, placeholderSpeciesTaxa, map[string]int{"P8": 8})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P8\nACGTA\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	reportPath := filepath.Join(dir, "report.json")
	cfg := FormatConfig{
		Classifiers:       []string{"blast"},
		PlaceholderPolicy: "exclude",
		Input:             input,
		OutDir:            outDir,
		TaxdumpDir:        taxdumpDir,
		ReportPath:        reportPath,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	blast, err := os.ReadFile(filepath.Join(outDir, "blast.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	if len(blast) != 0 {
		t.Fatalf("placeholder record not excluded from blast output: %q", blast)
	}

	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Written      int `json:"written"`
		Placeholders int `json:"placeholders_excluded"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("parse report: %v", err)
	}
	if report.Written != 0 || report.Placeholders != 1 {
		t.Fatalf("report written=%d placeholders_excluded=%d, want 0 and 1", report.Written, report.Placeholders)
	}
}

func TestFormatReportCountsIdenticalAfterCleaning(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, protaxHomonymTaxa, map[string]int{"P1": 7, "P2": 7})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1\nNN-ACGT\n>P2\nACGT--\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	reportPath := filepath.Join(dir, "report.json")
	cfg := FormatConfig{
		Classifiers: []string{"blast"},
		Input:       input,
		OutDir:      outDir,
		TaxdumpDir:  taxdumpDir,
		ReportPath:  reportPath,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	blast, err := os.ReadFile(filepath.Join(outDir, "blast.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	if want := ">P1\nACGT\n>P2\nACGT\n"; string(blast) != want {
		t.Fatalf("blast.fasta:\ngot:  %q\nwant: %q", blast, want)
	}

	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Written                int `json:"written"`
		IdenticalAfterCleaning int `json:"identical_after_cleaning"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("parse report: %v", err)
	}
	if report.Written != 2 || report.IdenticalAfterCleaning != 1 {
		t.Fatalf("report written=%d identical_after_cleaning=%d, want 2 and 1", report.Written, report.IdenticalAfterCleaning)
	}
}

func TestFormatSubsetRequireRanksEmitsFullLineage(t *testing.T) {
	dir := t.TempDir()
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeTaxdumpFixture(t, taxdumpDir, protaxHomonymTaxa, map[string]int{"P1": 7})
	input := filepath.Join(dir, "input.fasta")
	if err := os.WriteFile(input, []byte(">P1\nACGT\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(dir, "formatted")
	cfg := FormatConfig{
		Classifiers:  []string{"sintax"},
		RequireRanks: util.SplitList("genus,species"),
		Input:        input,
		OutDir:       outDir,
		TaxdumpDir:   taxdumpDir,
	}
	if err := FormatFasta(cfg); err != nil {
		t.Fatalf("FormatFasta: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(outDir, "sintax.fasta"))
	if err != nil {
		t.Fatal(err)
	}
	want := ">P1;tax=d:Animalia,p:Arthropoda,c:Insecta,o:Lepidoptera,f:FamilyA,g:Polyneura,s:Polyneura_alpha\nACGT\n"
	if string(got) != want {
		t.Fatalf("sintax fasta:\ngot:  %q\nwant: %q", got, want)
	}
}
