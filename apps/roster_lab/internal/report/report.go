package report

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/configedit"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/ods"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/resume"
)

type SourceFiles struct {
	ConfigName string
	Config     string
	SimName    string
	SimConfig  string
}

func Write(path string, plans []domain.Plan, results map[string]domain.RunResult, checkpoint resume.Checkpoint, sources SourceFiles) error {
	specByKey := make(map[string]domain.RunSpec)
	var allSpecs []domain.RunSpec
	for _, plan := range plans {
		for _, spec := range plan.Specs {
			specByKey[spec.Key] = spec
			allSpecs = append(allSpecs, spec)
		}
	}
	for key := range results {
		if _, ok := specByKey[key]; !ok {
			return fmt.Errorf("cannot save result %q without its specification", key)
		}
	}
	checkpoint.Version = resume.CheckpointVersion
	checkpoint.UpdatedAt = time.Now()
	checkpoint.Specs = allSpecs
	checkpoint.Results = orderedResults(allSpecs, results)
	encoded, err := ods.EncodeJSON(checkpoint)
	if err != nil {
		return err
	}
	workbook := ods.Workbook{}
	workbook.Sheets = append(workbook.Sheets, summarySheet(plans, results))
	scenario, config := scenarioSheets(plans, results, specByKey, sources)
	workbook.Sheets = append(workbook.Sheets, scenario...)
	workbook.Sheets = append(workbook.Sheets, technicalSheet(encoded, sources))
	workbook.Sheets = append(workbook.Sheets, config...)
	if errorRows := errorSheet(results, specByKey); len(errorRows) > 1 {
		workbook.Sheets = append(workbook.Sheets, ods.Sheet{Name: "Errors", Rows: errorRows})
	}
	return ods.Write(path, workbook)
}

func summarySheet(plans []domain.Plan, results map[string]domain.RunResult) ods.Sheet {
	rows := [][]string{{"Scenario", "Planned", "Completed", "Failed", "Status"}}
	for _, plan := range plans {
		completed, failed := 0, 0
		for _, spec := range plan.Specs {
			result, ok := results[spec.Key]
			if !ok {
				continue
			}
			switch result.Status {
			case domain.RunCompleted:
				completed++
			case domain.RunFailed:
				failed++
			}
		}
		status := "pending"
		if completed == len(plan.Specs) && failed == 0 {
			status = "completed"
		} else if completed > 0 || failed > 0 {
			status = "partial"
		}
		rows = append(rows, []string{plan.Scenario, fmt.Sprint(len(plan.Specs)), fmt.Sprint(completed), fmt.Sprint(failed), status})
	}
	return ods.Sheet{Name: "Run Summary", Rows: rows}
}

func scenarioSheets(plans []domain.Plan, results map[string]domain.RunResult, specs map[string]domain.RunSpec, sources SourceFiles) ([]ods.Sheet, []ods.Sheet) {
	var sheets []ods.Sheet
	var configSheets []ods.Sheet
	for _, plan := range plans {
		switch plan.Scenario {
		case "weapons":
			sheets = append(sheets, weaponsSheet(plan, results, specs, sources, false))
			configSheets = append(configSheets, weaponsSheet(plan, results, specs, sources, true))
		case "constellations":
			summary, full := constellationSheets(plan, results, sources, false)
			summaryConfig, fullConfig := constellationSheets(plan, results, sources, true)
			sheets = append(sheets, summary, full)
			configSheets = append(configSheets, summaryConfig, fullConfig)
		case "growth":
			sheets = append(sheets, growthSummarySheet(plan, results, sources, false), standardScenarioSheet(plan, results, sources, false))
			configSheets = append(configSheets, growthSummarySheet(plan, results, sources, true), standardScenarioSheet(plan, results, sources, true))
		case "talents":
			sheets = append(sheets, talentSheet(plan, results, sources, false))
			configSheets = append(configSheets, talentSheet(plan, results, sources, true))
		default:
			sheets = append(sheets, standardScenarioSheet(plan, results, sources, false))
			configSheets = append(configSheets, standardScenarioSheet(plan, results, sources, true))
		}
	}
	return sheets, configSheets
}

