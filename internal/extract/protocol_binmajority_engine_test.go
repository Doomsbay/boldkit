package extract

import "testing"

func TestBINMajorityNormalizeLabel(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "trim and collapse", input: "  Panthera   leo  ", want: "Panthera leo"},
		{name: "none placeholder", input: "None", want: ""},
		{name: "na placeholder", input: "NA", want: ""},
		{name: "unknown placeholder", input: "unknown", want: ""},
		{name: "valid value", input: "Arthropoda", want: "Arthropoda"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := binMajorityNormalizeLabel(tc.input)
			if got != tc.want {
				t.Fatalf("binMajorityNormalizeLabel(%q)=%q want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestBINMajorityParseSpecies(t *testing.T) {
	tests := []struct {
		name    string
		species string
		kind    binMajoritySpeciesKind
		want    string
	}{
		{name: "resolved binomial", species: "Homo sapiens", kind: binMajoritySpeciesResolved, want: "Homo sapiens"},
		{name: "resolved binomial mixed case epithet", species: "Homo Sapiens", kind: binMajoritySpeciesResolved, want: "Homo sapiens"},
		{name: "open nomenclature sp", species: "Homo sp. BOLD:AAA0001", kind: binMajoritySpeciesOpen, want: ""},
		{name: "open nomenclature cf", species: "Homo cf. sapiens", kind: binMajoritySpeciesOpen, want: ""},
		{name: "placeholder", species: "None", kind: binMajoritySpeciesEmpty, want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			info := binMajorityParseSpecies(tc.species)
			if info.Kind != tc.kind {
				t.Fatalf("binMajorityParseSpecies(%q).Kind=%s want %s", tc.species, info.Kind, tc.kind)
			}
			if info.Canonical != tc.want {
				t.Fatalf("binMajorityParseSpecies(%q).Canonical=%q want %q", tc.species, info.Canonical, tc.want)
			}
		})
	}
}

func TestBINMajorityProvisionalSpeciesNoProcessIDFallback(t *testing.T) {
	if got := binMajorityProvisionalSpecies("Canis", "BOLD:AAA1111"); got != "Canis sp. BOLD:AAA1111" {
		t.Fatalf("binMajorityProvisionalSpecies()=%q want %q", got, "Canis sp. BOLD:AAA1111")
	}
	if got := binMajorityProvisionalSpecies("Canis", ""); got != "" {
		t.Fatalf("binMajorityProvisionalSpecies()=%q want empty", got)
	}
}

func TestBINMajorityInferGenus(t *testing.T) {
	tests := []struct {
		species string
		want    string
	}{
		{species: "Homo sp. BOLD:AAA0001", want: "Homo"},
		{species: "Homo sapiens", want: "Homo"},
		{species: "cf. sapiens", want: ""},
		{species: "", want: ""},
	}
	for _, tc := range tests {
		got := binMajorityInferGenus(tc.species)
		if got != tc.want {
			t.Fatalf("binMajorityInferGenus(%q)=%q want %q", tc.species, got, tc.want)
		}
	}
}

func TestBINMajorityBinSpeciesResolverCanonical(t *testing.T) {
	resolver := newBinMajorityBinSpeciesResolver()

	resolver.Observe("BOLD:AAA1111", "Homo", "Homo sapiens")
	resolver.Observe("BOLD:AAA1111", "Homo", "Homo sapiens")
	resolver.Observe("BOLD:AAA1111", "Homo", "Homo erectus")

	res := resolver.Resolve("BOLD:AAA1111")
	if !res.Accepted {
		t.Fatalf("resolver.Resolve() returned !accepted")
	}
	if res.Canonical != "Homo sapiens" {
		t.Fatalf("resolver.Resolve().Canonical=%q want %q", res.Canonical, "Homo sapiens")
	}
}

func TestBINMajorityBinSpeciesResolverConflictOnTie(t *testing.T) {
	resolver := newBinMajorityBinSpeciesResolver()

	resolver.Observe("BOLD:TIE0001", "Panthera", "Panthera leo")
	resolver.Observe("BOLD:TIE0001", "Panthera", "Panthera onca")

	res := resolver.Resolve("BOLD:TIE0001")
	if res.Accepted {
		t.Fatalf("resolver.Resolve() unexpectedly accepted tie case")
	}
	if !res.Conflict {
		t.Fatalf("resolver.Resolve() expected conflict=true for tie case")
	}
}

func TestBINMajorityBinSpeciesResolverIgnoresUnresolvedAndMismatch(t *testing.T) {
	resolver := newBinMajorityBinSpeciesResolver()

	resolver.Observe("BOLD:BAD0001", "Homo", "Homo sp. BOLD:BAD0001")
	resolver.Observe("BOLD:BAD0001", "Homo", "None")
	resolver.Observe("BOLD:BAD0001", "Canis", "Homo sapiens")

	res := resolver.Resolve("BOLD:BAD0001")
	if res.Accepted || res.Canonical != "" || res.Conflict {
		t.Fatalf("resolver.Resolve()=%+v want empty unresolved state", res)
	}
}

func TestBINMajorityBinSpeciesResolverConflictWithoutMajority(t *testing.T) {
	resolver := newBinMajorityBinSpeciesResolver()

	resolver.Observe("BOLD:WEAK1", "Apis", "Apis mellifera")
	resolver.Observe("BOLD:WEAK1", "Apis", "Apis cerana")
	resolver.Observe("BOLD:WEAK1", "Apis", "Apis dorsata")
	resolver.Observe("BOLD:WEAK1", "Apis", "Apis mellifera")

	res := resolver.Resolve("BOLD:WEAK1")
	if res.Accepted {
		t.Fatalf("resolver.Resolve() unexpectedly accepted non-majority case")
	}
	if !res.Conflict {
		t.Fatalf("resolver.Resolve() expected conflict=true for non-majority case")
	}
}
