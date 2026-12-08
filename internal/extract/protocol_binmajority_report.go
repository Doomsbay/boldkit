package extract

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	"github.com/Doomsbay/BoldKit/internal/util"
)

const (
	binMajorityRulesetVersion = "bin-majority.v2"

	rulePlaceholderNormalize         = "placeholder_normalize"
	ruleSubfamilyFill                = "subfamily_fill_from_family_tribe"
	ruleEpithetOnlyFix               = "species_epithet_only_fix"
	ruleGenusFromResolved            = "genus_from_resolved_species"
	ruleBinCanonicalAdopt            = "bin_canonical_species_adopt"
	ruleGenusSpeciesMismatchDemote   = "genus_species_mismatch_demote"
	ruleOpenToBinProvisional         = "open_or_empty_to_bin_provisional"
	ruleProvisionalDroppedNoBin      = "provisional_dropped_missing_bin"
	ruleProvisionalDroppedNoGenus    = "provisional_dropped_missing_genus"
	ruleBinAdoptRejectedRankMismatch = "bin_adopt_rejected_rank_mismatch"
)

type binMajorityCurationStats struct {
	RowsTotal                    int `json:"rows_total"`
	RowsChanged                  int `json:"rows_changed"`
	PlaceholderNormalize         int `json:"placeholder_normalize"`
	SubfamilyFilled              int `json:"subfamily_fill_from_family_tribe"`
	EpithetOnlyFixed             int `json:"species_epithet_only_fix"`
	GenusFromResolved            int `json:"genus_from_resolved_species"`
	BinCanonicalAdopted          int `json:"bin_canonical_species_adopt"`
	GenusSpeciesMismatchDemote   int `json:"genus_species_mismatch_demote"`
	OpenToBinProvisional         int `json:"open_or_empty_to_bin_provisional"`
	ProvisionalDroppedNoBin      int `json:"provisional_dropped_missing_bin"`
	ProvisionalDroppedNoGenus    int `json:"provisional_dropped_missing_genus"`
	BinAdoptRejectedRankMismatch int `json:"bin_adopt_rejected_rank_mismatch"`
}

func (s *binMajorityCurationStats) addRules(ruleSet map[string]struct{}) {
	for rule := range ruleSet {
		switch rule {
		case rulePlaceholderNormalize:
			s.PlaceholderNormalize++
		case ruleSubfamilyFill:
			s.SubfamilyFilled++
		case ruleEpithetOnlyFix:
			s.EpithetOnlyFixed++
		case ruleGenusFromResolved:
			s.GenusFromResolved++
		case ruleBinCanonicalAdopt:
			s.BinCanonicalAdopted++
		case ruleGenusSpeciesMismatchDemote:
			s.GenusSpeciesMismatchDemote++
		case ruleOpenToBinProvisional:
			s.OpenToBinProvisional++
		case ruleProvisionalDroppedNoBin:
			s.ProvisionalDroppedNoBin++
		case ruleProvisionalDroppedNoGenus:
			s.ProvisionalDroppedNoGenus++
		case ruleBinAdoptRejectedRankMismatch:
			s.BinAdoptRejectedRankMismatch++
		}
	}
}

type binMajorityCurationBinSummary struct {
	Observed   int `json:"observed"`
	Canonical  int `json:"canonical"`
	Conflicted int `json:"conflicted"`
}

type binMajorityCurationReport struct {
	Protocol         string                        `json:"protocol"`
	RulesetVersion   string                        `json:"ruleset_version"`
	InputPath        string                        `json:"input_path"`
	AuditPath        string                        `json:"audit_path,omitempty"`
	BinSummary       binMajorityCurationBinSummary `json:"bin_summary"`
	AdoptionsRefused int                           `json:"bin_adoptions_refused_rank_mismatch"`
	Stats            binMajorityCurationStats      `json:"stats"`
}

