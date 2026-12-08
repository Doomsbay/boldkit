package split

import (
	"bufio"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Doomsbay/BoldKit/internal/format"
	boldio "github.com/Doomsbay/BoldKit/internal/io"
	"github.com/Doomsbay/BoldKit/internal/qc"
	boldtaxonomy "github.com/Doomsbay/BoldKit/internal/taxonomy"
	"github.com/Doomsbay/BoldKit/internal/util"
)

const (
	bucketSeenTrain  = "seen_train"
	bucketSeenVal    = "seen_val"
	bucketSeenTest   = "seen_test"
	bucketUnseenTest = "test_unseen"
	bucketUnseenVal  = "val_unseen"
	bucketUnseenKeys = "keys_unseen"
	bucketHeldout    = "other_heldout"
	bucketPretrain   = "pretrain"
)

type splitStats struct {
	TotalRecords     int `json:"total_records"`
	TotalClasses     int `json:"total_classes"`
	SeenClasses      int `json:"seen_classes"`
	UnseenClasses    int `json:"unseen_classes"`
	HeldoutClasses   int `json:"heldout_classes"`
	SeenTrainRecords int `json:"seen_train_records"`
	SeenValRecords   int `json:"seen_val_records"`
	SeenTestRecords  int `json:"seen_test_records"`
	UnseenTest       int `json:"test_unseen_records"`
	UnseenVal        int `json:"val_unseen_records"`
	UnseenKey        int `json:"keys_unseen_records"`
	HeldoutRecords   int `json:"other_heldout_records"`
	PretrainRecords  int `json:"pretrain_records"`
	ConflictGroups   int `json:"conflict_groups"`
	ConflictRecords  int `json:"conflict_records"`

	PlaceholderRecords int `json:"placeholder_records"`
	NonUniqueRecords   int `json:"nonunique_placeholder_records"`

	ForcedSeenClasses    int `json:"forced_seen_classes"`
	ForcedHeldoutClasses int `json:"forced_heldout_classes"`
	IncludeUnknown       int `json:"include_unknown"`
	HoldoutUnknown       int `json:"holdout_unknown"`
}

type strategyReport struct {
	MinSeenRecords        int     `json:"min_seen_records"`
	MinSeenBarcodes       int     `json:"min_seen_barcodes"`
	MaxTestTargetPerClass int     `json:"max_test_target_per_class"`
	SeenTestTarget        float64 `json:"seen_test_frac"`
	SeenValTarget         float64 `json:"seen_val_frac"`
	UnseenValTarget       float64 `json:"unseen_val_frac"`
	HeldoutFrac           float64 `json:"heldout_frac"`
}

func newStrategyReport(s SplitStrategy) strategyReport {
	return strategyReport{
		MinSeenRecords:        s.MinSeenRecords,
		MinSeenBarcodes:       s.MinSeenBarcodes,
		MaxTestTargetPerClass: s.MaxTestTargetPerClass,
		SeenTestTarget:        s.SeenTestTarget,
		SeenValTarget:         s.SeenValTarget,
		UnseenValTarget:       s.UnseenValTarget,
		HeldoutFrac:           s.HeldoutFrac,
	}
}

type splitReport struct {
	Input             string         `json:"input"`
	OutDir            string         `json:"out_dir"`
	Classifiers       []string       `json:"classifiers"`
	PlaceholderPolicy string         `json:"placeholder_policy"`
	PrunedTaxa        int            `json:"pruned_taxids"`
	Strategy          strategyReport `json:"strategy"`
	Stats             splitStats     `json:"stats"`
}

type Config struct {
	Input             string
	OutDir            string
	TaxonkitInput     string
	Ranks             []string
	Classifiers       []string
	TaxdumpDir        string
	TaxidMapPath      string
	QC                qc.Config
	RunQC             bool
	FormatProgress    bool
	Strategy          SplitStrategy
	PlaceholderPolicy string
}

