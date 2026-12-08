# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

### Changed
- **`pipeline` rebuilds every later step once a step is rebuilt.** Steps were skipped whenever their output existed, so deleting `taxonkit_input.tsv` to re-extract (for example from a new snapshot or with another curation protocol) left the old taxdump and marker FASTAs in place, and the release paired a new taxonomy with an old taxdump. Now a rebuilt taxonomy TSV forces the taxdump and marker FASTAs to be rebuilt, and a rebuilt taxdump forces the marker FASTAs.
- **`pipeline` builds the taxdump itself; TaxonKit is no longer required.** The taxdump step is a Go port of TaxonKit's `create-taxdump` (Shen & Ren 2021, doi:10.1016/j.jgg.2021.03.006), so TaxIDs match those TaxonKit 0.20.0 assigns: before the fix below, all five files were byte-identical to TaxonKit output on the first and last 8 million records of the 27-Mar-2026 snapshot. On the full snapshot (23 million records) the step takes about a minute and 1.6 GB of memory, where TaxonKit needed about 17 GB. The `-taxonkit-bin` flag is removed.
- **Same-named species in different kingdoms are no longer merged in the taxdump.** TaxonKit treats a taxon as already known when its rank, name and parent's *name* match, so a species name shared by homonymous genera in different kingdoms became one node, attached to whichever genus appeared last in the input. On the 27-Mar-2026 snapshot this affected 22 species names: for example, sea-snail records of *Ficus variegata* (Ficidae) received the fig's lineage (Plantae > Moraceae), and *Clusia flava* flies the plant's. 111 records carried the other kingdom's lineage. A taxon now matches only under the same parent node, so each of the 22 species gets a second TaxID (22 new nodes, 16 nodes with a corrected parent, 492 changed `taxid.map` lines) and every record's taxdump lineage equals its own taxonomy. All other TaxIDs are unchanged. Genus homonyms such as *Alaria* or *Pieris* were already kept apart and are unaffected.
- The taxdump step now replaces only the taxdump files in `-taxdump-dir`. TaxonKit deleted the whole directory before writing, so any other file kept there was lost. The files are written atomically and `taxid.map` last, so an interrupted run is rebuilt on the next `pipeline` run instead of being taken for a finished taxdump.

## [v0.12.0]

Verified against v0.11.0 on a 600,000-record subset of the 27-Mar-2026 snapshot: `pipeline`, curated `extract`, `split`, `classify` and `package` outputs are byte-identical. Breaking changes to the command line only: the bash pipeline is removed, `extract`, `markers` and `pipeline` require `-input`, and `package` requires `-snapshot-id` and keeps its inputs unless `-move` is given. The code layout changed (`cmd/boldkit`, `internal/cli`); `go install github.com/Doomsbay/BoldKit/cmd/boldkit@latest` replaces the old `./boldkit` path.

### Changed
- **`package` leaves its inputs in place and requires `-snapshot-id`.** `-move` now defaults to false, so the taxonomy TSV, taxdump and marker directories are kept after packaging; `-move` restores the old behaviour of removing them. Without `-snapshot-id` the snapshot ID was taken from the taxonomy file name, producing release names such as `bold-taxdump.taxonkit_input.tar.gz`; leaving it out now fails before any work. `pipeline -package` is unchanged: it still takes the ID from `-input` and removes the generated folders.
- **`extract`, `markers` and `pipeline` require `-input`.** The default was the literal pattern `BOLD_Public.*/BOLD_Public.*.tsv`, which was never expanded, so leaving out `-input` failed with an error about a file that cannot exist (and could never pick up a Parquet snapshot). Leaving it out now fails at once with a message asking for the snapshot path, before anything is read or written.

### Removed
- **The bash pipeline (`boldkit.sh` and `scripts/01`–`07`) is removed.** The scripts reimplemented `extract` and `markers` in awk, could not read Parquet snapshots or apply curation and placeholder policies, and every change had to be made twice. Use the `boldkit` binary instead: `boldkit pipeline -input <snapshot>` replaces `boldkit.sh --input <snapshot>`, `-package` replaces `--package`, and `boldkit classify` replaces `scripts/07_classifier_pipeline.sh`. Bash, awk and zip are no longer requirements.

## [v0.11.0]

