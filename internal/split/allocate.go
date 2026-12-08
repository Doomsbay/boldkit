package split

import (
	"crypto/md5"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"sort"
)

type allocRule struct {
	seed         uint64
	target       func(n int) float64
	lower        func(n int) float64
	upper        func(n int) float64
	barcodeUpper func(b int) float64
	softUpper    float64
	softUpper2   float64
}

func testTarget(n int) float64 {
	if n < 8 {
		return 0
	}
	return float64(minInt(4+(n-8)/4, 25))
}

func testUpper(n int) float64 {
	if n < 8 {
		return 0
	}
	return float64(4 + (n-8)/3)
}

func testBarcodeUpper(b int) float64 {
	if b < 3 {
		return 0
	}
	return float64(1 + (b-2)/3)
}

func fractionRule(seed uint64, frac float64, minRecords int) allocRule {
	return allocRule{
		seed: seed,
		target: func(n int) float64 {
			if n < minRecords {
				return 0
			}
			return frac * float64(n)
		},
		lower:        func(int) float64 { return 0 },
		upper:        func(n int) float64 { return 2 * frac * float64(n) },
		barcodeUpper: func(b int) float64 { return frac * float64(b) },
		softUpper:    1.1,
		softUpper2:   1.1,
	}
}

func testRule(seed uint64) allocRule {
	return allocRule{
		seed:         seed,
		target:       testTarget,
		lower:        func(int) float64 { return 3 },
		upper:        testUpper,
		barcodeUpper: testBarcodeUpper,
		softUpper:    1.1,
		softUpper2:   1.0,
	}
}

var (
	seenTestRule   = testRule(1)
	seenValRule    = fractionRule(3, 0.05, 20)
	unseenTestRule = testRule(5)
	unseenValRule  = fractionRule(7, 0.20, 0)
)

func sortUnits(units []barcodeUnit) {
	sort.Slice(units, func(i, j int) bool {
		if units[i].count != units[j].count {
			return units[i].count < units[j].count
		}
		return lessHash(units[i].hash, units[j].hash)
	})
}

func speciesRNG(seed uint64, species string) *rand.Rand {
	sum := md5.Sum([]byte(species))
	return rand.New(rand.NewPCG(seed^binary.LittleEndian.Uint64(sum[:8]), binary.LittleEndian.Uint64(sum[8:])))
}

func allocateBarcodes(species string, units []barcodeUnit, rule allocRule) []barcodeUnit {
	n := 0
	for _, u := range units {
		n += u.count
	}
	target := rule.target(n)
	if target == 0 || len(units) <= 1 {
		return nil
	}
	lower := rule.lower(n)
	upper := rule.upper(n)
	barcodeUpper := rule.barcodeUpper(len(units))

	remaining := append([]barcodeUnit(nil), units...)
	sortUnits(remaining)
	rng := speciesRNG(rule.seed, species)
	cumsum := make([]float64, len(remaining))
	var selected []barcodeUnit
	alloc := 0.0

	for {
		acc := 0
		for i, u := range remaining {
			acc += u.count
			cumsum[i] = float64(acc)
		}
		cumsum = cumsum[:len(remaining)]
		size := func(i int) float64 { return float64(remaining[i].count) }

		var options []int
		for i := range remaining {
			if size(i) <= target-alloc && cumsum[i] >= target*rule.softUpper-alloc {
				options = append(options, i)
			}
		}

		idx := -1
		switch {
		case len(options) == 0:
			anyFits := false
			for i := range remaining {
				if size(i) <= target {
					anyFits = true
					break
				}
			}
			switch {
			case alloc == 0 && !anyFits:
				if size(0) >= lower && size(0) < float64(n)/2 {
					idx = 0
				}
			case size(0) > target*rule.softUpper2-alloc:
				if size(0) <= (target-alloc)/2 && alloc+size(0) <= upper {
					idx = 0
				}
			default:
				cut := -1
				for i := range remaining {
					if cumsum[i] >= target*rule.softUpper-alloc {
						cut = i
						break
					}
				}
				if cut < 0 || alloc+size(cut) > upper {
					break
				}
				idx = cut
				if cut > 0 && math.Abs(alloc+size(cut-1)-target) < math.Abs(target-(alloc+size(cut))) {
					idx = cut - 1
				}
			}
		case float64(len(selected)+1) >= barcodeUpper:
			cut := 0
			for i := range remaining {
				if size(i) <= target-alloc {
					cut = i
				}
			}
			idx = cut
			if cut < len(remaining)-1 &&
				math.Abs(alloc+size(cut+1)-target) < math.Abs(target-(alloc+size(cut))) &&
				alloc+size(cut+1) <= upper {
				idx = cut + 1
			}
		default:
			lo, hi := len(options)/2, len(options)
			if hi <= lo {
				lo, hi = max(lo-1, 0), min(hi+1, len(options))
			}
			idx = options[lo+rng.IntN(hi-lo)]
		}
		if idx < 0 {
			break
		}

		selected = append(selected, remaining[idx])
		alloc += size(idx)
		if alloc >= target {
			break
		}
		remaining = append(remaining[:idx], remaining[idx+1:]...)
		if float64(len(selected)) >= barcodeUpper {
			break
		}
	}
	if alloc < lower {
		return nil
	}
	return selected
}
