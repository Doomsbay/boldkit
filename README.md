# BoldKit
[![CI](https://github.com/Doomsbay/boldkit/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Doomsbay/boldkit/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Doomsbay/boldkit)](https://github.com/Doomsbay/boldkit/releases)
[![Downloads](https://img.shields.io/github/downloads/Doomsbay/boldkit/total)](https://github.com/Doomsbay/boldkit/releases)
[![DOI](https://zenodo.org/badge/DOI/10.5281/zenodo.18382195.svg)](https://doi.org/10.5281/zenodo.18382195)
[![License](https://img.shields.io/github/license/Doomsbay/boldkit)](LICENSE)

Build NCBI-style taxonomy databases and marker-specific FASTA reference sets from BOLD public snapshots.

## Overview
- Build `taxonkit_input.tsv`, `nodes.dmp`, `names.dmp`, `taxid.map`, and per-marker FASTAs from BOLD snapshots.
- Run classifier preparation workflows (`qc`, `format`, `classify`, `split`) for benchmark-ready reference libraries.
- Package outputs into release artifacts with checksums and manifest metadata.
- For full command/flag details, run `boldkit <command> -help`.

## Requirements
- The `boldkit` binary: download a release or build from source with Go 1.24.9 or newer (`make build` writes `dist/boldkit`). Nothing else is needed.

## Quick start
```bash
make build

# Extract taxonomy, build the taxdump and marker FASTAs
./dist/boldkit pipeline -input BOLD_Public.27-Mar-2026.parquet

# Also package release archives, manifest and checksums
./dist/boldkit pipeline -input BOLD_Public.27-Mar-2026.parquet -package
```
`-input` accepts a BOLD TSV (`.tsv`, `.tsv.gz`) or Parquet snapshot. BOLD snapshots are very large; processing can take a long time. Run `boldkit <command> -help` for every command's flags.

## Documentation
This README, `boldkit <command> -help` and the [CHANGELOG](CHANGELOG.md) are the documentation for BoldKit. The GitHub wiki is temporarily unmaintained: its pages describe earlier releases and may not match current behaviour.

## Pipeline workflow
`boldkit pipeline` runs:
1) Extract taxonomy to `taxonkit_input.tsv` (`boldkit extract`).
2) Build the taxdump (`nodes.dmp`, `names.dmp`, `taxid.map`, plus empty `merged.dmp` and `delnodes.dmp`).
3) Build marker FASTAs (`marker_fastas/*.fasta.gz`, `boldkit markers`).
4) With `-package`: release archives, `releases/manifest.json` (unless `-skip-manifest`) and `releases/SHA256SUMS.txt` (unless `-skip-checksums`), as `boldkit package` does.

Each step is skipped when its output already exists; `-force` rebuilds.

The taxdump is built with the algorithm of TaxonKit's `create-taxdump` (Shen & Ren 2021, *TaxonKit: a practical and efficient NCBI taxonomy toolkit*, J Genet Genomics 48:844–850, doi:[10.1016/j.jgg.2021.03.006](https://doi.org/10.1016/j.jgg.2021.03.006)), ported to Go so that TaxIDs match those TaxonKit assigns. A TaxID is a hash of the rank and the lowercased name; a taxon whose name already exists at the same rank under a different parent (such as the brown-alga and trematode genera *Alaria*) gets its own TaxID. Unlike TaxonKit, BoldKit compares the parent node rather than its name, so a species name shared by homonymous genera in different kingdoms (such as the fig and the sea snail *Ficus variegata*) also stays two taxa; this is the only difference from TaxonKit output. Please cite TaxonKit when you publish work that uses BoldKit taxdumps.

For `boldkit markers` and `boldkit pipeline`, an explicit `-markers COI-5P,MATK` selection builds only markers whose FASTAs are missing. Existing `.fasta` or `.fasta.gz` files are recognized case-insensitively and preserved; use `-force` to rebuild the selected markers. For example, `boldkit markers -input snapshot.tsv -outdir marker_fastas -markers MATK` adds MATK even when COI-5P already exists. With no marker selection, the existing directory-wide skip behavior still applies.

Marker FASTAs include every selected record, including empty sequences, and preserve gaps, N, and IUPAC ambiguity codes. Sequence filtering belongs to `qc`, `classify`, and `split`. QC drops gapped records by default; use `-gap-policy merge` for `qc` or `-qc-gap-policy merge` for `classify` and `split` to remove gaps and join the flanking sequence. N and IUPAC codes inside a sequence stay in place under every gap policy, and other invalid characters become N. `drop` and `merge` trim terminal runs of non-ACGT characters, while `keep` turns them into N. `-max-n` and `-max-ambig` reject records by count, and length limits count ACGT bases. Marker outputs are published together after successful writing; a failure restores existing outputs.

## Open/closed-world library workflow
Use `boldkit split` to run QC, BIOSCAN-5M partitioning, taxdump pruning, and classifier library formatting.

```bash
./dist/boldkit split \
  -marker-dir marker_fastas \
  -markers COI-5P \
  -outdir libraries
```

Run `boldkit split -help` for the full flag list; the output layout is described below.

### Split method
`split` follows the BIOSCAN-5M partitioning (Gharaee et al. 2024, "A Step Towards Worldwide Biodiversity Assessment: The BIOSCAN-5M Insect Multi-modal Dataset", NeurIPS Datasets and Benchmarks, arXiv:2406.12723, §4.1 and Appendix R) and ports its reference script `bioscan_split.py`. Records move as whole barcode groups, so one barcode never appears in two partitions.

- **pretrain:** records without a species label, records with a non-unique name (a bare `Genus sp.`/`spp.`, or a `cf.`/`aff.`/`nr.` name with no identifier), and barcodes shared by two species.
- **seen** (`seen_train`, `seen_val`, `seen_test`): species with a scientific name, at any size. Single-record species go to training. A test set is drawn for species with at least 8 records and 2 barcodes (about `4 + (n−8)/4` records, at most 25), then a 5% validation set for species with at least 20 remaining records, plus one single-record barcode from species with 7–19 records until 5% of the small-species pool is reached.
- **unseen** (`test_unseen`, `val_unseen`, `keys_unseen`): placeholder species with at least 8 records whose genus also holds a seen species; test as above, then 20% validation, and the rest as the key set.
- **other_heldout:** all other placeholder species.

A placeholder species follows the paper's rule: the name starts with a lowercase letter, contains a period, a digit, `_` or `?`, or an uppercase letter after the first character, mentions Malaise, or uses its `sp.`/`aff.`/`gen.`/`n. sp.` markers; a placeholder genus counts too.

BoldKit adaptations, which do not change the rules:
1. Draws come from a seeded PCG stream per species instead of numpy's, so the split is deterministic and independent of input order, but individual draws differ from the published split.
2. Barcodes are grouped after removing gaps, trimming terminal N and uppercasing; the script trims terminal N only.
3. BoldKit does not run the paper's label cleaning. A barcode carrying two species labels goes to pretrain, and non-unique names are treated as unlabelled.
4. Each species takes its most frequent genus for the placeholder and seen-genus checks.
5. `-include-species` and `-holdout-species` force a species into seen or other_heldout.

Unseen species are placeholder species, so `-placeholder-policy genus` or `exclude` leaves the unseen buckets empty.

On the published BIOSCAN-5M metadata (Zenodo 11973457), the port puts 5,150,846 of 5,150,850 records in the same set as the published split (pretrain, seen, unseen or held out), and gives seen train:val:test 84.2:4.3:11.5, as published. The four other records are two `Genus spp` names and one barcode shared by two species.

## Stable split outputs
Each `split` run produces the following artifacts; downstream tools can rely on these names and semantics:

- `qc/<marker>.fasta` — the QC-filtered input (with `-run-qc`, the default). The bucket FASTAs below are carved from this file; records appear verbatim and in input order.
- Bucket FASTAs — one per partition, holding every input record in exactly one file: `seen_train.fasta`, `seen_val.fasta`, `seen_test.fasta`, `test_unseen.fasta`, `val_unseen.fasta`, `keys_unseen.fasta`, `other_heldout.fasta`, and `pretrain.fasta` (records without a usable species label or with a non-unique name, placeholder-parked records, and barcode groups shared across species).
- `taxdump_pruned/` — `nodes.dmp`, `names.dmp`, `taxid.map` pruned to the `seen_train` lineages.
- `formatted/<classifier>/` — one directory per selected classifier, all carrying the same record-ID set: `blast` (`blast.fasta`, `blast_seqid2taxid.map`), `kraken2` (`kraken2.fasta`), `sintax` (`sintax.fasta`), `rdp` (`rdp_train_seqs.fasta`, `rdp_taxonomy.txt`), `idtaxa` (`idtaxa_seqs.fasta`, `idtaxa_lineage.tsv`), `protax` (`protax_seqs.fasta`, `protax_seqid2tax.tsv`, `protax_refs.csv`). Sequences are rendered per tool: cleaned (gaps removed, terminal N trimmed) everywhere except PROTAX, which keeps the framed form (terminal N, internal gaps preserved).
- `species_partitions.tsv` — one sorted row per species with per-bucket record counts, total records and distinct barcode groups; the bucket columns sum exactly to the record counts in `split_report.json`.
- `split_report.json` — `input`, `out_dir`, `classifiers`, `placeholder_policy`, `pruned_taxids`, `split_method` (`bioscan-5m`), and per-bucket `stats` (including `nonunique_placeholder_records`).

Bucket FASTAs keep the QC output bytes; per-tool sequence rendering happens only under `formatted/`.

## Output graph
```
BOLD_Public.*.tsv
  -> taxonkit_input.tsv
  -> bold-taxdump/
       nodes.dmp
       names.dmp
       taxid.map
  -> marker_fastas/
       COI-5P.fasta.gz
       ITS.fasta.gz
       ...

releases/
  bold-taxdump.<snapshot>.tar.gz
  marker_fastas.<snapshot>.tar.gz
  taxonkit_input.<snapshot>.tsv.gz
  manifest.json
  SHA256SUMS.txt
```
When `-package` is set on `pipeline`, the generated folders are removed after packaging completes. `boldkit package` packages existing outputs and leaves them in place unless `-move` is given; it requires `-snapshot-id` (for example `-snapshot-id BOLD_Public.27-Mar-2026`), which names the release files.

The Go `package` command and `pipeline -package` check release output paths before moving inputs. Existing archives, taxonomy gzip files, or enabled manifest/checksum outputs cause an error; use `-force` to rebuild them from the current inputs. Source files stay in place when this check rejects an existing output.

## How taxonomy is constructed
Ranks: `kingdom -> phylum -> class -> order -> family -> subfamily -> tribe -> genus -> species`
- Missing intermediate ranks are skipped.
- If genus exists but species is missing, species is filled as `Genus sp. BIN`; without a BIN the record stays at genus (`-processid-fallback` restores the older `Genus sp. PROCESSID` filler).
- Optional extraction curation (`-curate-protocol bin-majority`) repairs labels using BINs: a placeholder or empty species takes the species name held by a strict majority of its BIN's named records, otherwise `Genus sp. BIN`. This is BoldKit's own method; it does not reproduce the BIOSCAN-5M label cleaning.
- Records without genus attach to the deepest available rank.
- No artificial “Unidentified” taxa are created.
- Each sequence is attached as a leaf using its processid.

## Working with multiple BOLD releases
Run the pipeline on any snapshot (e.g., `BOLD_Public.2023-xx`, `BOLD_Public.2024-xx`, `BOLD_Public.2025-xx`). Each snapshot yields its own taxdump, marker FASTAs, and release artifacts for longitudinal comparisons.

## Data policy and releases
- Large generated data are not committed to Git; they are published under GitHub Releases as `bold-taxdump.<snapshot>.tar.gz`, `marker_fastas.<snapshot>.tar.gz`, `taxonkit_input.<snapshot>.tsv.gz`, `manifest.json`, and `SHA256SUMS.txt`.
- Each release should record the BOLD snapshot ID and the pipeline commit hash for reproducibility.
- Data releases are derived from BOLD public data packages and licensed CC BY-SA 4.0; see each release's notes for citation.

## Data citation
Users are strongly encouraged to cite data retrieved from BOLD and the tools
used in this pipeline.

Ratnasingham, Sujeevan, and Paul D N Hebert. "BOLD: The Barcode of Life Data System (http://www.barcodinglife.org)." Molecular Ecology Notes 7(3) (2007): 355-364. doi:10.1111/j.1471-8286.2007.01678.x

BOLD snapshot DOI: https://doi.org/10.5883/DP-BOLD_Public.26-Sep-2025

TaxonKit paper: https://doi.org/10.1016/j.jgg.2021.03.006

BoldKit Zenodo DOI: https://doi.org/10.5281/zenodo.18382195

## License
The source code in this repository is licensed under the MIT License.
