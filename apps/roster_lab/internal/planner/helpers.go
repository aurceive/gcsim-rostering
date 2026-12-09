package planner

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/configedit"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/engine"
)

func normalizeVariants(values []domain.OptimizerVariant) ([]domain.OptimizerVariant, error) {
	result := make([]domain.OptimizerVariant, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value.Name = strings.TrimSpace(value.Name)
		if value.Name == "" && len(values) > 1 {
			return nil, fmt.Errorf("optimizer variant name is required")
		}

		if value.Name != "" && seen[value.Name] {
			return nil, fmt.Errorf("duplicate optimizer variant %q", value.Name)
		}
		seen[value.Name] = true
		options := make(map[string]any, len(value.Options))
		for key, option := range value.Options {
			options[strings.TrimSpace(key)] = option
		}
		if raw, ok := options["talent_level"]; ok {
			level, parseErr := parseInt(raw)
			if parseErr != nil {
				return nil, fmt.Errorf("optimizer variant %q talent_level: %w", value.Name, parseErr)
			}
			if level < 1 || level > 10 {
				return nil, fmt.Errorf("optimizer variant %q talent_level must be in [1..10]", value.Name)
			}
			value.TalentLevel = &level
			delete(options, "talent_level")
		}
		value.Options = options
		result = append(result, value)
	}
	return result, nil
}

func optimizerVariants(global, scenario []domain.OptimizerVariant, optimize bool) ([]domain.OptimizerVariant, error) {
	if !optimize {
		return []domain.OptimizerVariant{{Name: "kqms"}}, nil
	}
	if len(scenario) > 0 {
		values, err := normalizeVariants(scenario)
		if err != nil {
			return nil, err
		}
		return withDefaultVariant(values), nil
	}
	values, err := normalizeVariants(global)
	if err != nil {
		return nil, err
	}
	return withDefaultVariant(values), nil
}

func withDefaultVariant(values []domain.OptimizerVariant) []domain.OptimizerVariant {
	if len(values) == 0 {
		return []domain.OptimizerVariant{{Name: "kqms"}}
	}
	return values
}

func parseInt(raw any) (int, error) {
	switch value := raw.(type) {
	case int:
		return value, nil
	case int64:
		if int64(int(value)) != value {
			return 0, fmt.Errorf("%v overflows int", raw)
		}
		return int(value), nil
	case float64:
		if math.Trunc(value) != value || value > float64(math.MaxInt) || value < float64(math.MinInt) {
			return 0, fmt.Errorf("%v is not an integer", raw)
		}
		return int(value), nil
	case string:
		return strconv.Atoi(strings.TrimSpace(value))
	default:
		return 0, fmt.Errorf("unsupported integer %T", raw)
	}
}

func mainStatCombos(stats domain.MainStats) ([]string, error) {
	if len(stats.Sands) == 0 && len(stats.Goblet) == 0 && len(stats.Circlet) == 0 {
		return []string{""}, nil
	}
	if len(stats.Sands) == 0 || len(stats.Goblet) == 0 || len(stats.Circlet) == 0 {
		return nil, fmt.Errorf("main_stats requires sands, goblet, and circlet")
	}
	sets := [3]map[string]bool{}
	for i, options := range [][]string{stats.Sands, stats.Goblet, stats.Circlet} {
		sets[i] = make(map[string]bool, len(options))
		for _, option := range options {
			sets[i][option] = true
		}
	}
	seen := make(map[string]bool)
	var result []string
	for _, sands := range stats.Sands {
		for _, goblet := range stats.Goblet {
			for _, circlet := range stats.Circlet {
				values := []string{sands, goblet, circlet}
				canonical := ""
				var permute func(int)
				permute = func(index int) {
					if index == len(values) {
						valid := true
						for slot, value := range values {
							valid = valid && sets[slot][value]
						}
						if valid {
							candidate := strings.Join(values, " ")
							if canonical == "" || candidate < canonical {
								canonical = candidate
							}
						}
						return
					}
					for i := index; i < len(values); i++ {
						values[index], values[i] = values[i], values[index]
						permute(index + 1)
						values[index], values[i] = values[i], values[index]
					}
				}
				permute(0)
				if canonical != "" && !seen[canonical] {
					seen[canonical] = true
					result = append(result, canonical)
				}
			}
		}
	}
	return result, nil
}

