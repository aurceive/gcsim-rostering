package app

import (
	"path/filepath"
	"testing"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/ods"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/report"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/resume"
)

func TestSubsetResumePreservesResultsAcrossSaves(t *testing.T) {
	weapon := func(key string) domain.RunSpec {
		return domain.RunSpec{Key: key, Scenario: "weapons", VariantName: "kqms", BaselineGroup: "kqms", DisplayName: key, WeaponRefine: 1, Target: domain.TargetTeamDPS}
	}
	oldPlans := []domain.Plan{
		{Scenario: "weapons", Specs: []domain.RunSpec{weapon("old"), weapon("shared"), weapon("failed")}},
		{Scenario: "growth", Specs: []domain.RunSpec{{Key: "growth", Scenario: "growth", Label: "growth"}}},
	}
	oldResults := map[string]domain.RunResult{
		"old":    {Key: "old", Scenario: "weapons", Status: domain.RunCompleted, TeamDPS: 100},
		"shared": {Key: "shared", Scenario: "weapons", Status: domain.RunCompleted, TeamDPS: 120},
		"failed": {Key: "failed", Scenario: "weapons", Status: domain.RunFailed, Error: "failure"},
		"growth": {Key: "growth", Scenario: "growth", Status: domain.RunCompleted, TeamDPS: 90},
	}
	checkpoint := resume.Checkpoint{Team: []string{"fischl"}, TargetCharacter: "fischl"}
	sources := report.SourceFiles{ConfigName: "roster_lab.yaml", Config: "project: {}", SimName: "sim_config.dart", SimConfig: "fischl char lvl=90/90 cons=0;"}
	path := filepath.Join(t.TempDir(), "results.ods")
	if err := report.Write(path, oldPlans, oldResults, checkpoint, sources); err != nil {
		t.Fatal(err)
	}
	previous, err := resume.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	current := []domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{weapon("new"), weapon("shared")}}}
	reportPlans, err := resume.MergePlans(current, previous)
	if err != nil {
		t.Fatal(err)
	}
	results := resume.ResultsByKey(previous)
	if err := report.Write(path, reportPlans, results, checkpoint, sources); err != nil {
		t.Fatal(err)
	}
	initial, err := resume.Read(path)
	if err != nil || len(initial.Results) != 4 {
		t.Fatalf("initial checkpoint lost previous results: %#v, %v", initial.Results, err)
	}
	results["new"] = domain.RunResult{Key: "new", Scenario: "weapons", Status: domain.RunCompleted, TeamDPS: 150}
	results["shared"] = domain.RunResult{Key: "shared", Scenario: "weapons", Status: domain.RunCompleted, TeamDPS: 130}
	if err := report.Write(path, reportPlans, results, checkpoint, sources); err != nil {
		t.Fatal(err)
	}
	updated, err := resume.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	got := resume.ResultsByKey(updated)
	if len(got) != 5 || got["old"].TeamDPS != 100 || got["new"].TeamDPS != 150 ||
		got["shared"].TeamDPS != 130 || got["failed"].Status != domain.RunFailed || got["growth"].TeamDPS != 90 {
		t.Fatalf("merged checkpoint lost or changed results: %#v", got)
	}
	book, err := ods.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, sheet := range book.Sheets {
		if sheet.Name == "Growth" {
			found["growth"] = true
		}
		if sheet.Name == "Weapons" {
			for _, row := range sheet.Rows {
				if len(row) > 0 {
					found[row[0]] = true
				}
			}
		}
	}
	for _, key := range []string{"old", "new", "shared", "failed", "growth"} {
		if !found[key] {
			t.Errorf("%s missing from output sheets", key)
		}
	}
	next, err := resume.MergePlans([]domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{weapon("new")}}}, updated)
	if err != nil {
		t.Fatal(err)
	}
	if err := report.Write(path, next, got, checkpoint, sources); err != nil {
		t.Fatal(err)
	}
	last, err := resume.Read(path)
	if err != nil || len(last.Results) != 5 {
		t.Fatalf("second subset resume lost results: %d, %v", len(last.Results), err)
	}
}
