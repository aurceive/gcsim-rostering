package planner

import (
	"strings"
	"testing"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/engine"
	"gopkg.in/yaml.v3"
)

func exclusionMetadata() engine.Metadata {
	return engine.Metadata{
		Characters: map[string]engine.Character{"fischl": {WeaponClass: "BOW"}},
		Weapons: map[string]engine.Weapon{
			"skywardharp":    {Rarity: 5, WeaponClass: "BOW"},
			"polarstar":      {Rarity: 5, WeaponClass: "BOW"},
			"favoniuswarbow": {Rarity: 4, WeaponClass: "BOW"},
			"shortbow":       {Rarity: 3, WeaponClass: "BOW"},
			"sword":          {Rarity: 4, WeaponClass: "SWORD"},
		},
		WeaponNames: map[string]string{
			"skywardharp": "Небесное крыло", "favoniuswarbow": "Боевой лук Фавония",
		},
	}
}

func TestWeaponExclusionsFilterDefaultAndExplicitSelections(t *testing.T) {
	tests := []struct {
		name string
		cfg  domain.WeaponScenario
		want map[string]bool
	}{
		{
			name: "default list with whole weapon and one refine excluded",
			cfg: domain.WeaponScenario{
				ScenarioBase: domain.ScenarioBase{Enabled: true}, MinimumRarity: 3,
				Exclude: []string{"Небесное крыло", "favoniuswarbow 1", "shortbow"},
			},
			want: map[string]bool{"polarstar R1": true, "favoniuswarbow R5": true},
		},
		{
			name: "append list and duplicate exclusions with whole weapon winning",
			cfg: domain.WeaponScenario{
				ScenarioBase: domain.ScenarioBase{Enabled: true}, MinimumRarity: 5,
				Items:   domain.WeaponSelection{Append: true, Items: []string{"favoniuswarbow 1 5", "shortbow"}},
				Exclude: []string{"favoniuswarbow 1", "Боевой лук Фавония", "shortbow"},
			},
			want: map[string]bool{"skywardharp R1": true, "polarstar R1": true},
		},
		{
			name: "explicit selection removes only specified refines",
			cfg: domain.WeaponScenario{
				ScenarioBase: domain.ScenarioBase{Enabled: true},
				Items:        domain.WeaponSelection{Items: []string{"favoniuswarbow 1 2 5"}},
				Exclude:      []string{"Боевой лук Фавония 1 5"},
			},
			want: map[string]bool{"favoniuswarbow R2": true},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			project := domain.ProjectConfig{
				Project:   domain.Project{TargetCharacter: "fischl"},
				Scenarios: domain.Scenarios{Weapons: test.cfg},
			}
			plans, err := Build(Context{Config: plannerConfig, Project: project, Metadata: exclusionMetadata()})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for _, spec := range plans[0].Specs {
				got[spec.Mutations[0].Values[0]+" R"+spec.Mutations[0].Values[1]] = true
			}
			if len(got) != len(test.want) {
				t.Fatalf("got %#v, want %#v", got, test.want)
			}
			for key := range test.want {
				if !got[key] {
					t.Errorf("missing %s: %#v", key, got)
				}
			}
		})
	}
}

func TestWeaponExclusionValidatesBaselineAndInput(t *testing.T) {
	tests := []struct {
		name      string
		available string
		exclude   []string
		wantError string
	}{
		{"explicit baseline refine", "favoniuswarbow 1", []string{"favoniuswarbow 1"}, "available_weapon"},
		{"baseline all refines", "favoniuswarbow", []string{"favoniuswarbow"}, "available_weapon"},
		{"baseline each refine", "favoniuswarbow", []string{"favoniuswarbow 1 5"}, "available_weapon"},
		{"unknown weapon", "", []string{"unknown"}, "unknown weapon"},
		{"wrong class", "", []string{"sword"}, "incompatible class"},
		{"invalid refine", "", []string{"skywardharp 6"}, "invalid refine"},
		{"empty entry", "", []string{""}, "empty weapon exclusion"},
		{"all selected excluded", "", []string{"favoniuswarbow"}, "no weapon runs remain"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := domain.WeaponScenario{
				ScenarioBase: domain.ScenarioBase{Enabled: true},
				Items:        domain.WeaponSelection{Items: []string{"favoniuswarbow"}},
				Available:    test.available, Exclude: test.exclude,
			}
			project := domain.ProjectConfig{Project: domain.Project{TargetCharacter: "fischl"}, Scenarios: domain.Scenarios{Weapons: cfg}}
			_, err := Build(Context{Config: plannerConfig, Project: project, Metadata: exclusionMetadata()})
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("got error %v, want %q", err, test.wantError)
			}
		})
	}
	project := domain.ProjectConfig{
		Project: domain.Project{TargetCharacter: "fischl"},
		Scenarios: domain.Scenarios{Weapons: domain.WeaponScenario{
			ScenarioBase: domain.ScenarioBase{Enabled: true},
			Available:    "favoniuswarbow", Items: domain.WeaponSelection{Items: []string{"favoniuswarbow"}},
			Exclude: []string{"favoniuswarbow 5"},
		}},
	}
	plans, err := Build(Context{Config: plannerConfig, Project: project, Metadata: exclusionMetadata()})
	if err != nil || len(plans[0].Specs) != 1 || !plans[0].Specs[0].Baseline || plans[0].Specs[0].WeaponRefine != 1 {
		t.Fatalf("remaining baseline refine should be usable: plans=%#v err=%v", plans, err)
	}
}

func TestWeaponExclusionYAML(t *testing.T) {
	raw := `version: 1
project:
  name: test
  target_character: fischl
scenarios:
  weapons:
    enabled: true
    exclude: [skywardharp, "Боевой лук Фавония 1"]
`
	var project domain.ProjectConfig
	decoder := yaml.NewDecoder(strings.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&project); err != nil {
		t.Fatal(err)
	}
	if err := project.Validate(); err != nil {
		t.Fatal(err)
	}
	plans, err := Build(Context{Config: plannerConfig, Project: project, Metadata: exclusionMetadata()})
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range plans[0].Specs {
		if spec.Mutations[0].Values[0] == "skywardharp" ||
			spec.Mutations[0].Values[0] == "favoniuswarbow" && spec.WeaponRefine == 1 {
			t.Fatalf("excluded weapon was planned: %#v", spec)
		}
	}
}
