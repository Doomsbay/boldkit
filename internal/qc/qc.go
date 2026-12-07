package qc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	boldprogress "github.com/Doomsbay/BoldKit/internal/progress"
	"github.com/Doomsbay/BoldKit/internal/util"
)

const (
	GapPolicyDrop  = "drop"
	GapPolicyMerge = "merge"
	GapPolicyKeep  = "keep"
)

const writerBufferSize = 1 << 20

type Config struct {
	MinLen       int
	MaxLen       int
	MaxN         int
	MaxAmbig     int
	MaxInvalid   int
	GapPolicy    string
	DedupeSeqs   bool
	DedupeIDs    bool
	RequireRanks []string
	TaxdumpDir   string
	TaxidMapPath string
	OutputPath   string
	ReportPath   string
	Progress     bool
}

type Stats struct {
	Total          int `json:"total"`
	Written        int `json:"written"`
	MissingTaxID   int `json:"missing_taxid"`
	MissingRanks   int `json:"missing_ranks"`
	TooShort       int `json:"too_short"`
	TooLong        int `json:"too_long"`
	TooManyN       int `json:"too_many_n"`
	TooManyAmbig   int `json:"too_many_ambig"`
	TooManyInvalid int `json:"too_many_invalid"`
	Gapped         int `json:"gapped"`
	DupeSeq        int `json:"duplicate_sequence"`
	DupeID         int `json:"duplicate_id"`
	TerminalN      int `json:"terminal_n"`
	PaddedRecords  int `json:"padded_records"`
}

func RunQC(input string, cfg Config) error {
	in, counter, err := boldio.OpenInputWithCounter(input)
	if err != nil {
		return fmt.Errorf("open input: %w", err)
	}
	defer func() {
		_ = in.Close()
	}()

	var bar *boldprogress.ByteProgress
	var lastCount int64
	if cfg.Progress {
		total := boldio.FileSize(input)
		bar = boldprogress.NewByte(total, "qc (approx)")
	}

	if err := rejectAliasedOutput(input, cfg.OutputPath); err != nil {
		return fmt.Errorf("validate output: %w", err)
	}

	filter, err := NewRecordFilter(cfg)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(cfg.OutputPath), 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}
	out, err := boldio.CreateAtomic(cfg.OutputPath)
	if err != nil {
		return fmt.Errorf("create output: %w", err)
	}
	writer := bufio.NewWriterSize(out, writerBufferSize)
	committed := false
	defer func() {
		if !committed {
			out.Abort()
		}
	}()

	stats := Stats{}
	seenSeqs := make(map[string]struct{})
	seenIDs := make(map[string]struct{})

	err = boldio.ParseFasta(in, func(rec boldio.FASTARecord) error {
		stats.Total++
		if rec.ID == "" {
			stats.MissingTaxID++
			updateByteProgress(bar, counter, &lastCount)
			return nil
		}

		clean, counts, reason := filter.Accept(rec.ID, rec.Seq)
		switch reason {
		case RejectTaxID:
			stats.MissingTaxID++
		case RejectRanks:
			stats.MissingRanks++
		case RejectGapped:
			stats.Gapped++
		case RejectShort:
			stats.TooShort++
		case RejectLong:
			stats.TooLong++
		case RejectN:
			stats.TooManyN++
		case RejectAmbig:
			stats.TooManyAmbig++
		case RejectInvalid:
			stats.TooManyInvalid++
		case RejectNone:
			dupSeq := false
			if cfg.DedupeSeqs {
				_, dupSeq = seenSeqs[string(clean)]
			}
			dupID := false
			if cfg.DedupeIDs {
				_, dupID = seenIDs[rec.ID]
			}
			if dupSeq {
				stats.DupeSeq++
				updateByteProgress(bar, counter, &lastCount)
				return nil
			}
			if dupID {
				stats.DupeID++
				updateByteProgress(bar, counter, &lastCount)
				return nil
			}
			if cfg.DedupeSeqs {
				seenSeqs[string(clean)] = struct{}{}
			}
			if cfg.DedupeIDs {
				seenIDs[rec.ID] = struct{}{}
			}

			if _, err := writer.WriteString(">" + rec.ID + "\n"); err != nil {
				return fmt.Errorf("write header: %w", err)
			}
			if _, err := writer.Write(clean); err != nil {
				return fmt.Errorf("write seq: %w", err)
			}
			if _, err := writer.WriteString("\n"); err != nil {
				return fmt.Errorf("write newline: %w", err)
			}
			stats.Written++
			if counts.TerminalN > 0 {
				stats.TerminalN += counts.TerminalN
			}
			if counts.TerminalConverted > 0 {
				stats.PaddedRecords++
			}
		}
		updateByteProgress(bar, counter, &lastCount)
		return nil
	})
	if err != nil {
		return err
	}
	updateByteProgress(bar, counter, &lastCount)
	if bar != nil {
		bar.Finish()
	}

	if err := writer.Flush(); err != nil {
		return fmt.Errorf("flush output: %w", err)
	}
	if err := out.Commit(); err != nil {
		return err
	}
	committed = true

	if cfg.ReportPath != "" {
		if err := WriteReport(cfg.ReportPath, stats); err != nil {
			return err
		}
	}
	util.Logf("qc: total=%d kept=%d drop taxid=%d ranks=%d short=%d long=%d n=%d ambig=%d invalid=%d gaps=%d dup-seq=%d dup-id=%d",
		stats.Total, stats.Written, stats.MissingTaxID, stats.MissingRanks, stats.TooShort, stats.TooLong, stats.TooManyN, stats.TooManyAmbig, stats.TooManyInvalid, stats.Gapped, stats.DupeSeq, stats.DupeID)
	return nil
}

