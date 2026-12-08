package taxonomy

import "testing"

func TestIsNovelSpeciesMatchesBIOSCAN5MReference(t *testing.T) {
	for _, tc := range []struct {
		genus, species string
		want           bool
	}{
		{"Aus", "Aus bus", false},
		{"Aus", "Aus sp.", true},
		{"Aus", "Aus sp", false},
		{"Aus", "Aus spp", false},
		{"Aus", "Aus sp. BOLD:AAA1234", true},
		{"Aus", "Aus sp. 1", true},
		{"Aus", "Aus sp ABC", true},
		{"Aus", "Aus cf. bus", true},
		{"Aus", "Aus cf bus", false},
		{"Aus", "Aus aff bus", true},
		{"Aus", "Aus affinis", false},
		{"Aus", "Aus affinis A", true},
		{"Aus", "Aus busensis", false},
		{"Aus", "Aus spuria", false},
		{"Aus", "Aus bus2", true},
		{"Aus", "Aus malaise01", true},
		{"Aus", "Aus Malaize", true},
		{"Aus", "Aus bus_x", true},
		{"Aus", "Aus bus?", true},
		{"Aus", "Aus Bus", true},
		{"Aus", "bus", true},
		{"Aus", "Aus n sp", true},
		{"Aus", "Aus sp ex bus", true},
		{"Aus", "Aus gen bus", true},
		{"Malaise1", "Malaise1 bus", true},
		{"aus", "aus bus", true},
		{"unclassified Aus", "Aus bus", false},
		{"unassigned", "Aus bus", false},
		{"Aus gen", "Aus bus", true},
		{"", "Aus bus", false},
		{"Aus", "", false},
	} {
		if got := IsNovelSpecies(tc.genus, tc.species); got != tc.want {
			t.Errorf("IsNovelSpecies(%q, %q) = %v, want %v", tc.genus, tc.species, got, tc.want)
		}
	}
}

func TestPlaceholderSpeciesSeparatesNonUniqueNames(t *testing.T) {
	for _, tc := range []struct {
		species              string
		nonUnique, anyPlaceh bool
	}{
		{"Aus bus", false, false},
		{"Aus sp", true, true},
		{"Aus sp.", true, true},
		{"Aus spp.", true, true},
		{"sp.", true, true},
		{"Aus cf bus", true, true},
		{"Aus aff. bus", true, true},
		{"Aus nr. bus", true, true},
		{"Aus cf. bus GES-2010", false, true},
		{"Aus aff. bus/cus LH-2017", false, true},
		{"Aus cf bus abc", false, true},
		{"Aus sp. BOLD:AAA1234", false, true},
		{"Aus sp. 1", false, true},
		{"Aus spuria", false, false},
		{"", false, false},
	} {
		if got := IsNonUniquePlaceholder(tc.species); got != tc.nonUnique {
			t.Errorf("IsNonUniquePlaceholder(%q) = %v, want %v", tc.species, got, tc.nonUnique)
		}
		if got := IsPlaceholderSpecies("Aus", tc.species); got != tc.anyPlaceh {
			t.Errorf("IsPlaceholderSpecies(Aus, %q) = %v, want %v", tc.species, got, tc.anyPlaceh)
		}
	}
}
