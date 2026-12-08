package split

import (
	"crypto/md5"
	"fmt"
	"math"
	"sort"

	boldio "github.com/Doomsbay/BoldKit/internal/io"
	boldtaxonomy "github.com/Doomsbay/BoldKit/internal/taxonomy"
	"github.com/Doomsbay/BoldKit/internal/util"
)

const (
	unseenMinRecords  = 8
	valTailMinRecords = 7
	valTailMaxRecords = 20
	valTailFrac       = 0.05
)

type speciesUnits struct {
	name   string
	genus  string
	units  []barcodeUnit
	total  int
	forced bool
}

func buildBioscanPlan(input string, labels, genera map[string]string, invalidIDs map[string]struct{}, preConflicted map[[16]byte]struct{}, strategy SplitStrategy) (splitPlan, splitStats, error) {
	in, err := boldio.OpenInput(input)
	if err != nil {
		return splitPlan{}, splitStats{}, fmt.Errorf("open input: %w", err)
	}
	defer func() {
		_ = in.Close()
	}()

	barcodeGroups := make(map[[16]byte]barcodeGroup, 1<<20)
	genusCounts := make(map[string]map[string]int)
	stats := splitStats{}
	var key []byte

	err = boldio.ParseFasta(in, func(rec boldio.FASTARecord) error {
		stats.TotalRecords++
		if _, bad := invalidIDs[rec.ID]; bad {
			return nil
		}
		label, ok := labels[rec.ID]
		if !ok {
			invalidIDs[rec.ID] = struct{}{}
			return nil
		}
		if boldtaxonomy.IsNonUniquePlaceholder(label) {
			invalidIDs[rec.ID] = struct{}{}
			stats.NonUniqueRecords++
			return nil
		}
		counts := genusCounts[label]
		if counts == nil {
			counts = make(map[string]int, 1)
			genusCounts[label] = counts
		}
		counts[genera[rec.ID]]++

		key = util.CleanForSimilarity(key[:0], rec.Seq)
		hash := md5.Sum(key)
		group := barcodeGroups[hash]
		if group.count == 0 {
			group.label = label
		} else if group.label != label {
			group.conflict = true
		}
		group.count++
		barcodeGroups[hash] = group
		return nil
	})
	if err != nil {
		return splitPlan{}, splitStats{}, err
	}

	conflicted := make(map[[16]byte]struct{})
	bySpecies := make(map[string]*speciesUnits)
	for hash, group := range barcodeGroups {
		_, pre := preConflicted[hash]
		if group.conflict || pre {
			conflicted[hash] = struct{}{}
			stats.ConflictRecords += group.count
			continue
		}
		sp := bySpecies[group.label]
		if sp == nil {
			sp = &speciesUnits{name: group.label, genus: majorityGenus(genusCounts[group.label])}
			bySpecies[group.label] = sp
		}
		sp.units = append(sp.units, barcodeUnit{hash: hash, count: group.count})
		sp.total += group.count
	}
	stats.ConflictGroups = len(conflicted)
	if len(conflicted) > 0 {
		util.Logf("split: %d barcode groups span multiple species labels (moved to %s)", len(conflicted), bucketPretrain)
	}
	if stats.NonUniqueRecords > 0 {
		util.Logf("split: %d records with non-unique placeholder names (moved to %s)", stats.NonUniqueRecords, bucketPretrain)
	}

	includeSet := speciesSet(strategy.IncludeSpecies)
	holdoutSet := speciesSet(strategy.HoldoutSpecies)
	for name := range includeSet {
		if _, ok := bySpecies[name]; !ok {
			stats.IncludeUnknown++
		}
	}
	for name := range holdoutSet {
		if _, ok := bySpecies[name]; !ok {
			stats.HoldoutUnknown++
		}
	}
	if stats.IncludeUnknown > 0 || stats.HoldoutUnknown > 0 {
		util.Logf("split: %d include and %d holdout species not found among input species", stats.IncludeUnknown, stats.HoldoutUnknown)
	}

	names := make([]string, 0, len(bySpecies))
	for name := range bySpecies {
		names = append(names, name)
	}
	sort.Strings(names)

	var seen, novel []*speciesUnits
	seenGenera := make(map[string]struct{})
	seqBucket := make(map[[16]byte]string, len(barcodeGroups))
	for _, name := range names {
		sp := bySpecies[name]
		sortUnits(sp.units)
		switch {
		case isIn(holdoutSet, name):
			stats.ForcedHeldoutClasses++
			stats.HeldoutClasses++
			assignAll(seqBucket, sp.units, bucketHeldout)
		case isIn(includeSet, name):
			stats.ForcedSeenClasses++
			sp.forced = true
			seen = append(seen, sp)
		case boldtaxonomy.IsNovelSpecies(sp.genus, name):
			novel = append(novel, sp)
		default:
			seen = append(seen, sp)
		}
	}
	for _, sp := range seen {
		if sp.genus != "" {
			seenGenera[sp.genus] = struct{}{}
		}
	}
	stats.SeenClasses = len(seen)

	var unseen []*speciesUnits
	for _, sp := range novel {
		if _, known := seenGenera[sp.genus]; known && sp.genus != "" && sp.total >= unseenMinRecords {
			unseen = append(unseen, sp)
			continue
		}
		stats.HeldoutClasses++
		assignAll(seqBucket, sp.units, bucketHeldout)
	}
	stats.UnseenClasses = len(unseen)
	stats.TotalClasses = len(bySpecies)

	assignSeen(seqBucket, seen)
	for _, sp := range unseen {
		rest := assignSelected(seqBucket, sp.units, allocateBarcodes(sp.name, sp.units, unseenTestRule), bucketUnseenTest)
		rest = assignSelected(seqBucket, rest, allocateBarcodes(sp.name, rest, unseenValRule), bucketUnseenVal)
		assignAll(seqBucket, rest, bucketUnseenKeys)
	}

	speciesBarcodes := make(map[string]int, len(bySpecies))
	for name, sp := range bySpecies {
		speciesBarcodes[name] = len(sp.units)
	}
	return splitPlan{
		seqBucket:       seqBucket,
		conflicted:      conflicted,
		invalidIDs:      invalidIDs,
		speciesBarcodes: speciesBarcodes,
	}, stats, nil
}

