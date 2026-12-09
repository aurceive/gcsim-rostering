package report_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/ods"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/report"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/resume"
)

func TestWeaponReportUsesRosterLayoutAndConfigSheetAfterTechnical(t *testing.T) {
	plan := []domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{
		{
			Key: "a-1", Scenario: "weapons", VariantName: "kqms", DisplayName: "Оружие A",
			WeaponRefine: 1, MainStats: "atk%=0.466 pyro%=0.466 cr=0.311",
			Target: domain.TargetTeamDPS, Baseline: true, BaselineGroup: "kqms",
		},
		{
			Key: "a-2", Scenario: "weapons", VariantName: "kqms", DisplayName: "Оружие A",
			WeaponRefine: 1, MainStats: "atk%=0.466 pyro%=0.466 cd=0.622",
			Target: domain.TargetTeamDPS, Baseline: true, BaselineGroup: "kqms",
		},
	}}}
	results := map[string]domain.RunResult{
		"a-1": {Key: "a-1", Status: domain.RunCompleted, TeamDPS: 1000, CharDPS: 500, SimulatorConfig: "config-a-1"},
		"a-2": {Key: "a-2", Status: domain.RunCompleted, TeamDPS: 950, CharDPS: 490, SimulatorConfig: "config-a-2"},
	}
	path := filepath.Join(t.TempDir(), "weapons.ods")
	if err := report.Write(path, plan, results, resume.Checkpoint{ProjectName: "test"}, report.SourceFiles{}); err != nil {
		t.Fatal(err)
	}
	workbook, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(workbook.Sheets))
	for _, sheet := range workbook.Sheets {
		names = append(names, sheet.Name)
	}
	technical, config := -1, -1
	for i, name := range names {
		if name == "Technical" {
			technical = i
		}
		if name == "Weapons Config" {
			config = i
		}
	}
	if technical < 0 || config != technical+1 {
		t.Fatalf("Weapons Config must immediately follow Technical: %v", names)
	}
	weapons := workbook.Sheets[1]
	if len(weapons.Rows) < 4 || weapons.Rows[1][0] != "kqms" {
		t.Fatalf("missing weapon roster variant header: %#v", weapons.Rows)
	}
	if weapons.Rows[2][0] != "Weapon" || weapons.Rows[2][8] != "MS 2" {
		t.Fatalf("unexpected weapon headers: %#v", weapons.Rows[2])
	}
	for _, row := range weapons.Rows[3:] {
		for _, value := range row {
			if strings.Contains(value, "config-a-") {
				t.Fatal("Weapons sheet must not contain simulator configs")
			}
		}
	}
	configRows := workbook.Sheets[config].Rows
	foundConfig := false
	for _, row := range configRows[3:] {
		for _, value := range row {
			foundConfig = foundConfig || strings.Contains(value, "config-a-")
		}
	}
	if !foundConfig {
		t.Fatal("Weapons Config sheet is missing simulator configs")
	}
}

func TestERPercentagesAcrossScenarioSheets(t *testing.T) {
	plans := []domain.Plan{
		{Scenario: "weapons", Specs: []domain.RunSpec{
			{Key: "w1", Scenario: "weapons", VariantName: "one", BaselineGroup: "one", DisplayName: "Bow", WeaponRefine: 1},
			{Key: "w2", Scenario: "weapons", VariantName: "two", BaselineGroup: "two", DisplayName: "Bow", WeaponRefine: 1},
		}},
		{Scenario: "growth", Specs: []domain.RunSpec{{Key: "g", Scenario: "growth", SortGroup: "one"}}},
		{Scenario: "talents", Specs: []domain.RunSpec{{Key: "t", Scenario: "talents"}}},
		{Scenario: "levels", Specs: []domain.RunSpec{{Key: "l", Scenario: "levels"}}},
	}
	results := map[string]domain.RunResult{}
	for _, key := range []string{"w1", "w2", "g", "t", "l"} {
		results[key] = domain.RunResult{Key: key, Status: domain.RunCompleted, TeamDPS: 100, ER: 1.2345}
	}
	path := filepath.Join(t.TempDir(), "results.ods")
	if err := report.Write(path, plans, results, resume.Checkpoint{}, report.SourceFiles{}); err != nil {
		t.Fatal(err)
	}
	workbook, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string][]int{
		"Weapons": {6, 14}, "Weapons Config": {6, 15},
		"Growth Summary": {7}, "Growth Summary Config": {7},
		"Growth": {7}, "Growth Config": {7},
		"Talents": {7}, "Talents Config": {7},
		"Levels": {7}, "Levels Config": {7},
	}
	for _, sheet := range workbook.Sheets {
		columns, ok := checks[sheet.Name]
		if !ok {
			continue
		}
		for _, column := range columns {
			found := false
			for _, row := range sheet.Rows {
				if len(row) > column && row[column] == "123.45%" {
					found = true
				}
			}
			if !found {
				t.Errorf("%s column %d: ER percentage missing", sheet.Name, column)
			}
		}
		delete(checks, sheet.Name)
	}
	if len(checks) != 0 {
		t.Fatalf("missing sheets: %v", checks)
	}
}

