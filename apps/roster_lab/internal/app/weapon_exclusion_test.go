package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/engine"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/ods"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/planner"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/report"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/resume"
)

func TestWeaponSourcesValidateOnlyPlannedWeapons(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(data, "weapon_sources_ru.yaml")
	if err := os.WriteFile(path, []byte("selected: [БП]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	metadata := engine.Metadata{
		Weapons: map[string]engine.Weapon{
			"selected": {Rarity: 4, WeaponClass: "BOW"},
			"excluded": {Rarity: 4, WeaponClass: "BOW"},
		},
		WeaponNames: map[string]string{"selected": "Selected", "excluded": "Excluded"},
	}
	plans := []domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{{
		Mutations: []domain.Mutation{{Type: domain.MutationWeapon, Values: []string{"selected", "1"}}},
	}}}}
	ready, err := ensureWeaponSources(root, plans, metadata, map[string][]string{"selected": {"БП"}})
	if err != nil || !ready {
		t.Fatalf("excluded weapon must not block source validation: ready=%v err=%v", ready, err)
	}
	content, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(content), "excluded") {
		t.Fatalf("excluded weapon unexpectedly added to sources: %s, %v", content, err)
	}
	ready, err = ensureWeaponSources(root, plans, metadata, map[string][]string{})
	if err != nil || ready {
		t.Fatalf("missing planned source must be reported: ready=%v err=%v", ready, err)
	}
	content, err = os.ReadFile(path)
	if err != nil || !strings.Contains(string(content), "# Selected\nselected: []") || strings.Contains(string(content), "excluded") {
		t.Fatalf("incorrect source stubs: %s, %v", content, err)
	}
}

func TestExcludedSavedWeaponRemainsInCheckpointAndReport(t *testing.T) {
	metadata := engine.Metadata{
		Characters: map[string]engine.Character{"fischl": {WeaponClass: "BOW"}},
		Weapons: map[string]engine.Weapon{
			"oldbow": {Rarity: 5, WeaponClass: "BOW"}, "newbow": {Rarity: 5, WeaponClass: "BOW"},
		},
		WeaponNames: map[string]string{"oldbow": "Old Bow", "newbow": "New Bow"},
	}
	project := domain.ProjectConfig{
		Project:   domain.Project{TargetCharacter: "fischl"},
		Scenarios: domain.Scenarios{Weapons: domain.WeaponScenario{ScenarioBase: domain.ScenarioBase{Enabled: true}}},
	}
	ctx := planner.Context{Project: project, Metadata: metadata}
	oldPlans, err := planner.Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var oldSpec domain.RunSpec
	for _, spec := range oldPlans[0].Specs {
		if spec.Mutations[0].Values[0] == "oldbow" {
			oldSpec = spec
		}
	}
	if oldSpec.Key == "" {
		t.Fatal("old weapon was not planned")
	}
	project.Scenarios.Weapons.Exclude = []string{"oldbow"}
	ctx.Project = project
	current, err := planner.Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(current[0].Specs) != 1 || current[0].Specs[0].Mutations[0].Values[0] != "newbow" {
		t.Fatalf("excluded weapon still planned: %#v", current)
	}
	oldResult := domain.RunResult{Key: oldSpec.Key, Scenario: "weapons", Status: domain.RunCompleted, TeamDPS: 100}
	checkpoint := resume.Checkpoint{Team: []string{"fischl"}, Specs: []domain.RunSpec{oldSpec}, Results: []domain.RunResult{oldResult}}
	reportPlans, err := resume.MergePlans(current, checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "result.ods")
	if err := report.Write(path, reportPlans, resume.ResultsByKey(checkpoint), checkpoint, report.SourceFiles{}); err != nil {
		t.Fatal(err)
	}
	saved, err := resume.Read(path)
	if err != nil || len(saved.Results) != 1 || saved.Results[0].Key != oldSpec.Key {
		t.Fatalf("excluded previous result lost: %#v, %v", saved.Results, err)
	}
	book, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range book.Sheets {
		if sheet.Name == "Weapons" {
			for _, row := range sheet.Rows {
				if len(row) > 0 && row[0] == "Old Bow" {
					return
				}
			}
		}
	}
	t.Fatal("excluded saved weapon missing from report")
}