func assignSeen(seqBucket map[[16]byte]string, seen []*speciesUnits) {
	type candidate struct {
		sp        *speciesUnits
		rest      []barcodeUnit
		remaining int
		testTaken int
	}
	singletons := 0
	candidates := make([]candidate, 0, len(seen))
	for _, sp := range seen {
		if sp.total == 1 {
			singletons++
			assignAll(seqBucket, sp.units, bucketSeenTrain)
			continue
		}
		test := allocateBarcodes(sp.name, sp.units, seenTestRule)
		rest := assignSelected(seqBucket, sp.units, test, bucketSeenTest)
		candidates = append(candidates, candidate{sp: sp, rest: rest, remaining: sp.total - countRecords(test), testTaken: countRecords(test)})
	}

	smallPool := singletons
	for i := range candidates {
		c := &candidates[i]
		if c.remaining < valTailMaxRecords {
			smallPool += c.remaining
		}
		c.rest = assignSelected(seqBucket, c.rest, allocateBarcodes(c.sp.name, c.rest, seenValRule), bucketSeenVal)
	}

	tailTarget := math.RoundToEven(valTailFrac * float64(smallPool))
	tailTaken := 0
	for i := range candidates {
		c := &candidates[i]
		if c.remaining >= valTailMaxRecords || c.remaining < valTailMinRecords {
			continue
		}
		if float64(c.testTaken) > testTarget(c.remaining+c.testTaken) {
			continue
		}
		if len(c.rest) == 0 || c.rest[0].count > 1 {
			continue
		}
		seqBucket[c.rest[0].hash] = bucketSeenVal
		c.rest = c.rest[1:]
		tailTaken++
		if float64(tailTaken) >= tailTarget {
			break
		}
	}

	for _, c := range candidates {
		assignAll(seqBucket, c.rest, bucketSeenTrain)
	}
}

func assignSelected(seqBucket map[[16]byte]string, units, selected []barcodeUnit, bucket string) []barcodeUnit {
	if len(selected) == 0 {
		return units
	}
	chosen := make(map[[16]byte]struct{}, len(selected))
	for _, u := range selected {
		chosen[u.hash] = struct{}{}
		seqBucket[u.hash] = bucket
	}
	rest := make([]barcodeUnit, 0, len(units)-len(selected))
	for _, u := range units {
		if _, ok := chosen[u.hash]; !ok {
			rest = append(rest, u)
		}
	}
	return rest
}

func assignAll(seqBucket map[[16]byte]string, units []barcodeUnit, bucket string) {
	for _, u := range units {
		seqBucket[u.hash] = bucket
	}
}

func countRecords(units []barcodeUnit) int {
	n := 0
	for _, u := range units {
		n += u.count
	}
	return n
}

func majorityGenus(counts map[string]int) string {
	best, bestCount := "", -1
	for genus, n := range counts {
		if n > bestCount || (n == bestCount && genus < best) {
			best, bestCount = genus, n
		}
	}
	return best
}

func isIn(set map[string]struct{}, name string) bool {
	_, ok := set[name]
	return ok
}
