package split

import (
	"crypto/md5"
	"fmt"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	"github.com/Doomsbay/BoldKit/internal/qc"
	"github.com/Doomsbay/BoldKit/internal/util"
)

type SplitStrategy struct {
	IncludeSpecies []string
	HoldoutSpecies []string
}

type barcodeUnit struct {
	hash  [16]byte
	count int
}

type barcodeGroup struct {
	label    string
	count    int
	conflict bool
}

type splitPlan struct {
	seqBucket       map[[16]byte]string
	conflicted      map[[16]byte]struct{}
	invalidIDs      map[string]struct{}
	speciesBarcodes map[string]int
}

type conflictReport struct {
	hashes  map[[16]byte]struct{}
	groups  int
	records int
}

func detectSequenceLabelConflicts(input string, labels map[string]string, invalidIDs map[string]struct{}, filter *qc.RecordFilter, skipDuplicateIDs bool) (conflictReport, error) {
	in, err := boldio.OpenInput(input)
	if err != nil {
		return conflictReport{}, fmt.Errorf("open input: %w", err)
	}
	defer func() {
		_ = in.Close()
	}()

	groups := make(map[[16]byte]barcodeGroup)
	seenAccepted := make(map[string]struct{})
	var key []byte
	err = boldio.ParseFasta(in, func(rec boldio.FASTARecord) error {
		if _, bad := invalidIDs[rec.ID]; bad {
			return nil
		}
		label, ok := labels[rec.ID]
		if !ok {
			return nil
		}
		clean, _, reason := filter.Accept(rec.ID, rec.Seq)
		if skipDuplicateIDs {
			if _, seen := seenAccepted[rec.ID]; seen {
				return nil
			}
			if reason == qc.RejectNone {
				seenAccepted[rec.ID] = struct{}{}
			}
		}
		key = util.CleanForSimilarity(key[:0], clean)
		if len(key) == 0 {
			return nil
		}
		hash := md5.Sum(key)
		group := groups[hash]
		if group.count == 0 {
			group.label = label
		} else if group.label != label {
			group.conflict = true
		}
		group.count++
		groups[hash] = group
		return nil
	})
	if err != nil {
		return conflictReport{}, err
	}

	report := conflictReport{hashes: make(map[[16]byte]struct{})}
	for hash, group := range groups {
		if !group.conflict {
			continue
		}
		report.hashes[hash] = struct{}{}
		report.groups++
		report.records += group.count
	}
	return report, nil
}

func speciesSet(names []string) map[string]struct{} {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set
}

func lessHash(a, b [16]byte) bool {
	for i := 0; i < len(a); i++ {
		if a[i] < b[i] {
			return true
		}
		if a[i] > b[i] {
			return false
		}
	}
	return false
}
