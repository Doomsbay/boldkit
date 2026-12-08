package extract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBINMajorityCurateSubfamilyHoleAndEpithetOnlySpecies(t *testing.T) {
	curatorRaw, err := NewBINMajorityCurator(CurationConfig{Protocol: ProtocolBINMajority}, "")
	if err != nil {
		t.Fatalf("NewBINMajorityCurator failed: %v", err)
	}
	curator := curatorRaw.(*BINMajorityCurator)

	rec := &TaxonRecord{
		Family:    "Crambidae",
		Subfamily: "None",
		Tribe:     "Haimbachiini",
		Genus:     "Homo",
		Species:   "sapiens",
		BinURI:    "BOLD:AAA0001",
	}

	if err := curator.Curate(rec); err != nil {
		t.Fatalf("Curate failed: %v", err)
	}
	if rec.Subfamily != "Crambidae subfam. incertae sedis" {
		t.Fatalf("subfamily=%q want %q", rec.Subfamily, "Crambidae subfam. incertae sedis")
	}
	if rec.Species != "Homo sapiens" {
		t.Fatalf("species=%q want %q", rec.Species, "Homo sapiens")
	}
}

func TestBINMajorityCurateBinCanonicalAdoption(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "output.tsv")
	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\tBOLD:BIN1\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo sapiens",
		"P2\tBOLD:BIN1\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo sp. BOLD:BIN1",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}

	if _, err := BuildTaxonkit(input, output, 0, -1, CurationConfig{Protocol: ProtocolBINMajority}.Normalized()); err != nil {
		t.Fatalf("BuildTaxonkit failed: %v", err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	got := string(data)
	if !strings.Contains(got, "Homo\tHomo sapiens\tP2\n") {
		t.Fatalf("expected P2 species to adopt BIN canonical species, got:\n%s", got)
	}
}

func TestBINMajorityCurateGenusMismatchFallsBackToBinProvisional(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "output.tsv")
	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\tBOLD:BIN2\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo sapiens",
		"P2\tBOLD:BIN2\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\tHomo sapiens",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}

	if _, err := BuildTaxonkit(input, output, 0, -1, CurationConfig{Protocol: ProtocolBINMajority}.Normalized()); err != nil {
		t.Fatalf("BuildTaxonkit failed: %v", err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	got := string(data)
	if !strings.Contains(got, "Canis\tCanis sp. BOLD:BIN2\tP2\n") {
		t.Fatalf("expected P2 species to demote to genus+BIN provisional label, got:\n%s", got)
	}
}

func TestBINMajorityCurateDoesNotAdoptConflictedBinSpecies(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "output.tsv")
	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\tBOLD:BIN3\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo sapiens",
		"P2\tBOLD:BIN3\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo erectus",
		"P3\tBOLD:BIN3\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo sp. BOLD:BIN3",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}

	if _, err := BuildTaxonkit(input, output, 0, -1, CurationConfig{Protocol: ProtocolBINMajority}.Normalized()); err != nil {
		t.Fatalf("BuildTaxonkit failed: %v", err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	got := string(data)
	if strings.Contains(got, "Homo\tHomo sapiens\tP3\n") || strings.Contains(got, "Homo\tHomo erectus\tP3\n") {
		t.Fatalf("did not expect conflicted BIN canonical adoption for P3, got:\n%s", got)
	}
	if !strings.Contains(got, "Homo\tHomo sp. BOLD:BIN3\tP3\n") {
		t.Fatalf("expected P3 to remain BIN-provisional under conflict, got:\n%s", got)
	}
}

func TestBINMajorityReportCountsReconcileWithAudit(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "output.tsv")
	report := filepath.Join(tmp, "curation_report.json")
	audit := filepath.Join(tmp, "curation_audit.tsv")

	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\tBOLD:BIN4\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo sapiens",
		"P2\tBOLD:BIN4\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\tNone\t\tHomo\tsp.",
		"P3\tBOLD:BIN5\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\t\t",
		"P4\tBOLD:BIN6\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\t\tsp.",
		"P5\t\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\tCanis sp.",
		"P6\tBOLD:BIN9\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tPan\tPan sp. BOLD:BIN9",
		"P7\tBOLD:BIN9\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tPan\t",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}

	cfg := CurationConfig{
		Protocol:   ProtocolBINMajority,
		ReportPath: report,
		AuditPath:  audit,
	}.Normalized()
	if _, err := BuildTaxonkit(input, output, 0, -1, cfg); err != nil {
		t.Fatalf("BuildTaxonkit failed: %v", err)
	}

	reportBytes, err := os.ReadFile(report)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var parsed struct {
		Stats map[string]int `json:"stats"`
	}
	if err := json.Unmarshal(reportBytes, &parsed); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}

	auditBytes, err := os.ReadFile(audit)
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	auditRules := make(map[string]int)
	auditRows := 0
	for _, line := range strings.Split(strings.TrimSpace(string(auditBytes)), "\n")[1:] {
		auditRows++
		cols := strings.Split(line, "\t")
		for _, rule := range strings.Split(cols[len(cols)-1], ",") {
			auditRules[rule]++
		}
	}

	if parsed.Stats["rows_total"] != 7 {
		t.Fatalf("rows_total=%d want 7", parsed.Stats["rows_total"])
	}
	if parsed.Stats["rows_changed"] != auditRows {
		t.Fatalf("rows_changed=%d but audit has %d rows:\n%s", parsed.Stats["rows_changed"], auditRows, auditBytes)
	}
	for name, count := range parsed.Stats {
		if name == "rows_total" || name == "rows_changed" {
			continue
		}
		if count != auditRules[name] {
			t.Errorf("report %s=%d but audit lists it on %d rows", name, count, auditRules[name])
		}
	}
	for rule := range auditRules {
		if _, ok := parsed.Stats[rule]; !ok {
			t.Errorf("audit rule %q missing from report", rule)
		}
	}

	want := map[string]int{
		"bin_canonical_species_adopt":       1,
		"provisional_dropped_missing_genus": 1,
		"provisional_dropped_missing_bin":   1,
		"open_or_empty_to_bin_provisional":  1,
	}
	for name, n := range want {
		if parsed.Stats[name] != n {
			t.Errorf("%s=%d want %d", name, parsed.Stats[name], n)
		}
	}
	for _, id := range []string{"P1\t", "P3\t", "P6\t"} {
		if strings.Contains(string(auditBytes), "\n"+id) {
			t.Errorf("unchanged record %s listed in audit:\n%s", strings.TrimSpace(id), auditBytes)
		}
	}
}

