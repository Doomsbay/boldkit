package extract

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
)

func TestFinalizeAuditCleansUpAfterFlushError(t *testing.T) {
	tmp := t.TempDir()
	audit := filepath.Join(tmp, "curation_audit.tsv")
	if err := os.Symlink("/dev/full", audit+".tmp"); err != nil {
		t.Skipf("/dev/full unavailable: %v", err)
	}
	af, err := boldio.CreateAtomic(audit)
	if err != nil {
		t.Fatal(err)
	}
	writer := bufio.NewWriterSize(af, 64)
	if _, err := writer.WriteString("audit row\n"); err != nil {
		t.Fatal(err)
	}
	curator := &BINMajorityCurator{audit: af, auditWriter: writer}
	if err := curator.Finalize(); err == nil || !strings.Contains(err.Error(), "flush audit") {
		t.Fatalf("expected flush error, got %v", err)
	}
	if _, err := os.Lstat(audit + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("audit temp not cleaned up: %v", err)
	}
	if err := curator.Finalize(); err != nil {
		t.Fatalf("repeated finalize: %v", err)
	}
	curator.Discard()
}

func TestBuildTaxonkitRejectsCurationPathsAliasingOutput(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "out.tsv")
	content := "processid\tbin_uri\tkingdom\nP1\t\tAnimalia\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, cfg := range map[string]CurationConfig{
		"report aliases output": {Protocol: ProtocolBINMajority, ReportPath: output},
		"audit aliases output":  {Protocol: ProtocolBINMajority, AuditPath: output},
		"report aliases audit":  {Protocol: ProtocolBINMajority, ReportPath: filepath.Join(tmp, "r.json"), AuditPath: filepath.Join(tmp, "r.json")},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := BuildTaxonkit(input, output, 0, -1, cfg.Normalized()); err == nil {
				t.Fatal("expected alias rejection")
			} else if !strings.Contains(err.Error(), "refers to") {
				t.Fatalf("expected alias error, got %v", err)
			}
			for _, path := range []string{output, output + ".tmp"} {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatalf("%s created before alias rejection: %v", path, err)
				}
			}
		})
	}

	t.Run("symlink alias", func(t *testing.T) {
		if err := os.WriteFile(output, []byte("previous"), 0o644); err != nil {
			t.Fatal(err)
		}
		report := filepath.Join(tmp, "report_link.json")
		if err := os.Symlink(output, report); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		cfg := CurationConfig{Protocol: ProtocolBINMajority, ReportPath: report}
		if _, err := BuildTaxonkit(input, output, 0, -1, cfg.Normalized()); err == nil || !strings.Contains(err.Error(), "refers to") {
			t.Fatalf("expected symlink alias rejection, got %v", err)
		}
	})
}

func TestBuildTaxonkitPublishFailureKeepsCurationFiles(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "out.tsv")
	report := filepath.Join(tmp, "curation_report.json")
	audit := filepath.Join(tmp, "curation_audit.tsv")
	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\tBOLD:BIN9\tAnimalia\tChordata\tMammalia\tPrimates\tHominidae\t\t\tHomo\tHomo sapiens",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(output, 0o755); err != nil {
		t.Fatal(err)
	}
	previousReport := `{"previous": true}`
	previousAudit := "previous audit"
	if err := os.WriteFile(report, []byte(previousReport), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(audit, []byte(previousAudit), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := CurationConfig{
		Protocol:   ProtocolBINMajority,
		ReportPath: report,
		AuditPath:  audit,
	}.Normalized()
	if _, err := BuildTaxonkit(input, output, 0, -1, cfg); err == nil {
		t.Fatal("expected output publish failure")
	}

	gotReport, err := os.ReadFile(report)
	if err != nil || string(gotReport) != previousReport {
		t.Fatalf("report replaced by unpublished run: %q, %v", gotReport, err)
	}
	gotAudit, err := os.ReadFile(audit)
	if err != nil || string(gotAudit) != previousAudit {
		t.Fatalf("audit replaced by unpublished run: %q, %v", gotAudit, err)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("temp file left behind after failed publish: %s", entry.Name())
		}
	}
}

func TestBuildTaxonkitErrorLeavesNoOutputs(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "out.tsv")
	content := "processid\tbin_uri\tkingdom\nP1\t\tAnimalia\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildTaxonkit(input, output, 0, -1, CurationConfig{}.Normalized()); err == nil {
		t.Fatal("expected error for missing headers")
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "input.tsv" {
		t.Fatalf("expected only the input file, got %v", entryNames(entries))
	}
}

func TestBuildTaxonkitPublishFailurePreservesTarget(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "out.tsv")
	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\t\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\t",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := BuildTaxonkit(input, output, 0, -1, CurationConfig{}.Normalized())
	if err == nil {
		t.Fatal("expected publish error")
	}
	if !strings.Contains(err.Error(), "publish") || !strings.Contains(err.Error(), output) {
		t.Fatalf("unexpected error: %v", err)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected no temp leftovers, got %v", entryNames(entries))
	}
}