func standardScenarioSheet(plan domain.Plan, results map[string]domain.RunResult, sources SourceFiles, withConfig bool) ods.Sheet {
	headers := []string{"Section", "Variant", "Status", "Team DPS", "Team %", "Char DPS", "Char %", "ER", "Error"}
	if withConfig {
		headers = []string{"Section", "Variant", "Status", "Team DPS", "Team %", "Char DPS", "Char %", "ER", "Sim Config", "Error"}
	}
	rows := [][]string{headers}
	teamBase, charBase := baseline(plan.Specs, results)
	if plan.Scenario == "growth" && len(plan.Specs) > 0 {
		team, char := 0, 0
		for _, spec := range plan.Specs {
			result := results[spec.Key]
			if spec.SortGroup == plan.Specs[0].SortGroup && result.Status == domain.RunCompleted {
				team = max(team, result.TeamDPS)
				char = max(char, result.CharDPS)
			}
		}
		teamBase[""], charBase[""] = team, char
	}
	for _, spec := range sortSpecsByResult(plan.Specs, results) {
		result := results[spec.Key]
		row := []string{spec.Section, spec.Label, string(result.Status), number(result.TeamDPS), percent(result.TeamDPS, teamBase[spec.BaselineGroup], result.Status), number(result.CharDPS), percent(result.CharDPS, charBase[spec.BaselineGroup], result.Status), float(result.ER)}
		if withConfig {
			row = append(row, result.SimulatorConfig)
		}
		rows = append(rows, append(row, result.Error))
	}
	rows = append([][]string{scenarioTitleRow(plan, sources.SimConfig, len(rows[0]))}, rows...)
	name := titleByScenario(plan.Scenario)
	if withConfig {
		name += " Config"
	}
	return ods.Sheet{Name: name, Rows: rows, PercentageColumns: []int{7}, DataStartRow: 2}
}

func constellationSheets(plan domain.Plan, results map[string]domain.RunResult, sources SourceFiles, withConfig bool) (ods.Sheet, ods.Sheet) {
	fullSpecs := append([]domain.RunSpec(nil), plan.Specs...)
	sort.SliceStable(fullSpecs, func(i, j int) bool {
		if fullSpecs[i].Additional != fullSpecs[j].Additional {
			return fullSpecs[i].Additional < fullSpecs[j].Additional
		}
		return metric(results[fullSpecs[i].Key], fullSpecs[i].Target) > metric(results[fullSpecs[j].Key], fullSpecs[j].Target)
	})
	summaryByKey := make(map[string]domain.RunSpec)
	groupBest := make(map[string]int)
	var order []string
	for _, spec := range fullSpecs {
		key := fmt.Sprintf("%s/%d", spec.BaselineGroup, spec.Additional)
		if result := results[spec.Key]; result.Status == domain.RunCompleted {
			groupBest[key] = max(groupBest[key], metric(result, spec.Target))
		}
		if previous, ok := summaryByKey[key]; !ok {
			order = append(order, key)
			summaryByKey[key] = spec
		} else if metric(results[spec.Key], spec.Target) > metric(results[previous.Key], previous.Target) {
			summaryByKey[key] = spec
		}
	}
	build := func(summary bool) ods.Sheet {
		headers := []string{"Additional", "Variant", "Label", "Team DPS", "Team %", "Char DPS", "Char %", "Best %", "Error"}
		if withConfig {
			headers = append(headers[:8], "Sim Config", "Error")
		}
		rows := [][]string{headers}
		teamBase, charBase := baseline(plan.Specs, results)
		specs := fullSpecs
		if summary {
			specs = nil
			for _, key := range order {
				specs = append(specs, summaryByKey[key])
			}
		}
		for _, spec := range specs {
			result := results[spec.Key]
			best := groupBest[fmt.Sprintf("%s/%d", spec.BaselineGroup, spec.Additional)]
			bestPct := ""
			if best > 0 && result.Status == domain.RunCompleted {
				bestPct = fmt.Sprintf("%.1f%%", float64(metric(result, spec.Target))/float64(best)*100)
			}
			row := []string{strconv.Itoa(spec.Additional), spec.BaselineGroup, spec.Label, number(result.TeamDPS), percent(result.TeamDPS, teamBase[spec.BaselineGroup], result.Status), number(result.CharDPS), percent(result.CharDPS, charBase[spec.BaselineGroup], result.Status), bestPct}
			if withConfig {
				row = append(row, result.SimulatorConfig)
			}
			rows = append(rows, append(row, result.Error))
		}
		rows = append([][]string{scenarioTitleRow(plan, sources.SimConfig, len(rows[0]))}, rows...)
		name := "Constellations Full"
		if summary {
			name = "Constellations Summary"
		}
		if withConfig {
			name += " Config"
		}
		return ods.Sheet{Name: name, Rows: rows}
	}
	return build(true), build(false)
}

