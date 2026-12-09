package resume

import (
	"strings"
	"testing"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
)

func TestMergePlansPreservesSavedResultsOutsideCurrentPlan(t *testing.T) {
	current := []domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{
		{Key: "new", Scenario: "weapons"}, {Key: "same", Scenario: "weapons"},
	}}}
	checkpoint := Checkpoint{
		Specs: []domain.RunSpec{
			{Key: "old", Scenario: "weapons"}, {Key: "same", Scenario: "weapons"},
			{Key: "failed", Scenario: "weapons"}, {Key: "pending", Scenario: "weapons"},
			{Key: "growth", Scenario: "growth"},
		},
		Results: []domain.RunResult{
			{Key: "old", Status: domain.RunCompleted}, {Key: "same", Status: domain.RunCompleted},
			{Key: "failed", Status: domain.RunFailed}, {Key: "growth", Status: domain.RunCompleted},
		},
	}
	merged, err := MergePlans(current, checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged) != 2 || merged[1].Scenario != "growth" {
		t.Fatalf("previous scenario missing: %#v", merged)
	}
	keys := map[string]int{}
	for _, plan := range merged {
		for _, spec := range plan.Specs {
			keys[spec.Key]++
		}
	}
	for _, key := range []string{"new", "same", "old", "failed", "growth"} {
		if keys[key] != 1 {
			t.Errorf("key %q appears %d times", key, keys[key])
		}
	}
	if keys["pending"] != 0 || len(current[0].Specs) != 2 {
		t.Fatal("old pending work or current execution plan was modified")
	}
}

func TestMergePlansRejectsResultsWithoutSpecifications(t *testing.T) {
	_, err := MergePlans(nil, Checkpoint{Results: []domain.RunResult{{Key: "orphan"}}})
	if err == nil || !strings.Contains(err.Error(), "orphan") {
		t.Fatalf("expected orphan result error, got %v", err)
	}
}
