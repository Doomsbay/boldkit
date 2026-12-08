package pipeline

import (
	"fmt"
	"path/filepath"

	"github.com/Doomsbay/BoldKit/internal/extract"
	boldio "github.com/Doomsbay/BoldKit/internal/io"
	"github.com/Doomsbay/BoldKit/internal/markers"
	"github.com/Doomsbay/BoldKit/internal/taxonomy"
	"github.com/Doomsbay/BoldKit/internal/util"
)

type Config struct {
	Input         string
	TaxonkitOut   string
	TaxdumpDir    string
	MarkerDir     string
	ReleaseDir    string
	ReportEvery   int
	TotalRows     int
	Workers       int
	GzipMarkers   bool
	Force         bool
	Package       bool
	SkipManifest  bool
	SkipChecksums bool
	Snapshot      string
	Extract       extract.CurationConfig
	Selected      [][]byte
	Version       string
}

func Run(cfg Config) error {
	util.Logf("Input format: %s", boldio.InputFormat(cfg.Input))
	rerun := cfg.Force
	util.Logf("Extract taxonomy -> %s", cfg.TaxonkitOut)
	if boldio.FileExists(cfg.TaxonkitOut) && !rerun {
		util.Logf("taxonkit TSV exists, skipping (use --force to overwrite): %s", cfg.TaxonkitOut)
	} else {
		if _, err := extract.BuildTaxonkit(cfg.Input, cfg.TaxonkitOut, cfg.ReportEvery, cfg.TotalRows, cfg.Extract); err != nil {
			return fmt.Errorf("build taxonkit TSV: %w", err)
		}
		rerun = true
	}

	util.Logf("Build taxdump -> %s", cfg.TaxdumpDir)
	if taxdumpExists(cfg.TaxdumpDir) && !rerun {
		util.Logf("taxdump exists, skipping (use --force to overwrite): %s", cfg.TaxdumpDir)
	} else {
		if err := taxonomy.CreateTaxdump(cfg.TaxonkitOut, cfg.TaxdumpDir); err != nil {
			return fmt.Errorf("create taxdump: %w", err)
		}
		rerun = true
	}

	util.Logf("Build marker FASTAs -> %s", cfg.MarkerDir)
	selected, skipMarkers, err := markers.SelectMissing(cfg.MarkerDir, cfg.Selected, rerun)
	if err != nil {
		return fmt.Errorf("check marker outputs: %w", err)
	}
	if skipMarkers {
		util.Logf("marker FASTAs exist, skipping (use --force to overwrite): %s", cfg.MarkerDir)
	} else {
		if err := markers.BuildMarkerFastas(cfg.Input, cfg.MarkerDir, cfg.GzipMarkers, cfg.ReportEvery, cfg.TotalRows, cfg.Workers, selected); err != nil {
			return fmt.Errorf("build markers: %w", err)
		}
	}

	if !cfg.Package {
		return nil
	}

	return PackageRelease(ReleaseConfig{
		TaxdumpDir:    cfg.TaxdumpDir,
		MarkerDir:     cfg.MarkerDir,
		TaxonkitOut:   cfg.TaxonkitOut,
		ReleaseDir:    cfg.ReleaseDir,
		Snapshot:      cfg.Snapshot,
		Version:       cfg.Version,
		Force:         cfg.Force,
		SkipManifest:  cfg.SkipManifest,
		SkipChecksums: cfg.SkipChecksums,
		MoveInputs:    true,
	})
}

func taxdumpExists(dir string) bool {
	for _, name := range []string{"nodes.dmp", "names.dmp", "taxid.map"} {
		if !boldio.FileExists(filepath.Join(dir, name)) {
			return false
		}
	}
	return true
}