func growthSummarySheet(plan domain.Plan, results map[string]domain.RunResult, sources SourceFiles, withConfig bool) ods.Sheet {
	best := make(map[string]domain.RunSpec)
	for _, spec := range plan.Specs {
		key := spec.SortGroup + "/" + spec.BaselineGroup
		previous, ok := best[key]
		if !ok || (results[spec.Key].Status == domain.RunCompleted &&
			(results[previous.Key].Status != domain.RunCompleted || metric(results[spec.Key], spec.Target) > metric(results[previous.Key], previous.Target))) {
			best[key] = spec
		}
	}
	var keys []string
	for key := range best {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	headers := []string{"Investment", "Variant", "Main Stats", "Team DPS", "Team %", "Char DPS", "Char %", "ER", "Error"}
	if withConfig {
		headers = append(headers[:8], "Sim Config", "Error")
	}
	rows := [][]string{headers}
	teamBase, charBase := 0, 0
	for _, spec := range best {
		result := results[spec.Key]
		if result.Status != domain.RunCompleted {
			continue
		}
		if result.TeamDPS > 0 && (teamBase == 0 || result.TeamDPS < teamBase) {
			teamBase = result.TeamDPS
		}
		if result.CharDPS > 0 && (charBase == 0 || result.CharDPS < charBase) {
			charBase = result.CharDPS
		}
	}
	for _, key := range keys {
		spec := best[key]
		result := results[spec.Key]
		row := []string{spec.SortGroup, spec.BaselineGroup, mainStatCodes(spec.MainStats), number(result.TeamDPS), percent(result.TeamDPS, teamBase, result.Status), number(result.CharDPS), percent(result.CharDPS, charBase, result.Status), float(result.ER)}
		if withConfig {
			row = append(row, result.SimulatorConfig)
		}
		rows = append(rows, append(row, result.Error))
	}
	rows = append([][]string{scenarioTitleRow(plan, sources.SimConfig, len(rows[0]))}, rows...)
	name := "Growth Summary"
	if withConfig {
		name += " Config"
	}
	return ods.Sheet{Name: name, Rows: rows, PercentageColumns: []int{7}, DataStartRow: 2}
}

func talentSheet(plan domain.Plan, results map[string]domain.RunResult, sources SourceFiles, withConfig bool) ods.Sheet {
	headers := []string{"Section", "Talents", "Status", "Team DPS", "Team %", "Char DPS", "Char %", "ER", "Error"}
	if withConfig {
		headers = append(headers[:8], "Sim Config", "Error")
	}
	rows := [][]string{headers}
	teamBase, charBase := baseline(plan.Specs, results)
	for _, section := range []string{"", "auto", "skill", "burst"} {
		rows = append(rows, []string{section})
		for _, spec := range plan.Specs {
			if spec.Section != section {
				continue
			}
			result := results[spec.Key]
			row := []string{spec.Section, spec.Label, string(result.Status), number(result.TeamDPS), percent(result.TeamDPS, teamBase[spec.BaselineGroup], result.Status), number(result.CharDPS), percent(result.CharDPS, charBase[spec.BaselineGroup], result.Status), float(result.ER)}
			if withConfig {
				row = append(row, result.SimulatorConfig)
			}
			rows = append(rows, append(row, result.Error))
		}
	}
	rows = append([][]string{scenarioTitleRow(plan, sources.SimConfig, len(rows[0]))}, rows...)
	name := "Talents"
	if withConfig {
		name += " Config"
	}
	return ods.Sheet{Name: name, Rows: rows, PercentageColumns: []int{7}, DataStartRow: 2}
}

func titleByScenario(scenario string) string {
	if name := map[string]string{"growth": "Growth", "sets": "Sets", "substats": "Substats", "levels": "Levels"}[scenario]; name != "" {
		return name
	}
	return titleCase(strings.ReplaceAll(scenario, "_", " "))
}

type weaponRow struct {
	spec   domain.RunSpec
	result domain.RunResult
}

type weaponGroup struct {
	weapon  string
	refine  int
	variant string
	target  domain.Target
	rows    []weaponRow
}

func weaponsSheet(plan domain.Plan, results map[string]domain.RunResult, specs map[string]domain.RunSpec, sources SourceFiles, withConfig bool) ods.Sheet {
	grouped := make(map[string]*weaponGroup)
	var variantOrder []string
	seenVariants := make(map[string]bool)
	maxAlternatives := 0
	for _, spec := range plan.Specs {
		if !seenVariants[spec.VariantName] {
			seenVariants[spec.VariantName] = true
			variantOrder = append(variantOrder, spec.VariantName)
		}
		key := spec.VariantName + "\x00" + spec.DisplayName + "\x00" + strconv.Itoa(spec.WeaponRefine)
		group := grouped[key]
		if group == nil {
			group = &weaponGroup{
				weapon: spec.DisplayName, refine: spec.WeaponRefine,
				variant: spec.VariantName, target: spec.Target,
			}
			grouped[key] = group
		}
		group.rows = append(group.rows, weaponRow{spec: spec, result: results[spec.Key]})
	}

	byVariant := make(map[string][]*weaponGroup, len(variantOrder))
	teamBase, charBase := make(map[string]int), make(map[string]int)
	availableTeam, availableChar := make(map[string]int), make(map[string]int)
	overallTeam, overallChar := make(map[string]int), make(map[string]int)
	for _, group := range grouped {
		sort.SliceStable(group.rows, func(i, j int) bool {
			if (group.rows[i].result.Status == domain.RunCompleted) != (group.rows[j].result.Status == domain.RunCompleted) {
				return group.rows[i].result.Status == domain.RunCompleted
			}
			return metric(group.rows[i].result, group.target) > metric(group.rows[j].result, group.target)
		})
		best := group.rows[0]
		if best.result.Status == domain.RunCompleted {
			key := best.spec.BaselineGroup
			overallTeam[key] = max(overallTeam[key], best.result.TeamDPS)
			overallChar[key] = max(overallChar[key], best.result.CharDPS)
			if best.spec.WeaponAvailable {
				availableTeam[key] = max(availableTeam[key], best.result.TeamDPS)
				availableChar[key] = max(availableChar[key], best.result.CharDPS)
			}
			if best.spec.Baseline {
				teamBase[key] = max(teamBase[key], best.result.TeamDPS)
				charBase[key] = max(charBase[key], best.result.CharDPS)
			}
		}
		if len(group.rows)-1 > maxAlternatives {
			maxAlternatives = len(group.rows) - 1
		}
		byVariant[group.variant] = append(byVariant[group.variant], group)
	}
	for _, group := range variantOrder {
		if teamBase[group] == 0 && charBase[group] == 0 {
			teamBase[group], charBase[group] = availableTeam[group], availableChar[group]
		}
		if teamBase[group] == 0 {
			teamBase[group] = overallTeam[group]
		}
		if charBase[group] == 0 {
			charBase[group] = overallChar[group]
		}
	}
	for _, variant := range variantOrder {
		sort.SliceStable(byVariant[variant], func(i, j int) bool {
			return metric(byVariant[variant][i].rows[0].result, byVariant[variant][i].target) >
				metric(byVariant[variant][j].rows[0].result, byVariant[variant][j].target)
		})
	}

	blockSize := 8 + maxAlternatives
	if withConfig {
		blockSize++
	}
	rows := [][]string{
		weaponTitleRow(plan.Specs, sources.SimConfig, len(variantOrder)*blockSize),
		make([]string, len(variantOrder)*blockSize),
		make([]string, len(variantOrder)*blockSize),
	}
	for i, variant := range variantOrder {
		offset := i * blockSize
		rows[1][offset] = variant
		for column, header := range []string{"Weapon", "Refine", "Team DPS", "Team %", "Char DPS", "Char %", "ER%", "Main Stats"} {
			rows[2][offset+column] = header
		}
		for alternative := 0; alternative < maxAlternatives; alternative++ {
			rows[2][offset+8+alternative] = "MS " + strconv.Itoa(alternative+2)
		}
		if withConfig {
			rows[2][offset+blockSize-1] = "Config"
		}
	}
	maxRows := 0
	for _, variant := range variantOrder {
		if len(byVariant[variant]) > maxRows {
			maxRows = len(byVariant[variant])
		}
	}
	for rowIndex := 0; rowIndex < maxRows; rowIndex++ {
		row := make([]string, len(variantOrder)*blockSize)
		for variantIndex, variant := range variantOrder {
			groups := byVariant[variant]
			if rowIndex >= len(groups) {
				continue
			}
			group := groups[rowIndex]
			best := group.rows[0]
			offset := variantIndex * blockSize
			row[offset] = group.weapon
			row[offset+1] = strconv.Itoa(group.refine)
			row[offset+2] = number(best.result.TeamDPS)
			row[offset+3] = percent(best.result.TeamDPS, teamBase[variant], best.result.Status)
			row[offset+4] = number(best.result.CharDPS)
			row[offset+5] = percent(best.result.CharDPS, charBase[variant], best.result.Status)
			row[offset+6] = float(best.result.ER)
			row[offset+7] = mainStatCodes(best.spec.MainStats)
			for alternative, item := range group.rows[1:] {
				displayMetric := item.result.TeamDPS
				bestMetric := best.result.TeamDPS
				if group.target == domain.TargetCharDPS {
					displayMetric = item.result.CharDPS
					bestMetric = best.result.CharDPS
				}
				value := ""
				if bestMetric > 0 && item.result.Status == domain.RunCompleted {
					value = fmt.Sprintf("%.2f%% %s", float64(displayMetric)/float64(bestMetric)*100, mainStatCodes(item.spec.MainStats))
				}
				row[offset+8+alternative] = value
			}
			if withConfig {
				row[offset+blockSize-1] = best.result.SimulatorConfig
			}
		}
		rows = append(rows, row)
	}
	name := "Weapons"
	if withConfig {
		name = "Weapons Config"
	}
	_ = specs
	percentageColumns := make([]int, len(variantOrder))
	for i := range variantOrder {
		percentageColumns[i] = i*blockSize + 6
	}
	return ods.Sheet{Name: name, Rows: rows, PercentageColumns: percentageColumns, DataStartRow: 3}
}

func weaponTitleRow(specs []domain.RunSpec, simConfig string, columns int) []string {
	row := make([]string, columns)
	if len(specs) > 0 {
		row[0] = titleCase(specs[0].Character) + " weapon roster"
	}

	party := configedit.CharacterStates(simConfig)
	for i, character := range party {
		column := i + 2
		if column >= columns {
			break
		}
		parts := []string{titleCase(character.Key)}
		if character.Level != "90/90" {
			parts = append(parts, character.Level)
		}
		parts = append(parts, "C"+strconv.Itoa(character.Constellation))
		row[column] = strings.Join(parts, " ")
	}
	if columns > 7 {
		row[7] = time.Now().Format("2006 01 02")
	}
	return row
}

func scenarioTitleRow(plan domain.Plan, simConfig string, columns int) []string {
	row := make([]string, columns)
	row[0] = namesOrTitle(plan.Scenario)
	states := configedit.CharacterStates(simConfig)
	changedLevels := scenarioChanges(plan.Specs, domain.MutationLevel)
	changedCons := scenarioChanges(plan.Specs, domain.MutationConstellation)
	for i, state := range states {
		column := i + 2
		if column >= columns {
			break
		}
		parts := []string{titleCase(state.Key)}
		if !changedLevels[state.Key] && state.Level != "90/90" {
			parts = append(parts, state.Level)
		}
		if !changedCons[state.Key] {
			parts = append(parts, "C"+strconv.Itoa(state.Constellation))
		}
		row[column] = strings.Join(parts, " ")
	}
	if columns > 7 {
		row[7] = time.Now().Format("2006 01 02")
	}
	return row
}

func scenarioChanges(specs []domain.RunSpec, mutationType domain.MutationType) map[string]bool {
	changed := make(map[string]bool)
	for _, spec := range specs {
		for _, mutation := range spec.Mutations {
			if mutation.Type == mutationType {
				changed[mutation.Character] = true
			}
		}
	}
	return changed
}

func namesOrTitle(scenario string) string {
	switch scenario {
	case "growth":
		return "Growth roster"
	case "constellations":
		return "Constellation comparator"
	case "talents":
		return "Talent comparator"
	case "levels":
		return "Level comparator"
	case "sets":
		return "Set comparator"
	case "substats":
		return "Substat comparator"
	default:
		return titleCase(strings.ReplaceAll(scenario, "_", " "))
	}
}

func titleCase(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(value)
	return string(unicode.ToUpper(r)) + value[size:]
}

func mainStatCodes(stats string) string {
	parts := strings.Fields(stats)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		code, _, _ := strings.Cut(part, "=")
		if code != "" {
			out = append(out, strings.ToUpper(code))
		}
	}
	return strings.Join(out, " ")
}