Verified against v0.10.0 on the 27-Mar-2026 snapshot and against the published BIOSCAN-5M split. Breaking changes: `split` uses the BIOSCAN-5M partitioning and its threshold flags are removed, so libraries split by earlier versions can only be reproduced with those versions; `-placeholder-policy genus` and `exclude` detect more placeholder names.

### Changed
- **`split` follows the BIOSCAN-5M partitioning** (Gharaee et al. 2024, arXiv:2406.12723, §4.1 and Appendix R), ported from the authors' `bioscan_split.py`; the previous method is removed. The old method made a species *seen* when it had at least 8 records and 2 barcodes and hashed every other species name into *unseen* or *held out*, so "unseen" meant rare species and test sets were sized `ceil(20%)` capped at 25, rules with no published basis. Now every species with a scientific name is seen at any size (single-record species go to training); test sets take whole barcode groups for species with at least 8 records and 2 barcodes (about `4 + (n−8)/4` records, at most 25), then a 5% validation set, as in the paper. Unseen species are placeholder species with at least 8 records whose genus holds a seen species, split into test, 20% validation and key sets; other placeholder species are held out. Records with a non-unique name (a bare `Genus sp.`/`spp.`, or a `cf.`/`aff.`/`nr.` name without an identifier) go to `pretrain`, like unlabelled records. Draws are seeded per species, so splits are deterministic and independent of input order. README "Split method" lists the rules and BoldKit's adaptations. On the published BIOSCAN-5M metadata the port places 5,150,846 of 5,150,850 records in the same set (pretrain, seen, unseen or held out) as the published split, with the published seen train:val:test ratio of 84.2:4.3:11.5. On the 27-Mar-2026 snapshot (COI-5P, default QC, 3,051,369 records):

  | bucket | before | after | species before | species after |
  |---|---:|---:|---:|---:|
  | seen_train | 1,663,430 | 1,311,835 | 67,718 | 223,708 |
  | seen_val | 123,157 | 60,777 | | 40,731 |
  | seen_test | 367,657 | 307,620 | | 43,572 |
  | test_unseen | 213,748 | 157,340 | 202,351 (unseen) | 20,554 (unseen) |
  | val_unseen | 91,185 | 122,988 | | |
  | keys_unseen | 111,652 | 509,346 | | |
  | other_heldout | 416,266 | 482,439 | 202,164 | 219,511 |
  | pretrain | 64,274 | 99,024 | | |

  Unseen species now come from 4,709 genera that also hold seen species; seen train:val:test is 78.1:3.6:18.3. 108,043 input records carry non-unique names, and barcode conflicts fall from 73,765 to 68,503 groups because those names no longer take part.
- **`split` flags `-seen-min-records`, `-seen-min-bins`, `-test-cap`, `-test-frac`, `-val-frac-seen`, `-val-frac-unseen` and `-heldout-frac` are removed**, as are the matching `SplitStrategy` fields; using one fails with a message pointing to the new rules. `-include-species` (which still takes precedence) and `-holdout-species` keep working. `split_report.json` replaces the `strategy` object with `split_method` (`bioscan-5m`) and adds `nonunique_placeholder_records`. Under `-placeholder-policy genus` or `exclude` the unseen buckets are empty, since unseen species are placeholder species; `split` logs this.
- **Placeholder species are detected with the BIOSCAN-5M rules** (Gharaee et al. 2024) wherever `-placeholder-policy genus` or `exclude` applies (`extract`, `pipeline`, `format`, `classify`, `split`). A species label is a placeholder when it is a non-unique name (a bare `Genus sp.`/`spp.`, or a `cf.`/`aff.`/`nr.` name), or when it matches the paper's rule for undescribed species: it starts with a lowercase letter, contains a period, a digit, an underscore or question mark, or an uppercase letter after the first character, mentions Malaise, or uses the paper's `sp.`/`aff.`/`gen.`/`n. sp.` markers; a placeholder genus (lowercase or Malaise names) also counts. Previously only names with an `sp`, `cf` or `aff` word were detected. On the 27-Mar-2026 snapshot every name the old rule detected is still detected, and 63,611 more names (634,125 records) are, such as `Microplitis jft25` or `Cotesia Whitfield26`. The default policy `keep` does not use the detector, so default output is unchanged.

