package resume

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
)

func TestConfirmMergeDefaultsToYes(t *testing.T) {
	confirmed, err := ConfirmMerge(bufio.NewReader(strings.NewReader("\n")), "result.ods")
	if err != nil {
		t.Fatal(err)
	}
	if !confirmed {
		t.Fatal("empty input should accept merge")
	}
	confirmed, err = ConfirmMerge(bufio.NewReader(strings.NewReader("n\n")), "result.ods")
	if err != nil {
		t.Fatal(err)
	}
	if confirmed {
		t.Fatal("explicit n should reject merge")
	}
}

func TestPartialMainStatResultsResumeIndividually(t *testing.T) {
	checkpoint := Checkpoint{Results: []domain.RunResult{
		{Key: "weapon-r1-kqms-atk-cr", Status: domain.RunCompleted},
		{Key: "weapon-r1-kqms-atk-cd", Status: domain.RunFailed},
	}}

	results := ResultsByKey(checkpoint)
	completed := CompletedByKey(checkpoint)

	if len(results) != 2 {
		t.Fatalf("expected all checkpoint rows for reporting, got %d", len(results))
	}

	if len(completed) != 1 {
		t.Fatalf("expected only the completed main-stat row to be skipped, got %d", len(completed))
	}
	if _, ok := completed["weapon-r1-kqms-atk-cr"]; !ok {
		t.Fatal("completed main-stat row is missing")
	}
	if _, ok := completed["weapon-r1-kqms-atk-cd"]; ok {
		t.Fatal("failed main-stat row must be planned again")
	}
}

func TestBetterResultUsesScenarioTarget(t *testing.T) {
	previous := domain.RunResult{Status: domain.RunCompleted, TeamDPS: 100, CharDPS: 200}
	teamBetter := domain.RunResult{Status: domain.RunCompleted, TeamDPS: 110, CharDPS: 150}
	charWorse := domain.RunResult{Status: domain.RunCompleted, TeamDPS: 120, CharDPS: 190}
	if !BetterResult(teamBetter, previous, domain.TargetTeamDPS) {
		t.Fatal("team target should accept higher Team DPS")
	}
	if BetterResult(charWorse, previous, domain.TargetCharDPS) {
		t.Fatal("char target should retain higher previous Char DPS")
	}
}

func TestSameSimulationRejectsDifferentOrMissingIdentity(t *testing.T) {
	base := Checkpoint{SimHash: "sim", EngineName: "gcsim", EnginePath: "engine"}
	for _, test := range []struct {
		name  string
		other Checkpoint
		want  bool
	}{
		{"same simulation", base, true},
		{"different config", Checkpoint{SimHash: "other", EngineName: "gcsim", EnginePath: "engine"}, false},
		{"different engine", Checkpoint{SimHash: "sim", EngineName: "other", EnginePath: "engine"}, false},
		{"different engine path", Checkpoint{SimHash: "sim", EngineName: "gcsim", EnginePath: "other"}, false},
		{"missing identity", Checkpoint{}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := SameSimulation(base, test.other); got != test.want {
				t.Fatalf("SameSimulation = %v, want %v", got, test.want)
			}
		})
	}
}

func TestIgnoreStrategyDoesNotReadInvalidCheckpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid.ods")
	if err := os.WriteFile(path, []byte("not an ODS"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Select(dir, "auto", "skip", time.Hour); err == nil {
		t.Fatal("expected invalid checkpoint to fail with skip strategy")
	}
	if _, found, err := Select(dir, "auto", "ignore", time.Hour); err != nil || found {
		t.Fatalf("ignore should not read checkpoint: found=%v err=%v", found, err)
	}
}