func metric(result domain.RunResult, target domain.Target) int {
	if target == domain.TargetCharDPS {
		return result.CharDPS
	}
	return result.TeamDPS
}

func technicalSheet(encoded string, sources SourceFiles) ods.Sheet {
	return ods.Sheet{
		Name: "Technical",
		Rows: [][]string{
			{"Key", "Value"},
			{"checkpoint", encoded},
			{sources.ConfigName, sources.Config},
			{sources.SimName, sources.SimConfig},
		},
	}
}

func errorSheet(results map[string]domain.RunResult, specs map[string]domain.RunSpec) [][]string {
	rows := [][]string{{"Scenario", "Variant", "Run Key", "Error"}}
	for _, result := range results {
		if result.Status != domain.RunFailed {
			continue
		}
		spec, ok := specs[result.Key]
		if !ok {
			continue
		}
		rows = append(rows, []string{spec.Scenario, spec.Label, result.Key, result.Error})
	}
	return rows
}

func orderedResults(specs []domain.RunSpec, results map[string]domain.RunResult) []domain.RunResult {
	ordered := make([]domain.RunResult, 0, len(results))
	for _, spec := range specs {
		if result, ok := results[spec.Key]; ok {
			ordered = append(ordered, result)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Key < ordered[j].Key })
	return ordered
}