## [v0.10.0]

Verified against v0.9.0 on the 27-Mar-2026 snapshot: every output difference is one described below. Breaking changes: `extract` no longer fills a species from the process ID by default (`-processid-fallback` restores it), the `bioscan-5m` curation protocol is renamed `bin-majority`, and `bin-majority` curated labels change.

### Changed
- **`bin-majority` curation adopts a BIN's majority species only when the record's higher ranks agree with it.** The record's family (or its order, when it has no family) must match the family/order of that species' own records, and those records must agree among themselves. Previously a record could take a genus from another family or order, for example the snail genus *Physa* for a gall-midge record or the geometrid *Thyrinteina* for records filed under Autostichidae, placing one genus under two families. The check also refuses cases where BOLD files the same genus under two family names (such as Lepidocyrtidae and Entomobryidae), since the result would equally put one genus under two families. On the 27-Mar-2026 snapshot 6,441 adoptions are refused; those records keep their own lineage and end at family or above. No other output row changes. The report adds `bin_adoptions_refused_rank_mismatch` (all rows) and the `bin_adopt_rejected_rank_mismatch` rule (changed rows, as for every rule); `bin-majority` input now requires `order` and `family` columns.
- **`bin-majority` curation no longer takes a genus from the first word of a placeholder species name.** For a record without a genus, a name such as `Culicidae sp.` or `Gelechiinae sp. 3` put a family, subfamily or higher name in the genus column and created a species under it; on the 27-Mar-2026 snapshot 3,832 rows were affected and at least 83% of those words were not genera. A genus is still taken from a full binomial species name. Such records now take their BIN's majority species when the BIN has one (593 rows), and otherwise stay at family level (3,230 rows); no other output row changes. The report's `genus_inferred_from_species` counter is removed and the ruleset version is now `bin-majority.v2`.
- **The `bioscan-5m` extract curation protocol is renamed `bin-majority`** (`-curate-protocol` on `extract`, `-extract-curate-protocol` on `pipeline`). The method fills labels from the majority named species of each BIN; the BIOSCAN-5M paper's label cleaning works on identical barcodes with a 90% agreement rule and never relabels from BINs, so the old name misdescribed it. Curated output is byte-identical; the curation report's `protocol` and ruleset version now read `bin-majority` and `bin-majority.v1`. `-curate-protocol bioscan-5m` now fails with a message naming the new protocol.
- **`qc` output changes under `-gap-policy drop` and `merge`:** N and IUPAC codes inside a sequence now stay in place instead of being deleted and the flanking bases joined. Deleting them created false indels, shifted every downstream column in fixed-frame libraries and made distinct barcodes look identical; keeping them is never clearly worse for BLAST, vsearch, SINTAX, Kraken2 or RDP, and better for alignment-based classifiers. Other invalid characters become N, and terminal runs of non-ACGT characters are still trimmed. Accept/reject decisions do not change: `-max-n`, `-max-ambig` and `-max-invalid` use the same counts, and length limits count ACGT bases as before. Standalone `qc` therefore writes records with internal N/IUPAC that it previously altered, and sequence deduplication keeps distinct sequences that the deletion had made identical. The `classify` and `split` default filters reject N and IUPAC codes, so their QC output is unchanged; `split`'s barcode-conflict check, which also counts records QC rejects, now keys those records on their actual sequence, so barcodes that only collided with a rejected record's N-deleted form are no longer moved to `pretrain`. Libraries built with `-qc-gap-policy keep` are unaffected.
- **Default extract output changes:** a record with a genus but neither a species nor a BIN now stays at genus instead of receiving the species `Genus sp. <processid>`. A process ID carries no biological meaning, so each such name was a single-record pseudo-species: on the 27-Mar-2026 snapshot they covered 180,529 records and 170,226 of 991,209 distinct species names (17%). The previous behaviour is available with the new `-processid-fallback` flag on `extract` and `pipeline`; BIN-based `Genus sp. <BIN>` names are unchanged, and `bin-majority` curation never used the processid. `scripts/01_extract_taxonomy_from_bold.sh` follows the new default. Libraries built with `-placeholder-policy genus` are unaffected (that policy never applied the filler).

