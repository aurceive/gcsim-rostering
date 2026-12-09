package report_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/report"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/resume"
)

func TestWriteRejectsUnplannedResultsBeforeOverwriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.ods")
	if err := os.WriteFile(path, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	plans := []domain.Plan{{Scenario: "weapons", Specs: []domain.RunSpec{{Key: "new"}}}}
	results := map[string]domain.RunResult{"old": {Key: "old", Status: domain.RunCompleted}}
	if err := report.Write(path, plans, results, resume.Checkpoint{}, report.SourceFiles{}); err == nil {
		t.Fatal("unplanned result must not be silently discarded")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "existing" {
		t.Fatalf("original result was damaged: %q, %v", raw, err)
	}
}