func (c *BINMajorityCurator) openAudit() error {
	if c.cfg.AuditPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.cfg.AuditPath), 0o755); err != nil {
		return fmt.Errorf("create audit dir: %w", err)
	}
	audit, err := boldio.CreateAtomic(c.cfg.AuditPath)
	if err != nil {
		return fmt.Errorf("create audit file: %w", err)
	}
	c.audit = audit
	c.auditWriter = bufio.NewWriterSize(audit, writerBufferSize)
	if _, err := c.auditWriter.WriteString("processid\tbin_uri\tgenus_before\tspecies_before\tsubfamily_before\tgenus_after\tspecies_after\tsubfamily_after\trules\n"); err != nil {
		return fmt.Errorf("write audit header: %w", err)
	}
	return nil
}

func (c *BINMajorityCurator) finalizeAudit() error {
	if c.auditWriter == nil {
		return nil
	}
	if err := c.auditWriter.Flush(); err != nil {
		c.auditWriter = nil
		c.Discard()
		return fmt.Errorf("flush audit: %w", err)
	}
	c.auditWriter = nil
	return nil
}

func (c *BINMajorityCurator) Publish() error {
	if c.audit != nil {
		if err := c.audit.Commit(); err != nil {
			c.audit = nil
			c.Discard()
			return err
		}
		c.audit = nil
	}
	if c.report != nil {
		if err := c.report.Commit(); err != nil {
			c.report = nil
			return err
		}
		c.report = nil
		util.Logf("extract (%s): report -> %s", ProtocolBINMajority, c.cfg.ReportPath)
	}
	return nil
}

func (c *BINMajorityCurator) Discard() {
	if c.auditWriter != nil {
		c.auditWriter = nil
	}
	if c.audit != nil {
		c.audit.Abort()
		c.audit = nil
	}
	if c.report != nil {
		c.report.Abort()
		c.report = nil
	}
}

func (c *BINMajorityCurator) writeAuditRow(before, after TaxonRecord, ruleSet map[string]struct{}, changed bool) error {
	if c.auditWriter == nil || !changed {
		return nil
	}
	rules := sortedRuleSet(ruleSet)
	line := strings.Join([]string{
		auditField(after.ProcessID),
		auditField(after.BinURI),
		auditField(before.Genus),
		auditField(before.Species),
		auditField(before.Subfamily),
		auditField(after.Genus),
		auditField(after.Species),
		auditField(after.Subfamily),
		strings.Join(rules, ","),
	}, "\t")
	if _, err := c.auditWriter.WriteString(line + "\n"); err != nil {
		return fmt.Errorf("write audit row: %w", err)
	}
	return nil
}

func (c *BINMajorityCurator) writeReport() error {
	if c.cfg.ReportPath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.cfg.ReportPath), 0o755); err != nil {
		return fmt.Errorf("create report dir: %w", err)
	}
	report, err := boldio.CreateAtomic(c.cfg.ReportPath)
	if err != nil {
		return fmt.Errorf("create report file: %w", err)
	}

	reportData := binMajorityCurationReport{
		Protocol:       ProtocolBINMajority,
		RulesetVersion: binMajorityRulesetVersion,
		InputPath:      c.inputPath,
		AuditPath:      c.cfg.AuditPath,
		BinSummary: binMajorityCurationBinSummary{
			Observed:   c.binsObserved,
			Canonical:  c.binsCanonical,
			Conflicted: c.binsConflicted,
		},
		AdoptionsRefused: c.adoptionsRefused,
		Stats:            c.stats,
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(reportData); err != nil {
		report.Abort()
		return fmt.Errorf("write report: %w", err)
	}
	if _, err := report.Write([]byte(buf.String())); err != nil {
		report.Abort()
		return fmt.Errorf("write report: %w", err)
	}
	c.report = report
	return nil
}

func sortedRuleSet(ruleSet map[string]struct{}) []string {
	if len(ruleSet) == 0 {
		return nil
	}
	out := make([]string, 0, len(ruleSet))
	for rule := range ruleSet {
		out = append(out, rule)
	}
	sort.Strings(out)
	return out
}

func auditField(value string) string {
	value = strings.ReplaceAll(value, "\t", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	value = strings.ReplaceAll(value, "\r", " ")
	return value
}