func refinesFor(item engine.Weapon, sources []string) []int {
	if item.Rarity == 4 {
		if hasNonLimitedSource(sources) {
			return []int{5}
		}
		return []int{1, 5}
	}
	if item.Rarity == 5 {
		return []int{1}
	}
	return []int{5}
}

func hasNonLimitedSource(sources []string) bool {
	for _, source := range sources {
		switch source {
		case "БП", "Ивентовая оружейная молитва", "Магазин Паймон":
		default:
			return true
		}
	}
	return false
}

func isAvailableWeapon(item engine.Weapon, sources []string) bool {
	return item.Rarity == 3 || (item.Rarity == 4 || item.Rarity == 5) && hasNonLimitedSource(sources)
}

type weaponExclusion struct {
	All     bool
	Refines map[int]bool
}

func resolveWeaponExclusions(raw []string, metadata engine.Metadata, weaponClass string) (map[string]weaponExclusion, error) {
	result := make(map[string]weaponExclusion)
	for _, entry := range raw {
		resolved, err := resolveWeapons([]string{entry}, metadata, weaponClass)
		if err != nil {
			return nil, err
		}
		if len(resolved) != 1 {
			return nil, fmt.Errorf("empty weapon exclusion")
		}
		key := firstKey(resolved)
		exclusion := result[key]
		if len(resolved[key]) == 0 {
			exclusion.All = true
		} else {
			if exclusion.Refines == nil {
				exclusion.Refines = make(map[int]bool)
			}
			for _, refine := range resolved[key] {
				exclusion.Refines[refine] = true
			}
		}
		result[key] = exclusion
	}
	return result, nil
}

func (e weaponExclusion) excludes(refine int) bool {
	return e.All || e.Refines[refine]
}

func resolveWeapons(raw []string, metadata engine.Metadata, weaponClass string) (map[string][]int, error) {
	names := make(map[string]string, len(metadata.WeaponNames))
	ambiguous := make(map[string]bool)
	for key, name := range metadata.WeaponNames {
		if previous, ok := names[name]; ok && previous != key {
			ambiguous[name] = true
		} else {
			names[name] = key
		}
	}
	result := make(map[string][]int)
	for _, entry := range raw {
		fields := strings.Fields(entry)
		if len(fields) == 0 {
			continue
		}
		nameParts := len(fields)
		var refines []int
		for nameParts > 0 {
			refine, err := strconv.Atoi(fields[nameParts-1])
			if err != nil {
				break
			}
			if refine < 1 || refine > 5 {
				return nil, fmt.Errorf("invalid refine %d in %q", refine, entry)
			}
			refines = append(refines, refine)
			nameParts--
		}
		name := strings.Join(fields[:nameParts], " ")
		key := name
		if _, ok := metadata.Weapons[key]; !ok {
			key = names[name]
		}
		if ambiguous[name] {
			return nil, fmt.Errorf("ambiguous weapon name %q", name)
		}
		item, ok := metadata.Weapons[key]
		if !ok {
			return nil, fmt.Errorf("unknown weapon %q", name)
		}
		if item.WeaponClass != weaponClass {
			return nil, fmt.Errorf("weapon %q has incompatible class %q", key, item.WeaponClass)
		}
		for _, refine := range refines {
			result[key] = appendUniqueInt(result[key], refine)
		}
		if len(refines) == 0 && result[key] == nil {
			result[key] = []int{}
		}
	}
	for key := range result {
		sort.Ints(result[key])
	}
	return result, nil
}

