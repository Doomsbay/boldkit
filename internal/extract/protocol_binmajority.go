package extract

import (
	"bufio"
	"fmt"
	"strings"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	"github.com/Doomsbay/BoldKit/internal/util"
)

type BINMajorityCurator struct {
	cfg              CurationConfig
	inputPath        string
	resolver         *binMajorityBinSpeciesResolver
	binCanonical     map[string]binMajorityCanonical
	binsObserved     int
	binsCanonical    int
	binsConflicted   int
	adoptionsRefused int
	stats            binMajorityCurationStats
	audit            *boldio.AtomicFile
	auditWriter      *bufio.Writer
	report           *boldio.AtomicFile
}

func NewBINMajorityCurator(cfg CurationConfig, inputPath string) (Curator, error) {
	c := &BINMajorityCurator{
		cfg:          cfg,
		inputPath:    inputPath,
		resolver:     newBinMajorityBinSpeciesResolver(),
		binCanonical: make(map[string]binMajorityCanonical),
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
		idxOrder   = -1
		idxFamily  = -1
		idxGenus   = -1
		idxSpecies = -1
	)

	err := boldio.ParseRows(inputPath, opts, func(row boldio.Row) error {
		if idxBin < 0 {
			idxBin = util.IndexOfBytes(row.Fields, "bin_uri")
			idxOrder = util.IndexOfBytes(row.Fields, "order")
			idxFamily = util.IndexOfBytes(row.Fields, "family")
			idxGenus = util.IndexOfBytes(row.Fields, "genus")
			idxSpecies = util.IndexOfBytes(row.Fields, "species")
			if idxBin < 0 || idxOrder < 0 || idxFamily < 0 || idxGenus < 0 || idxSpecies < 0 {
				return fmt.Errorf("required headers missing in input (bin_uri, order, family, genus, species)")
			}
			return nil
		}

		binURI := binMajorityNormalizeLabel(string(util.Field(row.Fields, idxBin)))
		order := binMajorityNormalizeLabel(string(util.Field(row.Fields, idxOrder)))
		family := binMajorityNormalizeLabel(string(util.Field(row.Fields, idxFamily)))
		genus := binMajorityNormalizeLabel(string(util.Field(row.Fields, idxGenus)))
		species := binMajorityNormalizeLabel(string(util.Field(row.Fields, idxSpecies)))
		c.resolver.Observe(binURI, order, family, genus, species)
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
	c.binCanonical = make(map[string]binMajorityCanonical)
	for bin := range c.resolver.counts {
		c.binsObserved++
		resolution := c.resolver.Resolve(bin)
		if resolution.Accepted {
			info := binMajorityParseSpecies(resolution.Canonical)
			if info.Kind == binMajoritySpeciesResolved && info.Canonical != "" {
				c.binCanonical[bin] = binMajorityCanonical{info: info, resolution: resolution}
				c.binsCanonical++
			}
			continue
		}
		if resolution.Conflict {
			c.binsConflicted++
		}
	}
}

type binMajorityCanonical struct {
	info       binMajoritySpeciesInfo
	resolution binMajorityBinResolution
}

func (c *BINMajorityCurator) canonicalForBin(binURI string) (binMajorityCanonical, bool) {
	bin := binMajorityNormalizeLabel(binURI)
	if bin == "" {
		return binMajorityCanonical{}, false
	}
	canonical, ok := c.binCanonical[bin]
	return canonical, ok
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
	canonical, hasBinCanonical := c.canonicalForBin(rec.BinURI)
	binInfo := canonical.info
	adoptBin := hasBinCanonical && wouldAdoptBinSpecies(speciesInfo, rec.Genus, binInfo)
	if adoptBin && !canonical.resolution.agreesWith(rec.Order, rec.Family) {
		adoptBin = false
		c.adoptionsRefused++
		ruleSet[ruleBinAdoptRejectedRankMismatch] = struct{}{}
	}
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

		if adoptBin {
			genus = binInfo.Genus
			species = binInfo.Canonical
			ruleSet[ruleBinCanonicalAdopt] = struct{}{}
			break
		}
		species = binMajorityProvisionalSpecies(genus, rec.BinURI)
		ruleSet[ruleGenusSpeciesMismatchDemote] = struct{}{}

	case binMajoritySpeciesOpen, binMajoritySpeciesEmpty:
		if adoptBin {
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
	util.Logf("extract (%s): bins-observed=%d bins-canonical=%d bins-conflicted=%d adoptions-refused-rank-mismatch=%d", ProtocolBINMajority, c.binsObserved, c.binsCanonical, c.binsConflicted, c.adoptionsRefused)
	if err := c.finalizeAudit(); err != nil {
		return err
	}
	return c.writeReport()
}

func wouldAdoptBinSpecies(speciesInfo binMajoritySpeciesInfo, genus string, binInfo binMajoritySpeciesInfo) bool {
	switch speciesInfo.Kind {
	case binMajoritySpeciesResolved:
		return genus != "" && !strings.EqualFold(genus, speciesInfo.Genus) && strings.EqualFold(genus, binInfo.Genus)
	case binMajoritySpeciesOpen, binMajoritySpeciesEmpty:
		return genus == "" || strings.EqualFold(genus, binInfo.Genus)
	}
	return false
}
