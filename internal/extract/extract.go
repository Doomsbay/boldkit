package extract

import (
	"bufio"
	"errors"
	"fmt"
	"strings"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	boldprogress "github.com/Doomsbay/BoldKit/internal/progress"
	boldtaxonomy "github.com/Doomsbay/BoldKit/internal/taxonomy"
	"github.com/Doomsbay/BoldKit/internal/util"
)

const writerBufferSize = 1 << 20

func BuildTaxonkit(inputPath, outputPath string, reportEvery, totalRows int, curationCfg CurationConfig) (int, error) {
	curationCfg = curationCfg.Normalized()
	if err := curationCfg.Validate(); err != nil {
		return 0, err
	}
	if err := rejectCurationPathAliases(outputPath, curationCfg); err != nil {
		return 0, err
	}
	curator, err := NewCurator(curationCfg, inputPath)
	if err != nil {
		return 0, fmt.Errorf("create curation profile: %w", err)
	}
	defer curator.Discard()

	out, err := boldio.CreateAtomic(outputPath)
	if err != nil {
		return 0, fmt.Errorf("create output: %w", err)
	}
	writer := bufio.NewWriterSize(out, writerBufferSize)
	committed := false
	defer func() {
		if !committed {
			out.Abort()
		}
	}()

	progress := boldprogress.New(totalRows, reportEvery)

	opts := boldio.DefaultOptions()
	opts.Progress = progress
	opts.SkipProgressFirstRow = true

	var rowCount int
	var placeholderCount int
	var missingProcessID int
	var leftAtGenus int
	var (
		idxProcess   = -1
		idxBin       = -1
		idxKingdom   = -1
		idxPhylum    = -1
		idxClass     = -1
		idxOrder     = -1
		idxFamily    = -1
		idxSubfamily = -1
		idxTribe     = -1
		idxGenus     = -1
		idxSpecies   = -1
	)

	err = boldio.ParseRows(inputPath, opts, func(row boldio.Row) error {
		if idxProcess < 0 {
			idxProcess = util.IndexOfBytes(row.Fields, "processid")
			idxBin = util.IndexOfBytes(row.Fields, "bin_uri")
			idxKingdom = util.IndexOfBytes(row.Fields, "kingdom")
			idxPhylum = util.IndexOfBytes(row.Fields, "phylum")
			idxClass = util.IndexOfBytes(row.Fields, "class")
			idxOrder = util.IndexOfBytes(row.Fields, "order")
			idxFamily = util.IndexOfBytes(row.Fields, "family")
			idxSubfamily = util.IndexOfBytes(row.Fields, "subfamily")
			idxTribe = util.IndexOfBytes(row.Fields, "tribe")
			idxGenus = util.IndexOfBytes(row.Fields, "genus")
			idxSpecies = util.IndexOfBytes(row.Fields, "species")
			if idxProcess < 0 || idxBin < 0 || idxKingdom < 0 || idxPhylum < 0 || idxClass < 0 ||
				idxOrder < 0 || idxFamily < 0 || idxGenus < 0 || idxSpecies < 0 {
				return errors.New("required headers missing in input")
			}
			_, err := writer.WriteString("kingdom\tphylum\tclass\torder\tfamily\tsubfamily\ttribe\tgenus\tspecies\tprocessid\n")
			return err
		}

		rowCount++
		fields := row.Fields

		processID := util.Normalize(util.Field(fields, idxProcess))
		if len(processID) == 0 {
			missingProcessID++
			return nil
		}
		record := TaxonRecord{
			ProcessID: string(processID),
			BinURI:    string(util.Normalize(util.Field(fields, idxBin))),
			Kingdom:   string(util.Normalize(util.Field(fields, idxKingdom))),
			Phylum:    string(util.Normalize(util.Field(fields, idxPhylum))),
			Class:     string(util.Normalize(util.Field(fields, idxClass))),
			Order:     string(util.Normalize(util.Field(fields, idxOrder))),
			Family:    string(util.Normalize(util.Field(fields, idxFamily))),
			Subfamily: string(util.Normalize(util.Field(fields, idxSubfamily))),
			Tribe:     string(util.Normalize(util.Field(fields, idxTribe))),
			Genus:     string(util.Normalize(util.Field(fields, idxGenus))),
			Species:   string(util.Normalize(util.Field(fields, idxSpecies))),
		}
		if err := curator.Curate(&record); err != nil {
			return fmt.Errorf("line %d curation failed: %w", rowCount+1, err)
		}

		placeholderDropped := false
		if boldtaxonomy.IsPlaceholderSpecies(record.Genus, record.Species) {
			switch curationCfg.PlaceholderPolicy {
			case boldtaxonomy.PlaceholderPolicyGenus:
				if record.Genus == "" {
					if fields := strings.Fields(record.Species); len(fields) > 0 {
						record.Genus = fields[0]
					}
				}
				record.Species = ""
				placeholderCount++
			case boldtaxonomy.PlaceholderPolicyExclude:
				placeholderDropped = true
				placeholderCount++
			}
		} else if record.Species == "" && record.Genus != "" && curationCfg.PlaceholderPolicy == boldtaxonomy.PlaceholderPolicyExclude {
			placeholderDropped = true
			placeholderCount++
		}
		if placeholderDropped {
			return nil
		}

		if record.Genus != "" && record.Species == "" && curationCfg.PlaceholderPolicy == boldtaxonomy.PlaceholderPolicyKeep {
			suffix := record.BinURI
			if suffix == "" && !curationCfg.enabled() {
				if curationCfg.ProcessIDFallback {
					suffix = record.ProcessID
				} else {
					leftAtGenus++
				}
			}
			if suffix != "" {
				record.Species = record.Genus + " sp. " + suffix
			}
		}

		line := strings.Join([]string{
			record.Kingdom, record.Phylum, record.Class, record.Order, record.Family,
			record.Subfamily, record.Tribe, record.Genus, record.Species, record.ProcessID,
		}, "\t")
		if _, err := writer.WriteString(line + "\n"); err != nil {
			return fmt.Errorf("write row: %w", err)
		}

		return nil
	})
	if err != nil {
		return 0, err
	}

	progress.Finish()
	if err := curator.Finalize(); err != nil {
		return 0, fmt.Errorf("finalize curation profile: %w", err)
	}
	if err := writer.Flush(); err != nil {
		return 0, fmt.Errorf("flush output: %w", err)
	}
	if err := out.Commit(); err != nil {
		return 0, err
	}
	committed = true
	if err := curator.Publish(); err != nil {
		return 0, fmt.Errorf("publish curation profile: %w", err)
	}
	if missingProcessID > 0 {
		util.Logf("extract: %d records without a processid skipped", missingProcessID)
	}
	if leftAtGenus > 0 {
		util.Logf("extract: %d records without species or BIN left at genus (no processid fallback)", leftAtGenus)
	}
	if placeholderCount > 0 {
		util.Logf("extract: %d placeholder-species records handled by policy %s", placeholderCount, curationCfg.PlaceholderPolicy)
	}
	return rowCount, nil
}
