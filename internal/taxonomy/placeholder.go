package taxonomy

import (
	"fmt"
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

func IsPlaceholderSpecies(species string) bool {
	for _, token := range strings.Fields(strings.ToLower(species)) {
		switch strings.TrimSuffix(token, ".") {
		case "sp", "cf", "aff":
			return true
		}
	}
	return false
}