### Fixed
- Release and `classify -compress` archives store symbolic links as links instead of copying the target's contents into a link entry, which failed the whole archive, and skip other special files (named pipes, sockets, devices) with a count in the log instead of failing or, for a named pipe, blocking indefinitely. Archives of ordinary directories are unchanged.
- `bin-majority` curation report rule counts now reconcile with the audit file: every counter equals the number of audit rows carrying that rule, and `rows_changed` equals the number of audit rows. Rules are counted only on records the curation changed, `open_or_empty_to_bin_provisional` counts only records that received a new provisional label, and a provisional label that could not be built is reported by its cause — `provisional_dropped_missing_bin` (no BIN) or the new `provisional_dropped_missing_genus` (BIN present, no genus). On the 27-Mar-2026 snapshot the two inflated counters fall from 14,875,622 to 3,054,339 and from 11,821,581 to 180,146 (plus 192 missing-genus drops). Curated taxonomy output is byte-identical; the audit's per-record values are unchanged and only its rules column drops tags that had no effect.
- `scripts/03_build_marker_fastas.sh` no longer deletes gaps, N and IUPAC codes from sequences; like `boldkit markers` it only removes whitespace and uppercases, so both produce the same sequences and sequence filtering is left to QC. The Go `markers` command is unchanged.
- FASTA input with an empty header (`>` alone or followed only by whitespace) or with sequence data before the first header is now rejected with the offending line number. Previously the orphaned sequence was silently prepended to the next record (or dropped), so `qc`, `format`, `classify` and `split` could emit a chimeric sequence under a valid ID. Well-formed FASTA, including every marker FASTA written by `boldkit markers`, parses exactly as before.
- TSV input tolerates a leading UTF-8 byte-order mark, blank lines and a final line ending in CR without LF. A BOM previously hid the first header (`required headers missing`), a blank line was read as a one-column row (failing column checks or `markers`' field-count check), and the final line kept its trailing CR in the last field. Reported line numbers still count skipped blank lines. Well-formed TSV, including the BOLD snapshot TSV, parses exactly as before.
- `extract` treats null-token BINs and process IDs (`None`, `NA`, `NULL`) as missing, as it already did for every taxonomy rank. A TSV `None` BIN previously produced species names such as `Genus sp. None` shared by unrelated records; such records are now treated like any other record without a BIN: they cannot receive a `Genus sp. <BIN>` name, so by default they keep an empty species and end at genus (see the processid change above). Records without a process ID can't be linked to a sequence and are skipped, with a count in the log, instead of becoming a taxonomy leaf named `None` or an empty one. Parquet input already delivered nulls as empty values, so its output is unchanged.
- `markers` writes `marker_code` values that differ only by letter case (or by surrounding whitespace) to one FASTA file, named after the first spelling seen, and logs each merged variant. Previously `matK` and `MATK` produced two files that overwrite each other on case-insensitive filesystems (macOS, Windows), and `"COI-5P "` produced a separate `COI-5P_` file. Spellings are not changed otherwise, so existing marker file names stay as they were.
- Parquet input takes its header from the top-level Arrow schema fields and reads every chunk of every column. A nested (struct) column previously expanded into its leaf names, shifting every later header name against its values, and rows beyond a column's first chunk within a row group were misread. The `extract` and `markers` progress bars also no longer stop one row short on Parquet input. The flat BOLD snapshot schema reads exactly as before: `extract` output on the 27-Mar-2026 snapshot is byte-identical.

### Documentation
- The GitHub wiki is temporarily unmaintained and may not match current behaviour. Until it is updated, README, `boldkit <command> -help` and this CHANGELOG are the current documentation; the README no longer links to wiki pages.

## [v0.9.0]

Verified against v0.8.1 on the 27-Mar-2026 snapshot: extract and default split outputs are byte-identical; `sintax.fasta` differs only in 52 of 1,663,430 headers (homonym-disambiguated name spellings). For the benchmark library built with `-qc-gap-policy keep -qc-min-length 200 -qc-max-length 700 -placeholder-policy genus`, QC keeps 4,510,020 of 19,269,979 COI-5P records (against 3,051,369 under the default drop policy), `seen_train` grows to 1,753,000 references (from 1,696,585 in the v0.6.0-era library), and every classifier output carries the same 1,753,000 record IDs with the sequence form its tool requires.

### Added
- `split` writes `species_partitions.tsv` next to `split_report.json`: one sorted row per species with per-bucket record counts, total records and distinct barcode groups, so a target species' destination is directly visible without re-deriving it from the FASTA outputs. Records without a species label (or parked by the placeholder policy) are aggregated under `(unlabeled)` so every column reconciles exactly with the record counts in `split_report.json`.
- `-placeholder-policy keep|genus|exclude` on `extract`, `pipeline`, `split`, `classify` and `format`, backed by one shared placeholder detector (species containing an `sp`/`cf`/`aff` token, covering `Genus sp.`, `Genus sp. BOLD:…` and open-nomenclature names). `keep` (the default) preserves today's behaviour byte-for-byte. `genus` empties the species and keeps (or infers from the placeholder's first word) the genus: extract leaves the species cell empty instead of synthesising `Genus sp. …`, split moves placeholder-labelled records to `pretrain` so the species-keyed split never mixes granularities, and format lineages drop the species rank (the policy is recorded in `split_report.json` as `placeholder_policy`/`placeholder_records` and in the format report as `placeholders_excluded`). `exclude` drops placeholder records from the extract output and from classifier outputs entirely.
- Per-classifier sequence rendering: BLAST, Kraken2, SINTAX, RDP and IDTAXA outputs receive the cleaned form of every sequence (all `-` removed, terminal N runs trimmed, internal N and IUPAC codes preserved), while PROTAX outputs receive the framed form (terminal N, internal `-` preserved), so every reference is valid for its tool when QC runs with `-gap-policy keep`. Sequences that become identical after cleaning are counted (`identical_after_cleaning` in the format report and the log line), and the RDP and PROTAX CSV writers verify their record counts against the shared filters (record-ID parity).