func appendUniqueInt(values []int, value int) []int {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func firstKey(values map[string][]int) string {
	for key := range values {
		return key
	}
	return ""
}

type constellationEntry struct {
	char   string
	levels []int
}

type artifactRequest struct {
	Key    string
	Counts []int
	Index  int
}

type artifactCombinationItem struct {
	Key   string
	Count int
}

type constellationCombination struct {
	Levels     map[string]int
	Additional int
}

type constellationWeaponOption struct {
	Character string
	Key       string
	Refine    int
	Cost      int
}

type constellationWeaponCombination struct {
	Options []constellationWeaponOption
	Cost    int
}

func constellationWeaponOptions(ctx Context, configured map[string][]string) ([][]constellationWeaponOption, error) {
	chars := make([]string, 0, len(configured))
	for char := range configured {
		chars = append(chars, char)
	}
	sort.Strings(chars)
	var options [][]constellationWeaponOption
	for _, char := range chars {
		if _, err := configedit.FindCharacter(ctx.Config, char); err != nil {
			return nil, err
		}
		if len(configured[char]) == 0 {
			continue
		}
		character, ok := ctx.Metadata.Characters[char]
		if !ok {
			return nil, fmt.Errorf("character %q missing from engine metadata", char)
		}
		equipped, baseRefine, err := configedit.ParseEquippedWeaponRefine(ctx.Config, char)
		if err != nil {
			return nil, err
		}
		if alias, ok := ctx.Metadata.Aliases[strings.ToLower(equipped)]; ok {
			equipped = alias
		}
		base, ok := ctx.Metadata.Weapons[equipped]
		if !ok || base.WeaponClass != character.WeaponClass {
			return nil, fmt.Errorf("equipped weapon %q for %q is unknown or has incompatible class", equipped, char)
		}
		choices := []constellationWeaponOption{{}}
		seen := map[string]bool{}
		for _, raw := range configured[char] {
			resolved, err := resolveWeapons([]string{raw}, ctx.Metadata, character.WeaponClass)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", char, err)
			}
			if len(resolved) != 1 {
				return nil, fmt.Errorf("%s: empty weapon entry", char)
			}
			key := firstKey(resolved)
			refines := resolved[key]
			if len(refines) == 0 {
				refines = refinesFor(ctx.Metadata.Weapons[key], ctx.Sources[key])
			}
			for _, refine := range refines {
				if key == equipped && refine == baseRefine {
					continue
				}
				id := key + "/" + strconv.Itoa(refine)
				if seen[id] {
					continue
				}
				seen[id] = true
				cost := refine
				if key == equipped {
					cost = refine - baseRefine
				}
				choices = append(choices, constellationWeaponOption{
					Character: char, Key: key, Refine: refine, Cost: cost,
				})
			}
		}
		options = append(options, choices)
	}
	return options, nil
}

func constellationWeaponCombinations(options [][]constellationWeaponOption) []constellationWeaponCombination {
	var result []constellationWeaponCombination
	var selected []constellationWeaponOption
	var visit func(int, int)
	visit = func(index, cost int) {
		if index == len(options) {
			result = append(result, constellationWeaponCombination{Options: append([]constellationWeaponOption(nil), selected...), Cost: cost})
			return
		}
		for _, option := range options[index] {
			if option.Character != "" {
				selected = append(selected, option)
			}
			visit(index+1, cost+option.Cost)
			if option.Character != "" {
				selected = selected[:len(selected)-1]
			}
		}
	}
	visit(0, 0)
	return result
}

func constellationCombinations(chars []string, allowed map[string][]int, minimums map[string]int, max *int) []constellationCombination {
	var result []constellationCombination
	current := make(map[string]int, len(chars))
	var visit func(int, int)
	visit = func(index, additional int) {
		if index == len(chars) {
			levels := make(map[string]int, len(current))
			for char, level := range current {
				levels[char] = level
			}
			result = append(result, constellationCombination{Levels: levels, Additional: additional})
			return
		}
		char := chars[index]
		for _, level := range allowed[char] {
			next := additional + level - minimums[char]
			if max != nil && next > *max {
				continue
			}
			current[char] = level
			visit(index+1, next)
		}
	}
	visit(0, 0)
	sort.SliceStable(result, func(i, j int) bool {
		return result[i].Additional < result[j].Additional
	})
	return result
}

