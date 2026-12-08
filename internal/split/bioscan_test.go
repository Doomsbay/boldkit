package split

import (
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Doomsbay/BoldKit/internal/util"
)

type bioscanSpecies struct {
	genus, species string
	barcodes       []int
}

type bioscanFixture struct {
	input   string
	labels  map[string]string
	genera  map[string]string
	records map[string][]string
	seqs    map[string]string
}

func fixtureSequence(i int) string {
	b := make([]byte, 12)
	for j := range b {
		b[j] = "ACGT"[(i>>(2*j))&3]
	}
	return string(b)
}

func writeBioscanFixture(t *testing.T, species []bioscanSpecies, unlabeled int) bioscanFixture {
	t.Helper()
	fx := bioscanFixture{labels: map[string]string{}, genera: map[string]string{}, records: map[string][]string{}, seqs: map[string]string{}}
	var fasta strings.Builder
	barcode, rec := 0, 0
	for _, sp := range species {
		for _, size := range sp.barcodes {
			seq := fixtureSequence(barcode)
			barcode++
			for k := 0; k < size; k++ {
				id := fmt.Sprintf("R%04d", rec)
				rec++
				fmt.Fprintf(&fasta, ">%s\n%s\n", id, seq)
				fx.labels[id] = sp.species
				fx.genera[id] = sp.genus
				fx.records[sp.species] = append(fx.records[sp.species], id)
				fx.seqs[id] = seq
			}
		}
	}
	for k := 0; k < unlabeled; k++ {
		id := fmt.Sprintf("U%04d", k)
		seq := fixtureSequence(barcode)
		barcode++
		fmt.Fprintf(&fasta, ">%s\n%s\n", id, seq)
		fx.records[""] = append(fx.records[""], id)
		fx.seqs[id] = seq
	}
	fx.input = filepath.Join(t.TempDir(), "input.fasta")
	if err := os.WriteFile(fx.input, []byte(fasta.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return fx
}

func (fx bioscanFixture) buckets(plan splitPlan, species string) map[string]int {
	out := map[string]int{}
	for _, id := range fx.records[species] {
		bucket := bucketPretrain
		if _, bad := plan.invalidIDs[id]; !bad {
			if _, ok := fx.labels[id]; ok {
				if mapped, ok := plan.seqBucket[md5.Sum(util.CleanForSimilarity(nil, []byte(fx.seqs[id])))]; ok {
					bucket = mapped
				}
			}
		}
		out[bucket]++
	}
	return out
}

func onlyIn(buckets map[string]int, allowed ...string) bool {
	for bucket := range buckets {
		ok := false
		for _, a := range allowed {
			ok = ok || bucket == a
		}
		if !ok {
			return false
		}
	}
	return true
}

var bioscanFixtureSpecies = []bioscanSpecies{
	{"Aus", "Aus bus", []int{2, 4, 6, 8}},
	{"Aus", "Aus sp. BOLD:AAA0001", []int{3, 3, 4}},
	{"Bus", "Bus sp. BOLD:AAA0002", []int{5, 5}},
	{"Aus", "Aus sp. BOLD:AAA0003", []int{2, 3}},
	{"Aus", "Aus sp.", []int{3}},
	{"Aus", "Aus cf. bus", []int{2}},
	{"Cus", "Cus dus", []int{1}},
}

func TestBioscanPlanAssignsPaperSpeciesSets(t *testing.T) {
	fx := writeBioscanFixture(t, bioscanFixtureSpecies, 2)
	plan, stats, err := buildBioscanPlan(fx.input, fx.labels, fx.genera, map[string]struct{}{}, nil, SplitStrategy{})
	if err != nil {
		t.Fatal(err)
	}

	seen := fx.buckets(plan, "Aus bus")
	if !onlyIn(seen, bucketSeenTrain, bucketSeenVal, bucketSeenTest) || seen[bucketSeenTrain] == 0 || seen[bucketSeenTest] == 0 {
		t.Errorf("scientific name: got %v, want seen buckets with test and train records", seen)
	}
	if got := fx.buckets(plan, "Cus dus"); got[bucketSeenTrain] != 1 {
		t.Errorf("seen singleton: got %v, want seen_train", got)
	}
	unseen := fx.buckets(plan, "Aus sp. BOLD:AAA0001")
	if !onlyIn(unseen, bucketUnseenTest, bucketUnseenVal, bucketUnseenKeys) || unseen[bucketUnseenKeys] == 0 {
		t.Errorf("placeholder in a seen genus with 10 records: got %v, want unseen buckets", unseen)
	}
	for _, name := range []string{"Bus sp. BOLD:AAA0002", "Aus sp. BOLD:AAA0003"} {
		if got := fx.buckets(plan, name); !onlyIn(got, bucketHeldout) {
			t.Errorf("%s: got %v, want other_heldout", name, got)
		}
	}
	for _, name := range []string{"Aus sp.", "Aus cf. bus", ""} {
		if got := fx.buckets(plan, name); !onlyIn(got, bucketPretrain) {
			t.Errorf("%q: got %v, want pretrain", name, got)
		}
	}
	if stats.SeenClasses != 2 || stats.UnseenClasses != 1 || stats.HeldoutClasses != 2 || stats.NonUniqueRecords != 5 {
		t.Errorf("stats = %+v, want 2 seen, 1 unseen, 2 heldout classes and 5 non-unique records", stats)
	}
}

func TestBioscanPlanHonoursIncludeAndHoldoutLists(t *testing.T) {
	fx := writeBioscanFixture(t, bioscanFixtureSpecies, 0)
	plan, stats, err := buildBioscanPlan(fx.input, fx.labels, fx.genera, map[string]struct{}{}, nil, SplitStrategy{
		IncludeSpecies: []string{"Aus sp. BOLD:AAA0003"},
		HoldoutSpecies: []string{"Aus bus"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := fx.buckets(plan, "Aus sp. BOLD:AAA0003"); !onlyIn(got, bucketSeenTrain, bucketSeenVal, bucketSeenTest) || got[bucketSeenTrain] == 0 {
		t.Errorf("included placeholder: got %v, want seen with training records", got)
	}
	if got := fx.buckets(plan, "Aus bus"); !onlyIn(got, bucketHeldout) {
		t.Errorf("held-out scientific name: got %v, want other_heldout", got)
	}
	if got := fx.buckets(plan, "Aus sp. BOLD:AAA0001"); !onlyIn(got, bucketUnseenTest, bucketUnseenVal, bucketUnseenKeys) {
		t.Errorf("genus still seen through the included species: got %v, want unseen", got)
	}
	if stats.ForcedSeenClasses != 1 || stats.ForcedHeldoutClasses != 1 {
		t.Errorf("stats = %+v, want one forced seen and one forced heldout class", stats)
	}
}

func TestBioscanPlanValTailTakesSingleRecordBarcodesInNameOrder(t *testing.T) {
	species := make([]bioscanSpecies, 60)
	for i := range species {
		species[i] = bioscanSpecies{"Aus", fmt.Sprintf("Aus bus%c%c", 'a'+i/26, 'a'+i%26), []int{1, 2, 4}}
	}
	fx := writeBioscanFixture(t, species, 0)
	plan, _, err := buildBioscanPlan(fx.input, fx.labels, fx.genera, map[string]struct{}{}, nil, SplitStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	for i, sp := range species {
		got := fx.buckets(plan, sp.species)
		want := 0
		if i < 21 {
			want = 1
		}
		if got[bucketSeenVal] != want || got[bucketSeenTest] != 0 || got[bucketSeenTrain] != 7-want {
			t.Errorf("%s: got %v, want %d val record(s) and the rest in train", sp.species, got, want)
		}
	}
}
