package cli

import (
	"flag"

	"github.com/Doomsbay/BoldKit/internal/pipeline"
)

func runPackage(args []string) {
	fs := flag.NewFlagSet("package", flag.ContinueOnError)
	taxonkitOut := fs.String("taxonkit-output", "taxonkit_input.tsv", "Input taxonkit TSV to include")
	taxdumpDir := fs.String("taxdump-dir", "bold-taxdump", "Input taxdump directory")
	markerDir := fs.String("marker-dir", "marker_fastas", "Input marker FASTA directory")
	releaseDir := fs.String("releases-dir", "releases", "Release artifacts directory")
	snapshot := fs.String("snapshot-id", "", "Snapshot ID used in release file names, e.g. BOLD_Public.27-Mar-2026 (required)")
	force := fs.Bool("force", false, "Overwrite existing outputs")
	skipManifest := fs.Bool("skip-manifest", false, "Skip manifest.json")
	skipChecksums := fs.Bool("skip-checksums", false, "Skip SHA256SUMS.txt")
	moveInputs := fs.Bool("move", false, "Remove the inputs after packaging (the gzipped taxonomy TSV is moved into the releases dir)")
	parseFlags(fs, args)

	if *snapshot == "" {
		fatalf("-snapshot-id is required: give the BOLD snapshot ID the inputs were built from, e.g. BOLD_Public.27-Mar-2026")
	}

	if err := pipeline.PackageRelease(pipeline.ReleaseConfig{
		TaxdumpDir:    *taxdumpDir,
		MarkerDir:     *markerDir,
		TaxonkitOut:   *taxonkitOut,
		ReleaseDir:    *releaseDir,
		Snapshot:      *snapshot,
		Version:       appVersion,
		Force:         *force,
		SkipManifest:  *skipManifest,
		SkipChecksums: *skipChecksums,
		MoveInputs:    *moveInputs,
	}); err != nil {
		fatalf("package failed: %v", err)
	}
}