### Changed
- SINTAX output now uses homonym-disambiguated taxonomy names (`Parent_Name` when the same name appears under different parents, matching the RDP and PROTAX writers, first occurrence keeps the plain name) and rank prefixes derived from each rank's name instead of lineage position. This deliberately changes the default `sintax.fasta` wherever cross-kingdom homonyms exist: SINTAX previously scored those taxa against a silently merged taxonomy. Outputs without homonyms are unchanged, and RDP and PROTAX outputs are unchanged.
- Barcode grouping in `split` uses one shared key in both the conflict check and the plan build: the cleaned form (gaps removed, terminal N runs trimmed) of the policy-cleaned sequence. A barcode aligned with different gap placements or terminal N padding no longer counts as two barcodes that can land in both training and test when QC runs with `-gap-policy keep`. Under the default `drop`/`merge` gap policies the key is exactly the previous policy-cleaned hash, so the default split is unchanged; without `-run-qc` the grouping key now also trims terminal N (gap and case variants were already grouped; terminal-N variants were not).
- `-require-ranks` now only filters and no longer controls the output rank schema. An empty `-require-ranks` keeps every record instead of silently dropping all of them, and a subset such as `genus,species` no longer shrinks output lineages: classifier outputs always use the standard seven ranks (kingdom→species). Records with missing intermediate ranks are kept — SINTAX/IDTAXA/PROTAX lineages skip the missing ranks, the PROTAX CSV writes empty cells, and RDP synthesizes `<parent>_unclassified_<rank>` placeholder nodes. Records with no name at any standard rank are still dropped and counted as `missing_ranks`. The default `-require-ranks` (all seven ranks) produces byte-identical output to v0.8.1.

### Documentation
- README now lists the stable artifacts of a `split` run (bucket FASTA names, `taxdump_pruned/`, `formatted/` layout, `species_partitions.tsv`, `split_report.json` fields) as an interface downstream tools can rely on.

## [v0.8.1]

Verified against v0.8.0 on the 27-Mar-2026 snapshot: `pipeline` and default `split` outputs are byte-identical.

