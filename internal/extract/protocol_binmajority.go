package extract

import (
	"bufio"
	"fmt"
	"strings"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	"github.com/Doomsbay/BoldKit/internal/util"
)

type BINMajorityCurator struct {
	cfg            CurationConfig
	inputPath      string
	resolver       *binMajorityBinSpeciesResolver
	binCanonical   map[string]binMajoritySpeciesInfo
	binsObserved   int
	binsCanonical  int
	binsConflicted int
	stats          binMajorityCurationStats
	audit          *boldio.AtomicFile
	auditWriter    *bufio.Writer
	report         *boldio.AtomicFile
}

func NewBINMajorityCurator(cfg CurationConfig, inputPath string) (Curator, error) {
	c := &BINMajorityCurator{
		cfg:          cfg,
		inputPath:    inputPath,
		resolver:     newBinMajorityBinSpeciesResolver(),
		binCanonical: make(map[string]binMajoritySpeciesInfo),
	}
	if err := c.openAudit(); err != nil {
		c.Discard()
		return nil, err
	}
	if inputPath != "" {
		if err := c.prime(inputPath); err != nil {
			c.Discard()
			return nil, err
		}
	}
	return c, nil
}

func (c *BINMajorityCurator) prime(inputPath string) error {
	opts := boldio.DefaultOptions()
	var (
		idxBin     = -1
		idxGenus   = -1
		idxSpecies = -1
	)

	err := boldio.ParseRows(inputPath, opts, func(row boldio.Row) error {
		if idxBin < 0 {
			idxBin = util.IndexOfBytes(row.Fields, "bin_uri")
			idxGenus = util.IndexOfBytes(row.Fields, "genus")
			idxSpecies = util.IndexOfBytes(row.Fields, "species")
			if idxBin < 0 || idxGenus < 0 || idxSpecies < 0 {
				return fmt.Errorf("required headers missing in input (bin_uri, genus, species)")
			}
			return nil
		}

		binURI := binMajorityNormalizeLabel(string(util.Field(row.Fields, idxBin)))
		genus := binMajorityNormalizeLabel(string(util.Field(row.Fields, idxGenus)))
		species := binMajorityNormalizeLabel(string(util.Field(row.Fields, idxSpecies)))
		c.resolver.Observe(binURI, genus, species)
		return nil
	})
	if err != nil {
		return fmt.Errorf("bin-majority prime: %w", err)
	}
	c.buildBinDecisions()
	return nil
}

func (c *BINMajorityCurator) buildBinDecisions() {
	c.binsObserved = 0
	c.binsCanonical = 0
	c.binsConflicted = 0
	c.binCanonical = make(map[string]binMajoritySpeciesInfo)
	for bin := range c.resolver.counts {
		c.binsObserved++
		resolution := c.resolver.Resolve(bin)
		if resolution.Accepted {
			info := binMajorityParseSpecies(resolution.Canonical)
			if info.Kind == binMajoritySpeciesResolved && info.Canonical != "" {
				c.binCanonical[bin] = info
				c.binsCanonical++
			}
			continue
		}
		if resolution.Conflict {
			c.binsConflicted++
		}
	}
}

func (c *BINMajorityCurator) canonicalForBin(binURI string) (binMajoritySpeciesInfo, bool) {
	bin := binMajorityNormalizeLabel(binURI)
	if bin == "" {
		return binMajoritySpeciesInfo{}, false
	}
	info, ok := c.binCanonical[bin]
	if !ok {
		return binMajoritySpeciesInfo{}, false
	}
	return info, true
}

