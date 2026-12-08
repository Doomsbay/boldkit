package extract

import (
	"strings"
	"unicode"
)

type binMajoritySpeciesKind string

const (
	binMajoritySpeciesEmpty    binMajoritySpeciesKind = "empty"
	binMajoritySpeciesResolved binMajoritySpeciesKind = "resolved"
	binMajoritySpeciesOpen     binMajoritySpeciesKind = "open"
)

type binMajoritySpeciesInfo struct {
	Kind       binMajoritySpeciesKind
	Normalized string
	Canonical  string
	Genus      string
	Epithet    string
}

var binMajorityPlaceholderTokens = map[string]struct{}{
	"":             {},
	"-":            {},
	"n/a":          {},
	"na":           {},
	"none":         {},
	"null":         {},
	"unclassified": {},
	"undetermined": {},
	"unidentified": {},
	"unknown":      {},
}

var binMajorityOpenNomenclatureTokens = map[string]struct{}{
	"aff":         {},
	"cf":          {},
	"complex":     {},
	"group":       {},
	"indet":       {},
	"nr":          {},
	"sp":          {},
	"spp":         {},
	"species":     {},
	"undescribed": {},
	"unknown":     {},
}

func binMajorityNormalizeLabel(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	parts := strings.Fields(value)
	if len(parts) == 0 {
		return ""
	}
	value = strings.Join(parts, " ")
	if _, ok := binMajorityPlaceholderTokens[strings.ToLower(value)]; ok {
		return ""
	}
	return value
}

func binMajorityNormalizeToken(token string) string {
	token = strings.ToLower(strings.TrimSpace(token))
	token = strings.Trim(token, ".,;:()[]{}")
	return token
}

func binMajorityIsOpenMarker(token string) bool {
	_, ok := binMajorityOpenNomenclatureTokens[binMajorityNormalizeToken(token)]
	return ok
}

func binMajorityIsGenusToken(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	firstRune := true
	for _, r := range token {
		if firstRune {
			firstRune = false
			if !unicode.IsLetter(r) || !unicode.IsUpper(r) {
				return false
			}
			continue
		}
		if !unicode.IsLetter(r) && r != '-' {
			return false
		}
	}
	return !firstRune
}

func binMajorityIsEpithetToken(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	for _, r := range token {
		if unicode.IsLower(r) || r == '-' {
			continue
		}
		return false
	}
	return true
}

func binMajorityParseSpecies(species string) binMajoritySpeciesInfo {
	norm := binMajorityNormalizeLabel(species)
	if norm == "" {
		return binMajoritySpeciesInfo{Kind: binMajoritySpeciesEmpty}
	}

	parts := strings.Fields(norm)
	if len(parts) < 2 {
		return binMajoritySpeciesInfo{
			Kind:       binMajoritySpeciesOpen,
			Normalized: norm,
		}
	}

	if binMajorityIsOpenMarker(parts[0]) || binMajorityIsOpenMarker(parts[1]) {
		return binMajoritySpeciesInfo{
			Kind:       binMajoritySpeciesOpen,
			Normalized: norm,
		}
	}
	for _, part := range parts[2:] {
		if binMajorityIsOpenMarker(part) {
			return binMajoritySpeciesInfo{
				Kind:       binMajoritySpeciesOpen,
				Normalized: norm,
			}
		}
	}

	genus := parts[0]
	epithet := strings.ToLower(parts[1])
	if !binMajorityIsGenusToken(genus) || !binMajorityIsEpithetToken(epithet) {
		return binMajoritySpeciesInfo{
			Kind:       binMajoritySpeciesOpen,
			Normalized: norm,
		}
	}

	return binMajoritySpeciesInfo{
		Kind:       binMajoritySpeciesResolved,
		Normalized: norm,
		Canonical:  genus + " " + epithet,
		Genus:      genus,
		Epithet:    epithet,
	}
}

func binMajorityProvisionalSpecies(genus, binURI string) string {
	genus = binMajorityNormalizeLabel(genus)
	binURI = binMajorityNormalizeLabel(binURI)
	if genus == "" || binURI == "" {
		return ""
	}
	return genus + " sp. " + binURI
}

type binMajorityBinSpeciesResolver struct {
	counts map[string]map[string]*binMajoritySpeciesTally
}

type binMajoritySpeciesTally struct {
	count  int
	family binMajorityRankValue
	order  binMajorityRankValue
}

type binMajorityRankValue struct {
	name  string
	mixed bool
}

func (v *binMajorityRankValue) observe(name string) {
	if name == "" || v.mixed {
		return
	}
	if v.name == "" {
		v.name = name
		return
	}
	if !strings.EqualFold(v.name, name) {
		v.mixed = true
	}
}

type binMajorityBinResolution struct {
	Canonical string
	Family    binMajorityRankValue
	Order     binMajorityRankValue
	Accepted  bool
	Conflict  bool
}

func newBinMajorityBinSpeciesResolver() *binMajorityBinSpeciesResolver {
	return &binMajorityBinSpeciesResolver{
		counts: make(map[string]map[string]*binMajoritySpeciesTally),
	}
}

func (r *binMajorityBinSpeciesResolver) Observe(binURI, order, family, genus, species string) {
	if r == nil {
		return
	}
	bin := binMajorityNormalizeLabel(binURI)
	if bin == "" {
		return
	}
	info := binMajorityParseSpecies(species)
	if info.Kind != binMajoritySpeciesResolved || info.Canonical == "" {
		return
	}

	genus = binMajorityNormalizeLabel(genus)
	if genus != "" && !strings.EqualFold(genus, info.Genus) {
		return
	}

	bySpecies, ok := r.counts[bin]
	if !ok {
		bySpecies = make(map[string]*binMajoritySpeciesTally)
		r.counts[bin] = bySpecies
	}
	tally, ok := bySpecies[info.Canonical]
	if !ok {
		tally = &binMajoritySpeciesTally{}
		bySpecies[info.Canonical] = tally
	}
	tally.count++
	tally.family.observe(binMajorityNormalizeLabel(family))
	tally.order.observe(binMajorityNormalizeLabel(order))
}

func (r *binMajorityBinSpeciesResolver) Resolve(binURI string) binMajorityBinResolution {
	if r == nil {
		return binMajorityBinResolution{}
	}
	bin := binMajorityNormalizeLabel(binURI)
	if bin == "" {
		return binMajorityBinResolution{}
	}

	bySpecies, ok := r.counts[bin]
	if !ok || len(bySpecies) == 0 {
		return binMajorityBinResolution{}
	}

	best := ""
	bestCount := -1
	second := -1
	total := 0
	for species, tally := range bySpecies {
		count := tally.count
		total += count
		if count > bestCount || (count == bestCount && (best == "" || strings.Compare(species, best) < 0)) {
			second = bestCount
			best = species
			bestCount = count
			continue
		}
		if count > second {
			second = count
		}
	}

	if best != "" && bestCount > second && bestCount*2 > total {
		tally := bySpecies[best]
		return binMajorityBinResolution{
			Canonical: best,
			Family:    tally.family,
			Order:     tally.order,
			Accepted:  true,
		}
	}
	return binMajorityBinResolution{
		Conflict: true,
	}
}

func (res binMajorityBinResolution) agreesWith(order, family string) bool {
	if res.Family.mixed || res.Order.mixed {
		return false
	}
	if family != "" && res.Family.name != "" {
		return strings.EqualFold(family, res.Family.name)
	}
	if order != "" && res.Order.name != "" {
		return strings.EqualFold(order, res.Order.name)
	}
	return true
}
