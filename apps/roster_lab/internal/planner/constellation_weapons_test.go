package planner

import (
	"strconv"
	"strings"
	"testing"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/engine"
	"gopkg.in/yaml.v3"
)

const constellationWeaponsConfig = `fischl char lvl=90/90 cons=2 talent=6,6,6;
fischl add weapon="favbow" refine=3 lvl=90/90;
bennett char lvl=90/90 cons=0 talent=6,6,6;
bennett add weapon="baseblade" refine=1 lvl=90/90;`

func constellationWeaponMetadata() engine.Metadata {
	return engine.Metadata{
		Characters: map[string]engine.Character{
			"fischl": {WeaponClass: "BOW"}, "bennett": {WeaponClass: "SWORD"},
		},
		Weapons: map[string]engine.Weapon{
			"favoniuswarbow": {Rarity: 4, WeaponClass: "BOW"},
			"skywardharp":    {Rarity: 5, WeaponClass: "BOW"},
			"polarstar":      {Rarity: 5, WeaponClass: "BOW"},
			"baseblade":      {Rarity: 4, WeaponClass: "SWORD"},
			"newblade":       {Rarity: 5, WeaponClass: "SWORD"},
		},
		WeaponNames: map[string]string{"skywardharp": "Небесное крыло"},
		Aliases:     map[string]string{"favbow": "favoniuswarbow"},
	}
}

func TestConstellationWeaponsCombineAndCountInvestments(t *testing.T) {
	cap := 1
	project := domain.ProjectConfig{
		Project: domain.Project{TargetCharacter: "fischl"},
		Scenarios: domain.Scenarios{Constellations: domain.ConstellationScenario{
			ScenarioBase:  domain.ScenarioBase{Enabled: true},
			Characters:    []string{"fischl 2 4"},
			MaxAdditional: &cap,
			Weapons: map[string][]string{
				"fischl":  {"favoniuswarbow 1 3 5", "Небесное крыло 1 3", "polarstar 1 5", "polarstar 1"},
				"bennett": {"newblade 1"},
			},
		}},
	}
	plans, err := Build(Context{Config: constellationWeaponsConfig, Project: project, Metadata: constellationWeaponMetadata()})
	if err != nil {
		t.Fatal(err)
	}
	specs := plans[0].Specs
	if len(specs) != 11 {
		t.Fatalf("got %d combinations, want 11: %#v", len(specs), specs)
	}
	keys := map[string]bool{}
	baselineCount, negativeCount, offsetCount, newWeaponCount := 0, 0, 0, 0
	for _, spec := range specs {
		if keys[spec.Key] {
			t.Fatalf("duplicate run key for %q", spec.Label)
		}
		keys[spec.Key] = true
		if spec.Additional > cap {
			t.Fatalf("cap exceeded: %#v", spec)
		}
		if spec.Baseline {
			baselineCount++
			if spec.Additional != 0 || len(spec.Mutations) != 1 {
				t.Fatalf("invalid baseline: %#v", spec)
			}
		}
		if spec.Additional < 0 {
			negativeCount++
		}
		if spec.Additional == 0 && spec.LevelsByCharacter["fischl"] == 4 && strings.Contains(spec.Label, "favoniuswarbow R1") {
			offsetCount++
			if spec.Baseline {
				t.Fatal("offsetting a downgrade with a constellation is not the baseline")
			}
		}
		if spec.Additional == 1 && spec.LevelsByCharacter["fischl"] == 2 &&
			(strings.Contains(spec.Label, "skywardharp R1") || strings.Contains(spec.Label, "polarstar R1")) {
			newWeaponCount++
		}
	}
	if baselineCount != 1 || negativeCount == 0 || offsetCount != 1 || newWeaponCount != 2 {
		t.Fatalf("baseline=%d negative=%d offset=%d new=%d", baselineCount, negativeCount, offsetCount, newWeaponCount)
	}
}

func TestConstellationWeaponDefaultsAndRefinementCosts(t *testing.T) {
	metadata := constellationWeaponMetadata()
	ctx := Context{Config: constellationWeaponsConfig, Metadata: metadata, Sources: map[string][]string{
		"favoniuswarbow": {"БП"},
	}}
	options, err := constellationWeaponOptions(ctx, map[string][]string{
		"fischl": {"favoniuswarbow", "skywardharp 1 5", "polarstar"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, option := range options[0] {
		if option.Character != "" {
			got[option.Key+" R"+strconv.Itoa(option.Refine)] = option.Cost
		}
	}
	want := map[string]int{
		"favoniuswarbow R1": -2, "favoniuswarbow R5": 2,
		"skywardharp R1": 1, "skywardharp R5": 5, "polarstar R1": 1,
	}
	if len(got) != len(want) {
		t.Fatalf("unexpected options: %#v", got)
	}
	for key, cost := range want {
		if got[key] != cost {
			t.Errorf("%s cost = %d, want %d", key, got[key], cost)
		}
	}
}

func TestConstellationWeaponValidation(t *testing.T) {
	ctx := Context{Config: constellationWeaponsConfig, Metadata: constellationWeaponMetadata()}
	for _, test := range []struct {
		name    string
		weapons map[string][]string
	}{
		{"character missing from team", map[string][]string{"unknown": {"skywardharp"}}},
		{"incompatible class", map[string][]string{"fischl": {"newblade"}}},
		{"unknown weapon", map[string][]string{"fischl": {"unknown"}}},
		{"invalid refine", map[string][]string{"fischl": {"skywardharp 6"}}},
		{"empty entry", map[string][]string{"fischl": {""}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := constellationWeaponOptions(ctx, test.weapons); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestConstellationWeaponsYAMLAndExistingBaselineKey(t *testing.T) {
	raw := `version: 1
project:
  name: test
  target_character: fischl
scenarios:
  constellations:
    enabled: true
    characters: ["fischl 2 2"]
    weapons:
      fischl: ["skywardharp 1"]
      bennett: ["newblade 1"]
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
	ctx := Context{Config: constellationWeaponsConfig, Project: project, Metadata: constellationWeaponMetadata()}
	withWeapons, err := Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(withWeapons[0].Specs) != 4 {
		t.Fatalf("expected all four weapon combinations, got %d", len(withWeapons[0].Specs))
	}
	ctx.Project.Scenarios.Constellations.Weapons = nil
	withoutWeapons, err := Build(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var baseline domain.RunSpec
	for _, spec := range withWeapons[0].Specs {
		if spec.Baseline {
			baseline = spec
		}
	}
	if baseline.Key == "" || baseline.Key != withoutWeapons[0].Specs[0].Key {
		t.Fatalf("unchanged baseline must retain its resume key: %#v", baseline)
	}
}