func TestScenarioResultsSortByTargetExceptConstellations(t *testing.T) {
	plan := []domain.Plan{
		{Scenario: "growth", Specs: []domain.RunSpec{
			{Key: "low", Scenario: "growth", Label: "low", Target: domain.TargetTeamDPS},
			{Key: "high", Scenario: "growth", Label: "high", Target: domain.TargetTeamDPS},
		}},
		{Scenario: "constellations", Specs: []domain.RunSpec{
			{Key: "c0", Scenario: "constellations", Label: "C0", Target: domain.TargetTeamDPS},
			{Key: "c1", Scenario: "constellations", Label: "C1", Target: domain.TargetTeamDPS},
		}},
	}
	results := map[string]domain.RunResult{
		"low":  {Key: "low", Status: domain.RunCompleted, TeamDPS: 100},
		"high": {Key: "high", Status: domain.RunCompleted, TeamDPS: 200},
		"c0":   {Key: "c0", Status: domain.RunCompleted, TeamDPS: 200},
		"c1":   {Key: "c1", Status: domain.RunCompleted, TeamDPS: 100},
	}
	path := filepath.Join(t.TempDir(), "sort.ods")
	if err := report.Write(path, plan, results, resume.Checkpoint{ProjectName: "test"}, report.SourceFiles{}); err != nil {
		t.Fatal(err)
	}
	workbook, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	growthIndex, constellationIndex := -1, -1
	for i, sheet := range workbook.Sheets {
		if sheet.Name == "Growth" {
			growthIndex = i
		}
		if sheet.Name == "Constellations Summary" {
			constellationIndex = i
		}
	}
	if growthIndex < 0 || workbook.Sheets[growthIndex].Rows[2][1] != "high" {
		t.Fatalf("growth is not target-sorted: %#v", workbook.Sheets)
	}
	if constellationIndex < 0 || workbook.Sheets[constellationIndex].Rows[2][2] != "C0" {
		t.Fatalf("constellation order changed: %#v", workbook.Sheets)
	}
}

func TestConstellationInvestmentReportKeepsOriginalBaseline(t *testing.T) {
	plans := []domain.Plan{{Scenario: "constellations", Specs: []domain.RunSpec{
		{Key: "under", Label: "R1", BaselineGroup: "kqms", Additional: -2, Target: domain.TargetTeamDPS},
		{Key: "baseline", Label: "base", BaselineGroup: "kqms", Baseline: true, Target: domain.TargetTeamDPS},
		{Key: "offset", Label: "C2 R1", BaselineGroup: "kqms", Target: domain.TargetTeamDPS},
		{Key: "upgrade", Label: "signature R1", BaselineGroup: "kqms", Additional: 1, Target: domain.TargetTeamDPS},
	}}}
	results := map[string]domain.RunResult{
		"under":    {Status: domain.RunCompleted, TeamDPS: 80},
		"baseline": {Status: domain.RunCompleted, TeamDPS: 100},
		"offset":   {Status: domain.RunCompleted, TeamDPS: 150},
		"upgrade":  {Status: domain.RunCompleted, TeamDPS: 200},
	}
	path := filepath.Join(t.TempDir(), "constellations.ods")
	if err := report.Write(path, plans, results, resume.Checkpoint{}, report.SourceFiles{}); err != nil {
		t.Fatal(err)
	}
	book, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range book.Sheets {
		if sheet.Name != "Constellations Summary" {
			continue
		}
		rows := sheet.Rows
		if len(rows) != 5 || rows[2][0] != "-2" || rows[2][4] != "80.0%" ||
			rows[3][0] != "0" || rows[3][2] != "C2 R1" || rows[3][4] != "150.0%" ||
			rows[4][0] != "1" || rows[4][4] != "200.0%" {
			t.Fatalf("incorrect investment baseline or grouping: %#v", rows)
		}
		return
	}
	t.Fatal("Constellations Summary sheet missing")
}