### Fixed
- **Safe publication for every output.** Classifier format outputs, the QC output FASTA and report, `split_report.json`, the bioscan-5m curation report/audit, archives and release metadata all write to temp files and rename into place only after a checked flush. A failed rerun keeps the earlier good outputs; no zero-byte or partial files remain.
- **`PackageRelease` preserves its inputs.** Inputs (`nodes.dmp`, `names.dmp`, `taxid.map`, marker FASTAs, taxonomy TSV) are validated up front, archives are built from the original locations, and inputs are only consumed after the manifest and checksums succeed — a part-way failure leaves the inputs in place and a rerun with `-force` completes without manual cleanup.
- `classify -compress` rejects an existing archive up front unless `-force` is set, instead of redoing QC and formatting and then silently keeping the stale archive. `PackageDirGzip` keeps its skip-if-exists behaviour for releases.
- File copies check their flush results; a copy failure can no longer report success and cause a move to delete its source, and a failed overwrite keeps the previous copy.
- `-heldout-frac` semantics corrected: `0` holds out nothing, `1` holds out every unseen class (the documented behaviour; the default `0.5` split is unchanged).
- `split -run-qc` accepts duplicate process IDs in the raw input when `-qc-dedupe-ids` is set; duplicates remain a hard error without dedupe. A duplicate ID that QC will drop no longer marks a barcode as conflicting, so the surviving records keep their buckets and `conflict_records` is accurate, and a barcode genuinely shared between species is still detected when the copy QC keeps is not the first one in the file.
- `split` and `classify` resolve `-markers` names sanitized and case-insensitively, matching how `markers` writes files (`-markers coi-5p` finds `COI-5P.fasta`), and reject a directory holding two spellings of the same marker instead of silently picking one.
- Species labels are trimmed when loading the split label map, so surrounding whitespace no longer creates phantom species.
- With `-run-qc=false`, barcode groups compare uppercased, gap-free sequences, so case or gap variants of one barcode can no longer leak between training and test buckets.
- `classify` validates classifier names before QC or any output is written.
- `extract` rejects `-curate-report`/`-curate-audit` paths that resolve to the `-output` path, and the curation report/audit publish only after the extract output itself is published.

### Changed
- Release naming treats `.tsv.gz` as one extension: a gzipped taxonomy input now produces `taxonomy.<snapshot>.tsv.gz` instead of `taxonomy.tsv.<snapshot>.gz`.
- `SHA256SUMS.txt` is computed from the exact list of artifacts written by the run (archives, taxonomy gzip, `manifest.json`) instead of globbing the release directory, so it is complete and free of stale entries.
- The manifest `commit_hash` comes from build info or the injected version (suffixed `-dirty` for modified working trees) instead of running `git rev-parse` in the working directory.
- `split -h` documents that the at-least-one-training-barcode-group guarantee applies only to `-include-species` species.

## [v0.8.0]

### Added
- Configurable split thresholds: `-seen-min-records`, `-seen-min-bins`, `-test-cap`, `-test-frac`, `-val-frac-seen`, `-val-frac-unseen`, `-heldout-frac` on `split` (and the `SplitStrategy` config for library callers). Defaults reproduce the previous hardcoded BIOSCAN-5M assignment exactly, and `split_report.json` records the effective strategy.
- `split -include-species <file>` forces listed species into the seen training reference regardless of thresholds and guarantees them at least one training barcode group even when test/validation targets consume every group; `-holdout-species <file>` forces every record of the listed species into the heldout bucket. Include outranks holdout, and names missing from the input are counted in the report (`include_unknown`/`holdout_unknown`) with a warning.

### Changed
- Split logic moved from `cmd/` into `internal/split/` behind `SplitOne` + `Config`; QC settings pass through `qc.Config` directly.
- Classify logic moved into `internal/classify/` (`Classify` + `Config`, replacing an 18-parameter function), and pipeline/release logic into `internal/pipeline/` (`Run`, `PackageRelease`, `WriteManifest`, `WriteChecksums`); `SafeTag` moved to `internal/util`.

### Fixed
- Split planning now detects species conflicts before QC deduplication can hide them: a barcode shared by records with different species labels is excluded from classifier training (moved to `pretrain`) regardless of record order, and `split_report.json` reports `conflict_groups`/`conflict_records`.
- Split bucket FASTAs and pruned taxdump files are published transactionally (`.tmp` + rename with backup/restore): flush/close/publish failures propagate, existing outputs are preserved on failure, and a success report can no longer describe unwritten outputs.

## [v0.7.0]