func (c *BINMajorityCurator) Curate(rec *TaxonRecord) error {
	if rec == nil {
		return nil
	}
	c.stats.RowsTotal++
	original := *rec
	ruleSet := make(map[string]struct{})

	rec.Kingdom = binMajorityNormalizeLabel(rec.Kingdom)
	rec.Phylum = binMajorityNormalizeLabel(rec.Phylum)
	rec.Class = binMajorityNormalizeLabel(rec.Class)
	rec.Order = binMajorityNormalizeLabel(rec.Order)
	rec.Family = binMajorityNormalizeLabel(rec.Family)
	rec.Subfamily = binMajorityNormalizeLabel(rec.Subfamily)
	rec.Tribe = binMajorityNormalizeLabel(rec.Tribe)
	rec.Genus = binMajorityNormalizeLabel(rec.Genus)
	rec.Species = binMajorityNormalizeLabel(rec.Species)
	rec.BinURI = binMajorityNormalizeLabel(rec.BinURI)
	if rec.Kingdom != original.Kingdom || rec.Phylum != original.Phylum || rec.Class != original.Class ||
		rec.Order != original.Order || rec.Family != original.Family || rec.Subfamily != original.Subfamily ||
		rec.Tribe != original.Tribe || rec.Genus != original.Genus || rec.Species != original.Species ||
		rec.BinURI != original.BinURI {
		ruleSet[rulePlaceholderNormalize] = struct{}{}
	}

	if rec.Family != "" && rec.Tribe != "" && rec.Subfamily == "" {
		rec.Subfamily = rec.Family + " subfam. incertae sedis"
		ruleSet[ruleSubfamilyFill] = struct{}{}
	}

	if rec.Genus != "" && binMajorityIsEpithetToken(rec.Species) {
		rec.Species = rec.Genus + " " + strings.ToLower(rec.Species)
		ruleSet[ruleEpithetOnlyFix] = struct{}{}
	}

	speciesInfo := binMajorityParseSpecies(rec.Species)
	binInfo, hasBinCanonical := c.canonicalForBin(rec.BinURI)
	genus := rec.Genus
	var species string

	switch speciesInfo.Kind {
	case binMajoritySpeciesResolved:
		if genus == "" {
			genus = speciesInfo.Genus
			species = speciesInfo.Canonical
			ruleSet[ruleGenusFromResolved] = struct{}{}
			break
		}

		if strings.EqualFold(genus, speciesInfo.Genus) {
			genus = speciesInfo.Genus
			species = speciesInfo.Canonical
			break
		}

		if hasBinCanonical && strings.EqualFold(genus, binInfo.Genus) {
			genus = binInfo.Genus
			species = binInfo.Canonical
			ruleSet[ruleBinCanonicalAdopt] = struct{}{}
			break
		}
		species = binMajorityProvisionalSpecies(genus, rec.BinURI)
		ruleSet[ruleGenusSpeciesMismatchDemote] = struct{}{}

	case binMajoritySpeciesOpen, binMajoritySpeciesEmpty:
		if genus == "" {
			genus = binMajorityInferGenus(speciesInfo.Normalized)
			if genus != "" {
				ruleSet[ruleGenusInferred] = struct{}{}
			}
		}

		if hasBinCanonical && (genus == "" || strings.EqualFold(genus, binInfo.Genus)) {
			genus = binInfo.Genus
			species = binInfo.Canonical
			ruleSet[ruleBinCanonicalAdopt] = struct{}{}
			break
		}

		species = binMajorityProvisionalSpecies(genus, rec.BinURI)
		if species != "" && species != rec.Species {
			ruleSet[ruleOpenToBinProvisional] = struct{}{}
		}
	default:
		species = binMajorityProvisionalSpecies(genus, rec.BinURI)
		if species != "" && species != rec.Species {
			ruleSet[ruleOpenToBinProvisional] = struct{}{}
		}
	}

	if species == "" && speciesInfo.Kind != binMajoritySpeciesEmpty {
		if rec.BinURI == "" {
			ruleSet[ruleProvisionalDroppedNoBin] = struct{}{}
		} else {
			ruleSet[ruleProvisionalDroppedNoGenus] = struct{}{}
		}
	}
	rec.Genus = genus
	rec.Species = species
	changed := original.Genus != rec.Genus || original.Species != rec.Species || original.Subfamily != rec.Subfamily ||
		original.Kingdom != rec.Kingdom || original.Phylum != rec.Phylum || original.Class != rec.Class ||
		original.Order != rec.Order || original.Family != rec.Family || original.Tribe != rec.Tribe || original.BinURI != rec.BinURI
	if changed {
		c.stats.RowsChanged++
		c.stats.addRules(ruleSet)
	}
	if err := c.writeAuditRow(original, *rec, ruleSet, changed); err != nil {
		return err
	}
	return nil
}

func (c *BINMajorityCurator) Finalize() error {
	util.Logf("extract (%s): bins-observed=%d bins-canonical=%d bins-conflicted=%d", ProtocolBINMajority, c.binsObserved, c.binsCanonical, c.binsConflicted)
	if err := c.finalizeAudit(); err != nil {
		return err
	}
	return c.writeReport()
}