func entryNames(entries []os.DirEntry) []string {
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestBuildTaxonkitPlaceholderPolicy(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\tBOLD:AAA0001\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\tCanis sp.",
		"P2\tBOLD:AAA0002\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\t",
		"P3\tBOLD:AAA0003\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\t\tDoe sp.",
		"P4\tBOLD:AAA0004\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\tCanis lupus",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}

	run := func(name, policy string) string {
		t.Helper()
		output := filepath.Join(tmp, name)
		cfg := CurationConfig{PlaceholderPolicy: policy}.Normalized()
		if _, err := BuildTaxonkit(input, output, 0, -1, cfg); err != nil {
			t.Fatalf("BuildTaxonkit (%s): %v", policy, err)
		}
		data, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	keep := run("out-keep.tsv", "")
	for _, want := range []string{
		"Canis\tCanis sp.\tP1",
		"Canis\tCanis sp. BOLD:AAA0002\tP2",
		"\tDoe sp.\tP3",
		"Canis\tCanis lupus\tP4",
	} {
		if !strings.Contains(keep, want) {
			t.Errorf("keep policy: missing %q in:\n%s", want, keep)
		}
	}

	genus := run("out-genus.tsv", "genus")
	for _, want := range []string{
		"Canis\t\tP1",
		"Canis\t\tP2",
		"Doe\t\tP3",
		"Canis\tCanis lupus\tP4",
	} {
		if !strings.Contains(genus, want) {
			t.Errorf("genus policy: missing %q in:\n%s", want, genus)
		}
	}
	if strings.Contains(genus, "sp.") {
		t.Errorf("genus policy left a placeholder species:\n%s", genus)
	}

	exclude := run("out-exclude.tsv", "exclude")
	lines := strings.Split(strings.TrimSpace(exclude), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], "Canis\tCanis lupus\tP4") {
		t.Fatalf("exclude policy should keep only the resolved species row, got:\n%s", exclude)
	}
}

func TestBuildTaxonkitProcessIDFallback(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\t\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\t",
		"P2\tBOLD:AAA0002\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\t",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}

	cases := []struct {
		name   string
		cfg    CurationConfig
		wantP1 string
	}{
		{"default leaves no-BIN record at genus", CurationConfig{}, "\tCanis\t\tP1\n"},
		{"opt-in processid filler", CurationConfig{ProcessIDFallback: true}, "\tCanis\tCanis sp. P1\tP1\n"},
		{"bin-majority ignores the filler", CurationConfig{Protocol: ProtocolBINMajority, ProcessIDFallback: true}, "\tCanis\t\tP1\n"},
	}
	for i, tc := range cases {
		output := filepath.Join(tmp, fmt.Sprintf("out%d.tsv", i))
		if _, err := BuildTaxonkit(input, output, 0, -1, tc.cfg.Normalized()); err != nil {
			t.Fatalf("%s: BuildTaxonkit: %v", tc.name, err)
		}
		data, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), tc.wantP1) || !strings.Contains(string(data), "\tCanis\tCanis sp. BOLD:AAA0002\tP2\n") {
			t.Errorf("%s: want P1 %q and P2 BIN-labelled, got:\n%s", tc.name, tc.wantP1, data)
		}
	}
}

func TestBuildTaxonkitTreatsNullTokenIDsAsMissing(t *testing.T) {
	tmp := t.TempDir()
	input := filepath.Join(tmp, "input.tsv")
	output := filepath.Join(tmp, "output.tsv")
	content := strings.Join([]string{
		"processid\tbin_uri\tkingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies",
		"P1\tNone\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\t",
		"None\tBOLD:AAA0001\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\tCanis lupus",
		"P2\tBOLD:AAA0002\tAnimalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\t",
	}, "\n") + "\n"
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}

	if _, err := BuildTaxonkit(input, output, 0, -1, CurationConfig{}.Normalized()); err != nil {
		t.Fatalf("BuildTaxonkit: %v", err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	want := "kingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies\tprocessid\n" +
		"Animalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\t\tP1\n" +
		"Animalia\tChordata\tMammalia\tCarnivora\tCanidae\t\t\tCanis\tCanis sp. BOLD:AAA0002\tP2\n"
	if string(data) != want {
		t.Fatalf("output:\n%s\nwant:\n%s", data, want)
	}
}

func TestCurationRejectsOldProtocolNameWithHint(t *testing.T) {
	err := CurationConfig{Protocol: " BIOSCAN-5M "}.Normalized().Validate()
	if err == nil || !strings.Contains(err.Error(), `"bin-majority"`) {
		t.Fatalf("expected rename hint for the old protocol name, got %v", err)
	}
}
