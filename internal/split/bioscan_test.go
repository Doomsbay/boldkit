package split

import (
	"crypto/md5"
	"encoding/json"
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
	input        string
	labels       map[string]string
	genera       map[string]string
	speciesGenus map[string]string
	records      map[string][]string
	seqs         map[string]string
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
	fx := bioscanFixture{labels: map[string]string{}, genera: map[string]string{}, speciesGenus: map[string]string{}, records: map[string][]string{}, seqs: map[string]string{}}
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
				fx.speciesGenus[sp.species] = sp.genus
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
	{"Cus", "Cus dus", []int{1}},
}

func TestSplitPlanAssignsPaperSpeciesSets(t *testing.T) {
	fx := writeBioscanFixture(t, bioscanFixtureSpecies, 2)
	plan, stats, err := buildSplitPlan(fx.input, fx.labels, fx.speciesGenus, map[string]struct{}{}, nil, SplitStrategy{})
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
	for _, name := range []string{""} {
		if got := fx.buckets(plan, name); !onlyIn(got, bucketPretrain) {
			t.Errorf("%q: got %v, want pretrain", name, got)
		}
	}
	if stats.SeenClasses != 2 || stats.UnseenClasses != 1 || stats.HeldoutClasses != 2 {
		t.Errorf("stats = %+v, want 2 seen, 1 unseen and 2 heldout classes", stats)
	}
}

func TestSplitPlanHonoursIncludeAndHoldoutLists(t *testing.T) {
	fx := writeBioscanFixture(t, bioscanFixtureSpecies, 0)
	plan, stats, err := buildSplitPlan(fx.input, fx.labels, fx.speciesGenus, map[string]struct{}{}, nil, SplitStrategy{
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

func TestSplitPlanValTailTakesSingleRecordBarcodesInNameOrder(t *testing.T) {
	species := make([]bioscanSpecies, 60)
	for i := range species {
		species[i] = bioscanSpecies{"Aus", fmt.Sprintf("Aus bus%c%c", 'a'+i/26, 'a'+i%26), []int{1, 2, 4}}
	}
	fx := writeBioscanFixture(t, species, 0)
	plan, _, err := buildSplitPlan(fx.input, fx.labels, fx.speciesGenus, map[string]struct{}{}, nil, SplitStrategy{})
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

func TestSplitOneParksNonUniqueNamesAndKeepsBarcodesWhole(t *testing.T) {
	species := append([]bioscanSpecies{
		{"Aus", "Aus sp.", []int{3}},
		{"Aus", "Aus cf. bus", []int{2}},
	}, bioscanFixtureSpecies...)
	fx := writeBioscanFixture(t, species, 1)
	dir := filepath.Dir(fx.input)

	var tsv strings.Builder
	tsv.WriteString("processid\tgenus\tspecies\n")
	var pids []string
	for id, label := range fx.labels {
		fmt.Fprintf(&tsv, "%s\t%s\t%s\n", id, fx.genera[id], label)
		pids = append(pids, id)
	}
	taxonkit := filepath.Join(dir, "taxonkit_input.tsv")
	if err := os.WriteFile(taxonkit, []byte(tsv.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	taxdumpDir := filepath.Join(dir, "taxdump")
	writeSplitTaxdump(t, taxdumpDir, pids)

	outDir := filepath.Join(dir, "libraries")
	if err := SplitOne(Config{Input: fx.input, OutDir: outDir, TaxonkitInput: taxonkit, Classifiers: []string{"blast"}, TaxdumpDir: taxdumpDir}); err != nil {
		t.Fatalf("SplitOne: %v", err)
	}

	bucketOf := map[string]string{}
	for _, bucket := range partitionBuckets {
		data, err := os.ReadFile(filepath.Join(outDir, bucket+".fasta"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, ">") {
				bucketOf[line[1:]] = bucket
			}
		}
	}
	if len(bucketOf) != len(fx.seqs) {
		t.Fatalf("%d records written, want %d", len(bucketOf), len(fx.seqs))
	}
	seqBucket := map[string]string{}
	for id, seq := range fx.seqs {
		if prev, ok := seqBucket[seq]; ok && prev != bucketOf[id] {
			t.Fatalf("barcode %s split across %s and %s", seq, prev, bucketOf[id])
		}
		seqBucket[seq] = bucketOf[id]
	}
	for _, name := range []string{"Aus sp.", "Aus cf. bus"} {
		for _, id := range fx.records[name] {
			if bucketOf[id] != bucketPretrain {
				t.Errorf("%s record %s in %s, want pretrain", name, id, bucketOf[id])
			}
		}
	}
	var report splitReport
	data, err := os.ReadFile(filepath.Join(outDir, "split_report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Stats.NonUniqueRecords != 5 || report.Stats.UnseenClasses != 1 {
		t.Errorf("stats = %+v, want 5 non-unique records and 1 unseen class", report.Stats)
	}
}