### Added
- `-gap-policy keep`: frame-preserving gap handling for BOLD's aligned sequences — terminal gaps become `N`, internal gaps are preserved verbatim, terminal `N` runs are exempt from `-max-n`/`-max-ambig` and reported as `terminal_n`/`padded_records` in the QC report. Available on `qc`, `classify`, and `split`.
- `format -classifier protax` now emits `protax_refs.csv` per library in the PROTAX-SSL schema (`phylum,class,order,family,genus,species,dna_barcode`) with tree-wide homonym-disambiguated, comma-free taxon names. Existing protax FASTA/TSV outputs are unchanged. See the wiki's PROTAX-SSL page for the training workflow.

### Fixed
- Unknown classifier names (including mixed valid/invalid selections) are rejected before any output file is created; the unimplemented `dnasketch` option was removed from help.

## [v0.6.0]

### Added
- `-markers` flag on `markers` and `pipeline` to select a case-insensitive subset of markers (e.g. `COI-5P,MATK`); empty selects all, zero-match selections warn.
- `-gap-policy drop|merge` QC setting for gap handling with report counts; gaps are preserved verbatim through the marker stage and QC alone owns sequence filtering.

### Fixed
- Packaging now rejects existing release outputs without `-force` and preserves input files when publication fails (all-or-nothing with `.bak` restore).
- Per-marker skip when FASTA outputs already exist; zero-match marker warnings are now accurate.
- QC rejects output paths that alias the input FASTA — direct paths, absolute spelling variants, symlinks, and hard links — instead of truncating the input and reporting success.
- QC taxonomy-config failures (missing `taxid.map` / taxdump) no longer erase an existing output file.

### Changed
- Command logic moved from `cmd/` into `internal/` packages: `util`, `io`, `progress`, `taxonomy`, `markers`, `extract`, `qc`, and `format`.
- `markers` is now a faithful projection: every record of a selected marker is written (empty/null sequences become empty FASTA records).

## [v0.5.0]

### Added
- Parquet input support: `extract`, `markers`, and `pipeline` commands accept `.parquet` / `.parq` BOLD data files in addition to TSV.
- Auto-detection of input format by file extension — zero configuration required.
- `RowCount()` uses Parquet file metadata for instant row counts instead of line-scanning.
- Unit tests for Parquet row counting and format detection.
- Shell scripts `01_extract_taxonomy_from_bold.sh` and `03_build_marker_fastas.sh` now detect Parquet input and suggest the Go binary.

### Changed
- `extract` and `markers` refactored to use a unified `ParseRows()` API — both TSV and Parquet paths go through the same column-resolution logic.
- Help text updated from "BOLD TSV input" to "BOLD input file (TSV or Parquet)" across all commands.
- `pipeline` logs the detected input format on start.
- Added `github.com/parquet-go/parquet-go` dependency for Parquet reading.

## [v0.4.3]

### Fixed
- Shell scripts: AWK append mode (`>>`) changed to write mode (`>`) in `03_build_marker_fastas.sh` to prevent data duplication on re-runs.
- Shell scripts: Replaced GNU-specific `find -printf` in `05_generate_checksums.sh` with portable alternative (macOS/BSD compatible).
- Shell scripts: Fixed `repo_root` derivation in `06_generate_manifest.sh` to use `git rev-parse --show-toplevel`.
- Shell scripts: JSON output in `06_generate_manifest.sh` now uses Python `json.dumps` to prevent malformed JSON.
- Shell scripts: `subfamily` and `tribe` columns are now optional in `01_extract_taxonomy_from_bold.sh`.
- Shell scripts: Extended null handling from `None` to also cover `NULL` and `NA` in `01_extract_taxonomy_from_bold.sh`.
- Shell scripts: Directory existence checks in `04_package_reference_db.sh` are now conditional on whether the archive needs rebuilding.
- Shell scripts: Spinner process cleanup in `03_build_marker_fastas.sh` now uses `trap` to prevent orphaned processes on error.
- Shell scripts: Fixed help text in `boldkit.sh` referencing old name `bolddb-taxdump.sh`.
- Go: Manifest JSON in `pipeline.go` now uses `encoding/json` instead of `fmt.Sprintf` string interpolation.
- Go: Added depth guard (max 50) to recursive `disambiguate()` in `rdp_taxonomy.go` to prevent unbounded recursion.
- Go: `fileExists()` now returns `true` for zero-byte files.
- Go: Removed duplicate `openText` closure in `format.go` (consolidated to `openFasta`).
- Go: `sintaxLineage()` now logs a warning when ranks beyond species are silently dropped.
- Go: Removed unused `json` struct tags and dead `normalize()` function.

