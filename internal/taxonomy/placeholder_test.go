package taxonomy

import "testing"

func TestIsPlaceholderSpecies(t *testing.T) {
	for _, tc := range []struct {
		species string
		want    bool
	}{
		{"Aus bus", false},
		{"Aus sp.", true},
		{"Aus sp", true},
		{"Aus SP.", true},
		{"sp.", true},
		{"Aus sp. BOLD:AAA1234", true},
		{"Aus sp. BIN:BOLD:AAA1234", true},
		{"Aus cf. bus", true},
		{"Aus aff. bus", true},
		{"cf. bus", true},
		{"Aus cf bus", true},
		{"Aus affinis", false},
		{"Aus busensis", false},
		{"Aus spuria", false},
		{"", false},
	} {
		if got := IsPlaceholderSpecies(tc.species); got != tc.want {
			t.Errorf("IsPlaceholderSpecies(%q) = %v, want %v", tc.species, got, tc.want)
		}
	}
}
