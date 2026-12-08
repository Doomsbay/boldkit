package taxonomy

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	PlaceholderPolicyKeep    = "keep"
	PlaceholderPolicyGenus   = "genus"
	PlaceholderPolicyExclude = "exclude"
)

func ValidatePlaceholderPolicy(policy string) error {
	switch policy {
	case PlaceholderPolicyKeep, PlaceholderPolicyGenus, PlaceholderPolicyExclude:
		return nil
	default:
		return fmt.Errorf("placeholder-policy must be one of: %s, %s, %s", PlaceholderPolicyKeep, PlaceholderPolicyGenus, PlaceholderPolicyExclude)
	}
}

var (
	malaisePattern       = regexp.MustCompile(`[mM]+[aA]+[lLiI]+[aA]+[iIlL]+[sSzZ]+[eE]+`)
	lowercaseStart       = regexp.MustCompile(`^[a-z]`)
	novelRankPatterns    = compileAll(`\baff\b`, `\bn[\x08.\s]+sp\b`, `\bsp[\x08\s]+ex\b`, `\bgen\b`, `\bsp\b\.?[\s\w\d]+`, `affinis\s+[0-9A-Z]+`)
	novelSpeciesPatterns = compileAll(`[0-9]`, `[A-Z][A-Z]`, `[_?]`, `[^$][A-Z]`)
)

func compileAll(patterns ...string) []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(patterns))
	for i, p := range patterns {
		out[i] = regexp.MustCompile(p)
	}
	return out
}

func matchesAny(value string, patterns []*regexp.Regexp) bool {
	for _, p := range patterns {
		if p.MatchString(value) {
			return true
		}
	}
	return false
}

func IsNovelSpecies(genus, species string) bool {
	if genus != "" {
		if malaisePattern.MatchString(genus) {
			return true
		}
		if lowercaseStart.MatchString(genus) && !strings.HasPrefix(genus, "unclassified") && !strings.HasPrefix(genus, "unassigned") {
			return true
		}
		if matchesAny(genus, novelRankPatterns) {
			return true
		}
	}
	if species == "" {
		return false
	}
	return malaisePattern.MatchString(species) ||
		lowercaseStart.MatchString(species) ||
		strings.Contains(species, ".") ||
		matchesAny(species, novelSpeciesPatterns) ||
		matchesAny(species, novelRankPatterns)
}

func openNomenclatureIndex(tokens []string) int {
	for i, token := range tokens {
		switch strings.TrimSuffix(token, ".") {
		case "cf", "aff", "nr":
			return i
		}
	}
	return -1
}

func IsNonUniquePlaceholder(species string) bool {
	tokens := strings.Fields(strings.ToLower(species))
	if len(tokens) == 0 {
		return false
	}
	switch strings.TrimSuffix(tokens[len(tokens)-1], ".") {
	case "sp", "spp":
		return true
	}
	marker := openNomenclatureIndex(tokens)
	return marker >= 0 && len(tokens)-marker-1 <= 1
}

func IsPlaceholderSpecies(genus, species string) bool {
	if species == "" {
		return false
	}
	return IsNonUniquePlaceholder(species) ||
		openNomenclatureIndex(strings.Fields(strings.ToLower(species))) >= 0 ||
		IsNovelSpecies(genus, species)
}