func TestScenarioTitleShowsStableCharacterLevelAndConstellation(t *testing.T) {
	plan := []domain.Plan{{Scenario: "sets", Specs: []domain.RunSpec{{
		Key: "set", Scenario: "sets", Character: "fischl", Target: domain.TargetTeamDPS,
		Mutations: []domain.Mutation{{Type: domain.MutationSets, Character: "fischl", Values: []string{"goldentroupe 4"}}},
	}}}}
	path := filepath.Join(t.TempDir(), "title.ods")
	sources := report.SourceFiles{SimConfig: "fischl char lvl=80/90 cons=6 talent=9,9,9;\nbennett char lvl=90/90 cons=5 talent=9,9,9;"}
	if err := report.Write(path, plan, map[string]domain.RunResult{}, resume.Checkpoint{ProjectName: "test"}, sources); err != nil {
		t.Fatal(err)
	}

	workbook, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	title := workbook.Sheets[1].Rows[0]
	if title[2] != "Fischl 80/90 C6" || title[3] != "Bennett C5" {
		t.Fatalf("character state is missing from title row: %#v", title)
	}
}

func TestDefaultPathUsesRLShortName(t *testing.T) {
	for _, test := range []struct {
		character string
		name      string
		suffix    string
	}{
		{"tsaritsa", "demo", "_rl_tsaritsa_demo.ods"},
		{"tsaritsa", "", "_rl_tsaritsa.ods"},
		{"", "demo", "_rl_demo.ods"},
		{"", "", "_rl.ods"},
	} {
		path := report.DefaultPath(`output\roster_lab`, test.character, test.name)
		if !strings.HasSuffix(filepath.Base(path), test.suffix) {
			t.Errorf("unexpected report filename: %s; want suffix %s", path, test.suffix)
		}
	}
}

func TestWeaponReportUsesAvailableBaselineAndFallsBackToOverall(t *testing.T) {
	tests := []struct {
		name      string
		available bool
		want      string
	}{
		{"available baseline", true, "150.0%"},
		{"no available weapons", false, "100.0%"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plans := []domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{
				{Key: "available", VariantName: "kqms", BaselineGroup: "kqms", DisplayName: "Available", WeaponRefine: 5, Baseline: test.available, WeaponAvailable: test.available},
				{Key: "limited", VariantName: "kqms", BaselineGroup: "kqms", DisplayName: "Limited", WeaponRefine: 1},
			}}}
			results := map[string]domain.RunResult{
				"available": {Status: domain.RunCompleted, TeamDPS: 100, CharDPS: 50},
				"limited":   {Status: domain.RunCompleted, TeamDPS: 150, CharDPS: 75},
			}
			path := filepath.Join(t.TempDir(), "result.ods")
			if err := report.Write(path, plans, results, resume.Checkpoint{}, report.SourceFiles{}); err != nil {
				t.Fatal(err)
			}
			workbook, err := ods.Read(path)
			if err != nil {
				t.Fatal(err)
			}
			row := workbook.Sheets[1].Rows[3]
			if row[0] != "Limited" || row[3] != test.want {
				t.Fatalf("unexpected weapon benchmark row: %#v", row)
			}
		})
	}
}

func TestWeaponBaselineUsesBestMainStatsByTarget(t *testing.T) {
	plans := []domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{
		{Key: "team", VariantName: "kqms", BaselineGroup: "kqms", DisplayName: "Available", WeaponRefine: 5, Baseline: true, WeaponAvailable: true, Target: domain.TargetTeamDPS},
		{Key: "char", VariantName: "kqms", BaselineGroup: "kqms", DisplayName: "Available", WeaponRefine: 5, Baseline: true, WeaponAvailable: true, Target: domain.TargetTeamDPS},
		{Key: "other", VariantName: "kqms", BaselineGroup: "kqms", DisplayName: "Other", WeaponRefine: 1, Target: domain.TargetTeamDPS},
	}}}
	results := map[string]domain.RunResult{
		"team":  {Status: domain.RunCompleted, TeamDPS: 100, CharDPS: 50},
		"char":  {Status: domain.RunCompleted, TeamDPS: 90, CharDPS: 100},
		"other": {Status: domain.RunCompleted, TeamDPS: 150, CharDPS: 75},
	}
	path := filepath.Join(t.TempDir(), "result.ods")
	if err := report.Write(path, plans, results, resume.Checkpoint{}, report.SourceFiles{}); err != nil {
		t.Fatal(err)
	}
	workbook, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	row := workbook.Sheets[1].Rows[3]
	if row[0] != "Other" || row[3] != "150.0%" || row[5] != "150.0%" {
		t.Fatalf("unexpected target-selected baseline: %#v", row)
	}
}