### Changed
- `.gitignore` updated with wildcard BOLD data patterns and `boldkit.wiki/`.
- Added `.gitattributes` with `* text=auto` and `*.sh text eol=lf` to prevent line-ending drift.

## [v0.4.2]

### Added
- Makefile with `build`, `test`, `lint`, `bench`, `cover`, `clean`, and `install` targets.
- `.golangci.yml` configuration for golangci-lint v2 (errcheck, govet, staticcheck, unused, misspell, gofmt).
- `version`, `--version`, `-v` subcommand with automatic version from git tags via ldflags.
- Version displayed in the usage banner.

### Changed
- CI pipeline: upgraded golangci-lint action v4 to v6, replaced `validate` job with `test` job (`make test`), removed redundant `go vet` step.
- Release archives now contain a binary named `boldkit` (or `boldkit.exe`) instead of `boldkit_<version>_<os>_<arch>`, simplifying install.
- `package.sh` now injects version via ldflags so release binaries report the correct version.
- Local builds output to `dist/boldkit` instead of the project root.

### Fixed
- `gofmt` formatting in `fasta.go`, `format.go`, `progress.go`.

## [v0.4.1]

### Added
- RDP taxonomy support in the `format` command.

### Fixed
- `countLines` now correctly returns 1 for files with no trailing newline.
- Fixed misleading indentation in PROTAX map writer block.

## [v0.4.0]

### Added
- Optional extraction curation profile: `bioscan-5m` (`extract` and `pipeline` pass-through).
- BIOSCAN extraction engine with placeholder normalization, genus/species consistency fixes, subfamily hole filling, BIN-aware canonical species reuse, and deterministic BIN conflict handling.
- Optional extraction curation trace outputs: JSON summary report and per-record audit TSV.
- Unit tests for BIOSCAN species parsing/resolution, conflict policy behavior, protocol fallback behavior, and report/audit generation.
- BIOSCAN BIN canonical species transfer applies only when a BIN has a single resolved species or a strict majority winner; tie/no-majority BINs are treated as conflicted.
- In `bioscan-5m` mode, provisional species fallback does not use `PROCESSID`; provisional labels require BIN.
- Usage details and examples are documented in wiki `Usage` and `Splits-and-BIOSCAN-5M`.

### Documentation
- README kept concise with a short BIOSCAN curation note and link to detailed workflow docs.
- Added new wiki page: `Splits-and-BIOSCAN-5M` (end-to-end BIOSCAN extraction curation + split workflow details).
- Updated wiki Home/Usage links to include the new BIOSCAN + split workflow page.

## [v0.3.0] - 2026-02-02

### Added
- New `split` command for open/closed-world library generation.
- End-to-end split workflow: optional QC, deterministic split assignment, taxdump pruning from `seen_train`, and classifier library formatting.
- New split outputs per marker: `seen_train/val/test`, `test_unseen/val_unseen/keys_unseen`, `other_heldout`, `pretrain`.
- New `split_report.json` with class/record counts and pruned taxid summary.

### Documentation
- Wiki `Usage` expanded with full `split` command documentation and a dedicated full pipeline + split workflow section.
- Added PROTAX status note in docs (currently under review while evaluating PROTAX-GPU and reference intake/build requirements).

## [v0.2.1] - 2026-01-27

### Added
- New `qc` command for FASTA filtering (length, ambiguity, invalid chars, dedupe, required taxonomy ranks).
- New `format` command to generate classifier-ready outputs (BLAST, Kraken2, SINTAX, RDP, IDTAXA, PROTAX).
- New `classify` pipeline that chains QC + format with per-classifier output directories.
- Optional compression of classifier outputs via `-compress`.
- Approximate progress bars for `qc` and `format`.
- Bash wrapper `scripts/07_classifier_pipeline.sh` with COI-5P defaults.

### Documentation
- Wiki updates for QC, format, classify, and the classifier pipeline script.