func SplitOne(cfg Config) error {
	placeholderPolicy := strings.ToLower(strings.TrimSpace(cfg.PlaceholderPolicy))
	if placeholderPolicy == "" {
		placeholderPolicy = boldtaxonomy.PlaceholderPolicyKeep
	}
	if err := boldtaxonomy.ValidatePlaceholderPolicy(placeholderPolicy); err != nil {
		return err
	}

	splitInput := cfg.Input
	var (
		conflicts conflictReport
		labels    *processLabels
	)
	if cfg.RunQC {
		fastaIDs, err := collectFastaIDs(cfg.Input, cfg.QC.DedupeIDs)
		if err != nil {
			return err
		}
		labels, err = loadProcessLabelMap(cfg.TaxonkitInput, fastaIDs, placeholderPolicy)
		if err != nil {
			return err
		}
		qcOut := filepath.Join(cfg.OutDir, "qc", boldio.QCBaseName(cfg.Input)+".fasta")
		util.Logf("split: QC -> %s", qcOut)
		qcCfg := cfg.QC
		qcCfg.RequireRanks = cfg.Ranks
		qcCfg.TaxdumpDir = cfg.TaxdumpDir
		qcCfg.TaxidMapPath = cfg.TaxidMapPath
		qcCfg.OutputPath = qcOut
		filter, err := qc.NewRecordFilter(qcCfg)
		if err != nil {
			return err
		}
		conflicts, err = detectSequenceLabelConflicts(cfg.Input, labels.labels, labels.invalid, filter, qcCfg.DedupeIDs)
		if err != nil {
			return err
		}
		if err := qc.RunQC(cfg.Input, qcCfg); err != nil {
			return fmt.Errorf("qc failed: %w", err)
		}
		splitInput = qcOut
	} else {
		fastaIDs, err := collectFastaIDs(splitInput, false)
		if err != nil {
			return err
		}
		labels, err = loadProcessLabelMap(cfg.TaxonkitInput, fastaIDs, placeholderPolicy)
		if err != nil {
			return err
		}
	}

	strategy := cfg.Strategy
	if strategy.isZero() {
		strategy = DefaultStrategy()
	}
	plan, stats, err := buildSplitPlan(splitInput, labels.labels, labels.invalid, conflicts.hashes, strategy)
	if err != nil {
		return err
	}
	stats.PlaceholderRecords = labels.placeholder
	if cfg.RunQC {
		stats.ConflictGroups = conflicts.groups
		stats.ConflictRecords = conflicts.records
	}

	writeStats, seenTrainIDs, speciesBuckets, err := writeSplitFastas(splitInput, cfg.OutDir, plan, labels.labels)
	if err != nil {
		return err
	}
	stats.SeenTrainRecords = writeStats[bucketSeenTrain]
	stats.SeenValRecords = writeStats[bucketSeenVal]
	stats.SeenTestRecords = writeStats[bucketSeenTest]
	stats.UnseenTest = writeStats[bucketUnseenTest]
	stats.UnseenVal = writeStats[bucketUnseenVal]
	stats.UnseenKey = writeStats[bucketUnseenKeys]
	stats.HeldoutRecords = writeStats[bucketHeldout]
	stats.PretrainRecords = writeStats[bucketPretrain]

	prunedDir, keptTaxids, err := pruneTaxdumpForSeenTrain(seenTrainIDs, cfg.TaxdumpDir, cfg.TaxidMapPath, cfg.OutDir)
	if err != nil {
		return err
	}

	seenTrain := filepath.Join(cfg.OutDir, "seen_train.fasta")
	formatOut := filepath.Join(cfg.OutDir, "formatted")
	util.Logf("split: format references from %s -> %s", seenTrain, formatOut)
	if err := format.FormatFasta(format.FormatConfig{
		Classifiers:       cfg.Classifiers,
		RequireRanks:      cfg.Ranks,
		PlaceholderPolicy: placeholderPolicy,
		Input:             seenTrain,
		OutDir:            formatOut,
		TaxdumpDir:        prunedDir,
		TaxidMapPath:      filepath.Join(prunedDir, "taxid.map"),
		Progress:          cfg.FormatProgress,
	}); err != nil {
		return fmt.Errorf("format references: %w", err)
	}

	util.Logf("split: records=%d classes=%d seen-classes=%d unseen-classes=%d heldout-classes=%d", stats.TotalRecords, stats.TotalClasses, stats.SeenClasses, stats.UnseenClasses, stats.HeldoutClasses)
	util.Logf("split: pruned taxdump -> %s (kept_taxids=%d)", prunedDir, keptTaxids)
	partitionsPath := filepath.Join(cfg.OutDir, "species_partitions.tsv")
	if err := writeSpeciesPartitions(partitionsPath, speciesBuckets, plan.speciesBarcodes); err != nil {
		return err
	}
	util.Logf("split: species partitions -> %s", partitionsPath)
	reportPath := filepath.Join(cfg.OutDir, "split_report.json")
	if err := writeSplitReport(reportPath, splitReport{
		Input:             splitInput,
		OutDir:            cfg.OutDir,
		Classifiers:       cfg.Classifiers,
		PlaceholderPolicy: placeholderPolicy,
		PrunedTaxa:        keptTaxids,
		Strategy:          newStrategyReport(strategy),
		Stats:             stats,
	}); err != nil {
		return err
	}
	util.Logf("split: report -> %s", reportPath)
	return nil
}

