package split

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestAllocationTargetsMatchBIOSCAN5MFormulas(t *testing.T) {
	for _, tc := range []struct{ n, target, upper int }{
		{7, 0, 0}, {8, 4, 4}, {12, 5, 5}, {92, 25, 32}, {93, 25, 32},
	} {
		if got := testTarget(tc.n); got != float64(tc.target) {
			t.Errorf("testTarget(%d) = %v, want %d", tc.n, got, tc.target)
		}
		if got := testUpper(tc.n); got != float64(tc.upper) {
			t.Errorf("testUpper(%d) = %v, want %d", tc.n, got, tc.upper)
		}
	}
	for _, tc := range []struct{ b, cap int }{{2, 0}, {3, 1}, {5, 2}, {47, 16}} {
		if got := testBarcodeUpper(tc.b); got != float64(tc.cap) {
			t.Errorf("testBarcodeUpper(%d) = %v, want %d", tc.b, got, tc.cap)
		}
	}
}

func fixtureUnits(sizes ...int) []barcodeUnit {
	units := make([]barcodeUnit, len(sizes))
	for i, s := range sizes {
		units[i] = barcodeUnit{hash: [16]byte{byte(i)}, count: s}
	}
	return units
}

func selectedIndexes(selected []barcodeUnit) []int {
	idx := make([]int, len(selected))
	for i, u := range selected {
		idx[i] = int(u.hash[0])
	}
	slices.Sort(idx)
	return idx
}

func TestAllocateBarcodesMatchesReferenceOnDeterministicPaths(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rule  allocRule
		sizes []int
		want  []int
	}{
		{"fallback takes the first barcode even above the upper bound", seenTestRule, []int{9, 11}, []int{0}},
		{"between criteria keeps the barcode nearer the target", seenTestRule, []int{10, 12, 14}, []int{1}},
		{"last barcode under the barcode cap", seenTestRule, []int{2, 3, 5}, []int{1}},
		{"selection below the lower bound is discarded", seenTestRule, []int{2, 2, 2, 2}, nil},
		{"no barcode fits", seenTestRule, []int{1, 7}, nil},
		{"seen val between criteria", seenValRule, []int{2, 3, 40}, []int{0}},
		{"seen val last barcode among equal sizes", seenValRule, []int{1, 1, 30}, []int{1}},
		{"seen val skips species under 20 records", seenValRule, []int{2, 3, 5}, nil},
		{"unseen val first fallback", unseenValRule, []int{4, 12}, []int{0}},
		{"unseen test option then last barcode", unseenTestRule, []int{1, 2, 2, 3, 10}, []int{2, 3}},
		{"unseen val last barcode", unseenValRule, []int{1, 2, 2, 3, 10}, []int{3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := selectedIndexes(allocateBarcodes("Aus bus", fixtureUnits(tc.sizes...), tc.rule))
			if len(tc.want) == 0 && len(got) == 0 {
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("selected %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAllocateBarcodesInvariants(t *testing.T) {
	gen := rand.New(rand.NewPCG(42, 7))
	rules := map[string]allocRule{"test": seenTestRule, "val": seenValRule, "unseen-val": unseenValRule}
	for trial := 0; trial < 2000; trial++ {
		sizes := make([]int, 1+gen.IntN(12))
		for i := range sizes {
			sizes[i] = 1 + gen.IntN(1+gen.IntN(30))
		}
		units := fixtureUnits(sizes...)
		species := fmt.Sprintf("Aus sp%d", trial)
		for name, rule := range rules {
			selected := allocateBarcodes(species, units, rule)
			if len(units) == 1 && len(selected) > 0 {
				t.Fatalf("%s %v: took the only barcode", name, sizes)
			}
			if len(selected) > 0 && len(selected) == len(units) {
				t.Fatalf("%s %v: took every barcode", name, sizes)
			}
			total, seen := 0, map[byte]bool{}
			for _, u := range selected {
				if seen[u.hash[0]] {
					t.Fatalf("%s %v: barcode selected twice", name, sizes)
				}
				seen[u.hash[0]] = true
				total += u.count
			}
			n := 0
			for _, s := range sizes {
				n += s
			}
			if len(selected) > 0 && float64(total) < rule.lower(n) {
				t.Fatalf("%s %v: kept %d records below lower bound %v", name, sizes, total, rule.lower(n))
			}
			shuffled := slices.Clone(units)
			gen.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
			if again := allocateBarcodes(species, shuffled, rule); !slices.Equal(selectedIndexes(again), selectedIndexes(selected)) {
				t.Fatalf("%s %v: selection depends on input order", name, sizes)
			}
		}
	}
}

func TestAllocateBarcodesDrawsPerSpecies(t *testing.T) {
	units := fixtureUnits(1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1)
	distinct := map[string]bool{}
	for i := 0; i < 50; i++ {
		distinct[fmt.Sprint(selectedIndexes(allocateBarcodes(fmt.Sprintf("Aus sp%d", i), units, seenTestRule)))] = true
	}
	if len(distinct) < 2 {
		t.Fatalf("every species drew the same barcodes: %v", distinct)
	}
}
