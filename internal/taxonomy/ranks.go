package taxonomy

import "strings"

var defaultRanks = []string{"kingdom", "phylum", "class", "order", "family", "genus", "species"}

func DefaultRanks() []string {
	out := make([]string, len(defaultRanks))
	copy(out, defaultRanks)
	return out
}

func DefaultRanksCSV() string {
	return strings.Join(defaultRanks, ",")
}

func HasAllRanks(lineage map[string]string, required []string) bool {
	if len(required) == 0 {
		return true
	}
	for _, rank := range required {
		if rank == "" {
			continue
		}
		if lineage[rank] == "" {
			return false
		}
	}
	return true
}