func baseline(specs []domain.RunSpec, results map[string]domain.RunResult) (map[string]int, map[string]int) {
	team := make(map[string]int)
	char := make(map[string]int)
	for _, spec := range specs {
		result, ok := results[spec.Key]
		if !spec.Baseline || !ok || result.Status != domain.RunCompleted {
			continue
		}
		if result.TeamDPS > team[spec.BaselineGroup] {
			team[spec.BaselineGroup] = result.TeamDPS
		}
		if result.CharDPS > char[spec.BaselineGroup] {
			char[spec.BaselineGroup] = result.CharDPS
		}
	}
	return team, char
}

func sortSpecsByResult(specs []domain.RunSpec, results map[string]domain.RunResult) []domain.RunSpec {
	out := append([]domain.RunSpec(nil), specs...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := results[out[i].Key], results[out[j].Key]
		if a.Status == domain.RunCompleted && b.Status != domain.RunCompleted {
			return true
		}
		if a.Status != domain.RunCompleted && b.Status == domain.RunCompleted {
			return false
		}
		if out[i].Target == domain.TargetCharDPS {
			return a.CharDPS > b.CharDPS
		}
		return a.TeamDPS > b.TeamDPS
	})
	return out
}

func percent(value, baseline int, status domain.RunStatus) string {
	if status != domain.RunCompleted || value == 0 || baseline <= 0 {
		return ""
	}
	return fmt.Sprintf("%.1f%%", float64(value)/float64(baseline)*100)
}

func number(value int) string {
	if value == 0 {
		return ""
	}
	return fmt.Sprint(value)
}

func float(value float64) string {
	if value == 0 {
		return ""
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}

func DefaultPath(outputDir, character, name string) string {
	filename := time.Now().Format("20060102") + "_rl"
	if character != "" {
		filename += "_" + character
	}
	if name != "" {
		filename += "_" + name
	}
	return filepath.Join(outputDir, filename+".ods")
}