type SeqCounts struct {
	N                 int
	Ambig             int
	Invalid           int
	Gapped            int
	Bases             int
	TerminalN         int
	TerminalConverted int
}

func rejectAliasedOutput(input, output string) error {
	same := filepath.Clean(input) == filepath.Clean(output)
	if !same {
		inAbs, err := filepath.Abs(input)
		if err != nil {
			return fmt.Errorf("resolve input path: %w", err)
		}
		outAbs, err := filepath.Abs(output)
		if err != nil {
			return fmt.Errorf("resolve output path: %w", err)
		}
		same = inAbs == outAbs
	}
	if !same {
		inInfo, err := os.Stat(input)
		if err != nil {
			return fmt.Errorf("stat input: %w", err)
		}
		outInfo, err := os.Stat(output)
		if err != nil {
			if !os.IsNotExist(err) {
				return fmt.Errorf("stat output: %w", err)
			}
		} else {
			same = os.SameFile(inInfo, outInfo)
		}
	}
	if same {
		return fmt.Errorf("output %q refers to the input FASTA", output)
	}
	return nil
}

func ValidateGapPolicy(policy string) error {
	switch policy {
	case GapPolicyDrop, GapPolicyMerge, GapPolicyKeep:
		return nil
	default:
		return fmt.Errorf("gap-policy must be one of: %s, %s, %s", GapPolicyDrop, GapPolicyMerge, GapPolicyKeep)
	}
}

func CleanSequenceForPolicy(gapPolicy string, seq []byte) ([]byte, SeqCounts) {
	if gapPolicy == GapPolicyKeep {
		return CleanSequenceKeep(seq)
	}
	return CleanSequence(seq)
}

func CleanSequence(seq []byte) ([]byte, SeqCounts) {
	clean := make([]byte, 0, len(seq))
	counts := SeqCounts{}
	first, last := -1, -1
	for _, c := range seq {
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		switch {
		case isACGTBase(c):
			counts.Bases++
			if first < 0 {
				first = len(clean)
			}
			last = len(clean)
		case c == 'N':
			counts.N++
		case isIUPACAmbig(c):
			counts.Ambig++
		case c == '-':
			counts.Gapped++
			continue
		case c == '\r' || c == '\n' || c == '\t' || c == ' ':
			continue
		default:
			counts.Invalid++
			c = 'N'
		}
		clean = append(clean, c)
	}
	if first < 0 {
		return clean[:0], counts
	}
	return clean[first : last+1], counts
}

func CleanSequenceKeep(seq []byte) ([]byte, SeqCounts) {
	clean := make([]byte, 0, len(seq))
	for _, c := range seq {
		if c == '\r' || c == '\n' || c == '\t' || c == ' ' {
			continue
		}
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		clean = append(clean, c)
	}
	counts := SeqCounts{}

	left := 0
	for left < len(clean) && !isACGTBase(clean[left]) {
		left++
	}
	right := len(clean)
	for right > left && !isACGTBase(clean[right-1]) {
		right--
	}

	for i := 0; i < left; i++ {
		countTerminal(clean, i, &counts)
	}
	for i := right; i < len(clean); i++ {
		countTerminal(clean, i, &counts)
	}

	for i := left; i < right; i++ {
		switch c := clean[i]; {
		case isACGTBase(c):
			counts.Bases++
		case c == 'N':
			counts.N++
		case c == '-':
			counts.Gapped++
		case isIUPACAmbig(c):
			counts.Ambig++
		default:
			clean[i] = 'N'
			counts.Invalid++
		}
	}
	return clean, counts
}

func countTerminal(clean []byte, i int, counts *SeqCounts) {
	counts.TerminalN++
	if clean[i] == '-' {
		counts.Gapped++
	}
	if clean[i] != 'N' {
		clean[i] = 'N'
		counts.TerminalConverted++
	}
}

func isACGTBase(c byte) bool {
	return c == 'A' || c == 'C' || c == 'G' || c == 'T'
}

func isIUPACAmbig(c byte) bool {
	switch c {
	case 'R', 'Y', 'S', 'W', 'K', 'M', 'B', 'D', 'H', 'V':
		return true
	}
	return false
}

func WriteReport(path string, stats Stats) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create report dir: %w", err)
	}
	af, err := boldio.CreateAtomic(path)
	if err != nil {
		return fmt.Errorf("create report: %w", err)
	}
	enc := json.NewEncoder(af)
	enc.SetIndent("", "  ")
	if err := enc.Encode(stats); err != nil {
		af.Abort()
		return fmt.Errorf("write report: %w", err)
	}
	if err := af.Commit(); err != nil {
		return fmt.Errorf("finalize report: %w", err)
	}
	return nil
}

func updateByteProgress(bar *boldprogress.ByteProgress, counter *boldio.CountReader, last *int64) {
	if bar == nil || counter == nil || last == nil {
		return
	}
	cur := counter.Count()
	delta := cur - *last
	if delta <= 0 {
		return
	}
	bar.Add(delta)
	*last = cur
}