func resolveArtifactSets(raw []string, metadata engine.Metadata) ([]artifactRequest, error) {
	names := make(map[string]string, len(metadata.ArtifactNames))
	ambiguous := make(map[string]bool)
	for key, name := range metadata.ArtifactNames {
		if previous, ok := names[name]; ok && previous != key {
			ambiguous[name] = true
		} else {
			names[name] = key
		}
	}
	var result []artifactRequest
	seen := make(map[string]bool)
	for _, entry := range raw {
		fields := strings.Fields(entry)
		if len(fields) == 0 {
			continue
		}
		nameEnd := len(fields)
		var counts []int
		for nameEnd > 0 {
			count, err := strconv.Atoi(fields[nameEnd-1])
			if err != nil {
				break
			}
			if count < 1 || count > 4 {
				return nil, fmt.Errorf("invalid count %d in %q", count, entry)
			}
			counts = append(counts, count)
			nameEnd--
		}
		name := strings.Join(fields[:nameEnd], " ")
		key := name
		if _, ok := metadata.Artifacts[key]; !ok {
			key = names[name]
		}
		if ambiguous[name] {
			return nil, fmt.Errorf("ambiguous Russian artifact name %q", name)
		}
		if _, ok := metadata.Artifacts[key]; !ok {
			return nil, fmt.Errorf("unknown artifact set %q", name)
		}
		if seen[key] {
			return nil, fmt.Errorf("duplicate artifact set %q", key)
		}
		seen[key] = true
		if len(counts) == 0 {
			counts = []int{4}
		}
		sort.Ints(counts)
		uniqueCounts := counts[:0]
		for _, count := range counts {
			if len(uniqueCounts) == 0 || uniqueCounts[len(uniqueCounts)-1] != count {
				uniqueCounts = append(uniqueCounts, count)
			}
		}
		result = append(result, artifactRequest{Key: key, Counts: uniqueCounts, Index: len(result)})
	}
	return result, nil
}

func artifactCombinations(requests []artifactRequest, total int) [][]artifactCombinationItem {
	var result [][]artifactCombinationItem
	var selected []artifactCombinationItem
	var visit func(int, int)
	visit = func(index, remaining int) {
		if index == len(requests) {
			if remaining == 0 {
				result = append(result, append([]artifactCombinationItem(nil), selected...))
			}
			return
		}
		request := requests[index]
		visit(index+1, remaining)
		for _, count := range request.Counts {
			if count > remaining {
				continue
			}
			selected = append(selected, artifactCombinationItem{Key: request.Key, Count: count})
			visit(index+1, remaining-count)
			selected = selected[:len(selected)-1]
		}
	}
	visit(0, total)
	return result
}

func parseConstellationEntry(raw string, baseline int) (constellationEntry, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return constellationEntry{}, fmt.Errorf("empty constellation entry")
	}
	low, high := baseline, 6
	include := make(map[int]bool)
	exclude := make(map[int]bool)
	var bounds []int
	for _, field := range fields[1:] {
		if strings.HasPrefix(field, "+") || strings.HasPrefix(field, "-") {
			n, err := strconv.Atoi(field[1:])
			if err != nil || n < 0 || n > 6 {
				return constellationEntry{}, fmt.Errorf("invalid token %q", field)
			}
			if field[0] == '+' {
				include[n] = true
			} else {
				exclude[n] = true
			}
			continue
		}
		n, err := strconv.Atoi(field)
		if err != nil || n < 0 || n > 6 {
			return constellationEntry{}, fmt.Errorf("invalid bound %q", field)
		}
		bounds = append(bounds, n)
	}
	switch len(bounds) {
	case 1:
		high = bounds[0]
	case 2:
		low, high = bounds[0], bounds[1]
	default:
		if len(bounds) > 2 {
			return constellationEntry{}, fmt.Errorf("too many constellation bounds")
		}
	}
	if low > high {
		return constellationEntry{}, fmt.Errorf("lower bound %d exceeds upper bound %d", low, high)
	}
	set := make(map[int]bool)
	for level := low; level <= high; level++ {
		set[level] = true
	}
	for level := range include {
		set[level] = true
	}
	for level := range exclude {
		delete(set, level)
	}
	levels := make([]int, 0, len(set))
	for level := range set {
		levels = append(levels, level)
	}
	sort.Ints(levels)
	if len(levels) == 0 {
		return constellationEntry{}, fmt.Errorf("no constellation levels remain")
	}
	return constellationEntry{char: fields[0], levels: levels}, nil
}