func collectFastaIDs(input string, allowDuplicates bool) (map[string]struct{}, error) {
	in, err := boldio.OpenInput(input)
	if err != nil {
		return nil, fmt.Errorf("open input: %w", err)
	}
	defer func() {
		_ = in.Close()
	}()

	ids := make(map[string]struct{}, 1<<20)
	err = boldio.ParseFasta(in, func(rec boldio.FASTARecord) error {
		if rec.ID == "" {
			return fmt.Errorf("found FASTA record with empty ID")
		}
		if _, dup := ids[rec.ID]; dup && !allowDuplicates {
			return fmt.Errorf("duplicate processid in input FASTA: %s", rec.ID)
		}
		ids[rec.ID] = struct{}{}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("input FASTA appears empty: %s", input)
	}
	return ids, nil
}

type processLabels struct {
	labels      map[string]string
	genera      map[string]string
	invalid     map[string]struct{}
	placeholder int
}

func loadProcessLabelMap(path string, wantedIDs map[string]struct{}, placeholderPolicy string) (*processLabels, error) {
	in, err := boldio.OpenInput(path)
	if err != nil {
		return nil, fmt.Errorf("open taxonkit input: %w", err)
	}
	defer func() {
		_ = in.Close()
	}()

	opts := boldio.DefaultOptions()
	headerSeen := false
	idxProcess := -1
	idxSpecies := -1
	idxGenus := -1
	labels := make(map[string]string, len(wantedIDs))
	genera := make(map[string]string, len(wantedIDs))
	invalid := make(map[string]struct{})
	placeholder := 0
	found := 0

	err = boldio.ParseTSV(in, opts, func(row boldio.Row) error {
		if !headerSeen {
			headerSeen = true
			idxProcess = util.IndexOfBytes(row.Fields, "processid")
			idxSpecies = util.IndexOfBytes(row.Fields, "species")
			idxGenus = util.IndexOfBytes(row.Fields, "genus")
			if idxProcess < 0 || idxSpecies < 0 {
				return fmt.Errorf("required headers missing in taxonkit input (need processid, species)")
			}
			return nil
		}

		if idxProcess >= len(row.Fields) || idxSpecies >= len(row.Fields) {
			return fmt.Errorf("line %d: expected at least %d fields", row.Line, util.MaxIndex(idxProcess, idxSpecies)+1)
		}

		pid := string(row.Fields[idxProcess])
		if pid == "" {
			return fmt.Errorf("line %d: empty processid", row.Line)
		}
		if _, need := wantedIDs[pid]; !need {
			return nil
		}

		species := strings.TrimSpace(string(row.Fields[idxSpecies]))
		if species == "" || util.IsNull([]byte(species)) {
			invalid[pid] = struct{}{}
			return nil
		}
		genus := ""
		if idxGenus >= 0 && idxGenus < len(row.Fields) {
			genus = strings.TrimSpace(string(row.Fields[idxGenus]))
		}
		if placeholderPolicy != boldtaxonomy.PlaceholderPolicyKeep && boldtaxonomy.IsPlaceholderSpecies(genus, species) {
			invalid[pid] = struct{}{}
			placeholder++
			return nil
		}
		label := species
		if prev, ok := labels[pid]; ok && prev != label {
			return fmt.Errorf("line %d: processid %s maps to multiple labels (%s, %s)", row.Line, pid, prev, label)
		}
		labels[pid] = label
		if genus != "" && !util.IsNull([]byte(genus)) {
			genera[pid] = genus
		}
		found++
		return nil
	})
	if err != nil {
		return nil, err
	}

	for pid := range wantedIDs {
		if _, ok := labels[pid]; ok {
			continue
		}
		if _, bad := invalid[pid]; bad {
			continue
		}
		invalid[pid] = struct{}{}
	}
	if found == 0 {
		return nil, fmt.Errorf("taxonkit input has no matching process IDs for input FASTA: %s", path)
	}
	if len(invalid) > 0 {
		util.Logf("split: %d records missing species label (moved to %s)", len(invalid), bucketPretrain)
	}
	if placeholder > 0 {
		util.Logf("split: %d placeholder-species records moved to %s (policy %s)", placeholder, bucketPretrain, placeholderPolicy)
	}
	return &processLabels{labels: labels, genera: genera, invalid: invalid, placeholder: placeholder}, nil
}

var partitionBuckets = []string{bucketSeenTrain, bucketSeenVal, bucketSeenTest, bucketUnseenTest, bucketUnseenVal, bucketUnseenKeys, bucketHeldout, bucketPretrain}

func writeSpeciesPartitions(path string, speciesBuckets map[string]map[string]int, distinctBarcodes map[string]int) error {
	species := make([]string, 0, len(speciesBuckets))
	for name := range speciesBuckets {
		species = append(species, name)
	}
	sort.Strings(species)

	out, err := boldio.CreateAtomic(path)
	if err != nil {
		return fmt.Errorf("create species partitions: %w", err)
	}
	w := bufio.NewWriterSize(out, 1<<20)

	header := make([]string, 0, len(partitionBuckets)+3)
	header = append(header, "species")
	header = append(header, partitionBuckets...)
	header = append(header, "records", "distinct_barcodes")
	if _, err := w.WriteString(strings.Join(header, "\t") + "\n"); err != nil {
		out.Abort()
		return fmt.Errorf("write species partitions: %w", err)
	}

	for _, name := range species {
		label := name
		if label == "" {
			label = "(unlabeled)"
		}
		records := 0
		cells := make([]string, len(partitionBuckets))
		for i, bucket := range partitionBuckets {
			count := speciesBuckets[name][bucket]
			records += count
			cells[i] = strconv.Itoa(count)
		}
		row := append([]string{label}, cells...)
		row = append(row, strconv.Itoa(records), strconv.Itoa(distinctBarcodes[name]))
		if _, err := w.WriteString(strings.Join(row, "\t") + "\n"); err != nil {
			out.Abort()
			return fmt.Errorf("write species partitions: %w", err)
		}
	}

	if err := w.Flush(); err != nil {
		out.Abort()
		return fmt.Errorf("flush species partitions: %w", err)
	}
	return out.Commit()
}

func writeSplitReport(path string, report splitReport) error {
	out, err := boldio.CreateAtomic(path)
	if err != nil {
		return fmt.Errorf("create split report: %w", err)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		out.Abort()
		return fmt.Errorf("write split report: %w", err)
	}
	return out.Commit()
}
