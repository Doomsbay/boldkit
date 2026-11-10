package cmd

import (
	"flag"

	"github.com/Doomsbay/BoldKit/internal/format"
	boldtaxonomy "github.com/Doomsbay/BoldKit/internal/taxonomy"
	"github.com/Doomsbay/BoldKit/internal/util"
)

func runFormat(args []string) {
	fs := flag.NewFlagSet("format", flag.ExitOnError)
	input := fs.String("input", "", "Input FASTA/FASTA.gz")
	outDir := fs.String("outdir", "formatted", "Output directory")
	classifiers := fs.String("classifier", "blast,kraken2,sintax", "Comma-separated classifiers (blast,kraken2,sintax,rdp,idtaxa,protax)")
	requireRanks := fs.String("require-ranks", boldtaxonomy.DefaultRanksCSV(), "Comma-separated ranks required to keep a sequence (empty disables filtering; output lineages always use the standard seven ranks)")
	placeholderPolicy := fs.String("placeholder-policy", boldtaxonomy.PlaceholderPolicyKeep, "Placeholder-species handling: keep lineages verbatim (keep), drop the species rank and keep the genus (genus), or drop the records (exclude)")
	taxdumpDir := fs.String("taxdump-dir", "bold-taxdump", "Taxdump directory with nodes.dmp/names.dmp/taxid.map")
	taxidMap := fs.String("taxid-map", "", "Optional taxid.map override")
	progressOn := fs.Bool("progress", true, "Show progress bar (approximate)")
	report := fs.String("report", "", "Optional JSON report output path")
	if err := fs.Parse(args); err != nil {
		fatalf("parse args failed: %v", err)
	}
	if *input == "" {
		fatalf("input is required")
	}
	if err := boldtaxonomy.ValidatePlaceholderPolicy(*placeholderPolicy); err != nil {
		fatalf("%v", err)
	}
	cfg := format.FormatConfig{
		Classifiers:       util.SplitList(*classifiers),
		RequireRanks:      util.SplitList(*requireRanks),
		PlaceholderPolicy: *placeholderPolicy,
		Input:             *input,
		OutDir:            *outDir,
		TaxdumpDir:        *taxdumpDir,
		TaxidMapPath:      *taxidMap,
		ReportPath:        *report,
		Progress:          *progressOn,
	}
	if err := format.ValidateClassifiers(util.SplitList(*classifiers)); err != nil {
		fatalf("%v", err)
	}
	if err := format.FormatFasta(cfg); err != nil {
		fatalf("format failed: %v", err)
	}
}