func TestGrowthReportIncludesMainStatsAndLegacyBaselines(t *testing.T) {
	plans := []domain.Plan{{Scenario: "growth", Specs: []domain.RunSpec{
		{Key: "low-1", SortGroup: "low", MainStats: "atk%=0.466 electro%=0.466 cr=0.311", Target: domain.TargetTeamDPS},
		{Key: "low-2", SortGroup: "low", MainStats: "er=0.518 electro%=0.466 cd=0.622", Target: domain.TargetTeamDPS},
		{Key: "high", SortGroup: "high", MainStats: "atk%=0.466 electro%=0.466 cr=0.311", Target: domain.TargetTeamDPS},
	}}}
	results := map[string]domain.RunResult{
		"low-1": {Status: domain.RunCompleted, TeamDPS: 100, CharDPS: 50},
		"low-2": {Status: domain.RunCompleted, TeamDPS: 120, CharDPS: 60},
		"high":  {Status: domain.RunCompleted, TeamDPS: 180, CharDPS: 90},
	}
	path := filepath.Join(t.TempDir(), "growth.ods")
	if err := report.Write(path, plans, results, resume.Checkpoint{}, report.SourceFiles{}); err != nil {
		t.Fatal(err)
	}
	workbook, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	summary := workbook.Sheets[1].Rows
	if summary[2][0] != "high" || summary[2][4] != "150.0%" || summary[3][2] != "ER ELECTRO% CD" || summary[3][4] != "100.0%" {
		t.Fatalf("unexpected growth summary: %#v", summary)
	}
	full := workbook.Sheets[2].Rows
	if full[2][4] != "150.0%" || full[3][4] != "100.0%" || full[4][4] != "83.3%" {
		t.Fatalf("unexpected growth full percentages: %#v", full)
	}
}

func TestAllScenarioConfigSheetsFollowTechnical(t *testing.T) {
	plan := []domain.Plan{{Scenario: "growth", Specs: []domain.RunSpec{{
		Key: "growth", Scenario: "growth", Label: "kqms", Target: domain.TargetTeamDPS,
	}}}}
	path := filepath.Join(t.TempDir(), "configs.ods")
	if err := report.Write(path, plan, map[string]domain.RunResult{
		"growth": {Key: "growth", Status: domain.RunCompleted, TeamDPS: 1000, SimulatorConfig: "config"},
	}, resume.Checkpoint{ProjectName: "test"}, report.SourceFiles{}); err != nil {
		t.Fatal(err)
	}
	workbook, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(workbook.Sheets))
	for _, sheet := range workbook.Sheets {
		names = append(names, sheet.Name)
	}
	if strings.Join(names, ",") != "Run Summary,Growth Summary,Growth,Technical,Growth Summary Config,Growth Config" {
		t.Fatalf("unexpected sheet layout: %v", names)
	}
	for _, value := range workbook.Sheets[2].Rows[2] {
		if value == "config" {
			t.Fatal("plain Growth sheet contains simulator config")
		}
	}
	found := false
	for _, value := range workbook.Sheets[5].Rows[2] {
		found = found || value == "config"
	}
	if !found {
		t.Fatal("Growth Config is missing simulator config")
	}
}

func TestWriteSupportsResumeAndRemovesResolvedErrors(t *testing.T) {
	plan := []domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{{
		Key: "run-1", Scenario: "weapons", Label: "weapon", Target: domain.TargetTeamDPS,
	}}}}
	results := map[string]domain.RunResult{
		"run-1": {Key: "run-1", Status: domain.RunFailed, Scenario: "weapons", Label: "weapon", Error: "engine failed"},
	}
	path := filepath.Join(t.TempDir(), "result.ods")
	checkpoint := resume.Checkpoint{
		ProjectName: "test", ConfigHash: "config", SimHash: "sim", EngineName: "gcsim", Team: []string{"fischl"},
	}
	sources := report.SourceFiles{
		ConfigName: "roster_lab.yaml", Config: "project: test",
		SimName: "sim_config.dart", SimConfig: "char line\nattack line",
	}
	if err := report.Write(path, plan, results, checkpoint, sources); err != nil {
		t.Fatal(err)
	}
	loaded, err := resume.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Results) != 1 || loaded.Results[0].Status != domain.RunFailed {
		t.Fatalf("checkpoint lost failed run: %#v", loaded.Results)
	}

	results["run-1"] = domain.RunResult{
		Key: "run-1", Status: domain.RunCompleted, Scenario: "weapons", Label: "weapon",
		TeamDPS: 12345,
	}
	if err := report.Write(path, plan, results, checkpoint, sources); err != nil {
		t.Fatal(err)
	}
	workbook, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range workbook.Sheets {
		if sheet.Name == "Errors" {
			t.Fatal("Errors sheet must be removed after the failed run succeeds")
		}
	}
	config, ok := ods.TechnicalValue(workbook, "sim_config.dart")
	if !ok || config != "char line\nattack line" {
		t.Fatalf("sim config was not preserved: %q", config)
	}
}