func TestBINMajorityFailedAuditWriteKeepsPreviousFiles(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "output.tsv")
	report := filepath.Join(tmp, "curation_report.json")
	audit := filepath.Join(tmp, "curation_audit.tsv")

	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\tBOLD:BIN5\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo sapiens",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}
	previousAudit := "previous audit"
	if err := os.WriteFile(audit, []byte(previousAudit), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/full", audit+".tmp"); err != nil {
		t.Skipf("/dev/full unavailable: %v", err)
	}

	cfg := CurationConfig{
		Protocol:   ProtocolBINMajority,
		ReportPath: report,
		AuditPath:  audit,
	}.Normalized()
	if _, err := BuildTaxonkit(input, output, 0, -1, cfg); err == nil {
		t.Fatal("expected audit flush failure to fail the run")
	}

	got, err := os.ReadFile(audit)
	if err != nil || string(got) != previousAudit {
		t.Fatalf("previous audit damaged by failed write: %q, %v", got, err)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("temp file left behind after failed audit write: %s", entry.Name())
		}
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().IsRegular() && info.Size() == 0 {
			t.Errorf("zero-byte file left behind: %s", entry.Name())
		}
	}
}

func runBINMajorityExtract(t *testing.T, rows ...string) string {
	t.Helper()
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "output.tsv")
	header := "processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies"
	if err := os.WriteFile(input, []byte(strings.Join(append([]string{header}, rows...), "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}
	if _, err := BuildTaxonkit(input, output, 0, -1, CurationConfig{Protocol: ProtocolBINMajority}.Normalized()); err != nil {
		t.Fatalf("BuildTaxonkit failed: %v", err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	return string(data)
}

func TestBINMajorityPlaceholderFirstWordIsNotAGenus(t *testing.T) {
	got := runBINMajorityExtract(t,
		"P1\tBOLD:MOS1\tAnimalia\tArthropoda\tInsecta\tDiptera\tCulicidae\t\t\tAedes\tAedes vexans",
		"P2\tBOLD:MOS1\tAnimalia\tArthropoda\tInsecta\tDiptera\tCulicidae\t\t\t\tCulicidae sp.",
		"P3\tBOLD:MOS2\tAnimalia\tArthropoda\tInsecta\tDiptera\tCulicidae\t\t\t\tCulicidae sp.",
	)
	if !strings.Contains(got, "\tCulicidae\t\t\tAedes\tAedes vexans\tP2\n") {
		t.Fatalf("P2 should take its BIN's species instead of a family-named genus, got:\n%s", got)
	}
	if !strings.Contains(got, "\tCulicidae\t\t\t\t\tP3\n") {
		t.Fatalf("P3 should stay at family level, got:\n%s", got)
	}
}
