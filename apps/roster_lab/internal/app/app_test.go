package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
)

func TestLogSkippedRunsSummarizesOnlyCompletedPlannedRuns(t *testing.T) {
	plans := []domain.Plan{
		{Specs: []domain.RunSpec{{Key: "a"}, {Key: "b"}, {Key: "failed"}, {Key: "pending"}}},
		{Specs: []domain.RunSpec{{Key: "c"}}},
	}

	results := map[string]domain.RunResult{
		"a": {Status: domain.RunCompleted}, "b": {Status: domain.RunCompleted},
		"c": {Status: domain.RunCompleted}, "failed": {Status: domain.RunFailed},
		"old": {Status: domain.RunCompleted},
	}
	var output bytes.Buffer
	if got := logSkippedRuns(&output, plans, results, "skip"); got != 3 {
		t.Fatalf("skipped %d runs, want 3", got)
	}
	if got := output.String(); got != "Skipped 3 completed runs.\n" || strings.Count(got, "\n") != 1 {
		t.Fatalf("unexpected summary: %q", got)
	}
	output.Reset()
	if got := logSkippedRuns(&output, plans, results, "replace"); got != 0 || output.Len() != 0 {
		t.Fatalf("replace must not skip: count=%d output=%q", got, output.String())
	}
}

func TestLogPlanCountsPendingPerScenario(t *testing.T) {
	plans := []domain.Plan{
		{Scenario: "weapons", Specs: []domain.RunSpec{{Key: "a"}, {Key: "failed"}, {Key: "new"}}},
		{Scenario: "growth", Specs: []domain.RunSpec{{Key: "b"}}},
	}
	results := map[string]domain.RunResult{
		"a": {Status: domain.RunCompleted}, "b": {Status: domain.RunCompleted}, "failed": {Status: domain.RunFailed},
	}
	var output bytes.Buffer
	if got := logPlan(&output, plans, results, "skip"); got != 2 {
		t.Fatalf("pending runs = %d, want 2", got)
	}
	want := "Plan [weapons]: 3 runs, 1 skipped, 2 to run\n" +
		"Plan [growth]: 1 runs, 1 skipped, 0 to run\n" +
		"Plan total: 4 runs, 2 skipped, 2 to run\n"
	if output.String() != want {
		t.Fatalf("unexpected plan: %q", output.String())
	}
	output.Reset()
	if got := logPlan(&output, plans, results, "replace"); got != 4 {
		t.Fatalf("replace must plan all 4 runs, got %d", got)
	}
}

func TestRunProgressUsesLastFiveRunsAndResetsPerScenario(t *testing.T) {
	progress := runProgress{total: 10}
	if got := progress.line(); got != "Progress: 0/10 (0.0%), ETA unknown" {
		t.Fatalf("unexpected initial progress: %s", got)
	}
	for seconds := 1; seconds <= 6; seconds++ {
		progress.record(time.Duration(seconds)*time.Second, true)
	}
	if got := progress.line(); got != "Progress: 6/10 (60.0%), ETA 16s" {
		t.Fatalf("ETA must use runs 2..6: %s", got)
	}
	progress.beginScenario()
	if got := progress.line(); got != "Progress: 6/10 (60.0%), ETA unknown" {
		t.Fatalf("new scenario must reset ETA: %s", got)
	}
	progress.record(20*time.Second, true)
	if got := progress.line(); got != "Progress: 7/10 (70.0%), ETA 1m0s" {
		t.Fatalf("ETA must use only the new scenario: %s", got)
	}
	for range 3 {
		progress.record(time.Second, true)
	}
	if got := progress.line(); got != "Progress: 10/10 (100.0%), ETA 0s" {
		t.Fatalf("unexpected final progress: %s", got)
	}
	if got := (runProgress{}).line(); got != "Progress: 0/0 (100.0%), ETA 0s" {
		t.Fatalf("unexpected all-skipped progress: %s", got)
	}
}

func TestUnusedOutputPathPreservesExistingFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.ods")
	for _, name := range []string{"result.ods", "result_2.ods"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("existing"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := unusedOutputPath(path)
	if err != nil || got != filepath.Join(dir, "result_3.ods") {
		t.Fatalf("unexpected unused output: %q, %v", got, err)
	}
}

func TestRunProgressIgnoresFailedAttemptsForETA(t *testing.T) {
	progress := runProgress{total: 12}
	progress.record(100*time.Second, false)
	if got := progress.line(); got != "Progress: 1/12 (8.3%), ETA unknown" {
		t.Fatalf("failure must not provide an ETA: %s", got)
	}
	for seconds := 1; seconds <= 6; seconds++ {
		progress.record(time.Duration(seconds)*time.Second, true)
	}
	progress.record(200*time.Second, false)
	if got := progress.line(); got != "Progress: 8/12 (66.7%), ETA 16s" {
		t.Fatalf("ETA must use the last five successes, not failures: %s", got)
	}
	progress.beginScenario()
	progress.record(300*time.Second, false)
	if got := progress.line(); got != "Progress: 9/12 (75.0%), ETA unknown" {
		t.Fatalf("failed first attempt must not provide an ETA in a new scenario: %s", got)
	}
	progress.record(10*time.Second, true)
	if got := progress.line(); got != "Progress: 10/12 (83.3%), ETA 20s" {
		t.Fatalf("ETA must use successful attempts from the new scenario: %s", got)
	}
}
