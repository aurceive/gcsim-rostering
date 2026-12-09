package resume

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/configedit"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/ods"
	"gopkg.in/yaml.v3"
)

const CheckpointVersion = 1

type Checkpoint struct {
	Version         int                `json:"version"`
	ProjectName     string             `json:"project_name"`
	ConfigHash      string             `json:"config_hash"`
	SimHash         string             `json:"sim_hash"`
	EngineName      string             `json:"engine_name"`
	EnginePath      string             `json:"engine_path"`
	Team            []string           `json:"team,omitempty"`
	TargetCharacter string             `json:"target_character,omitempty"`
	UpdatedAt       time.Time          `json:"updated_at"`
	Specs           []domain.RunSpec   `json:"specs"`
	Results         []domain.RunResult `json:"results"`
}

type Selection struct {
	Path       string
	Checkpoint Checkpoint
	Explicit   bool
}

func Select(outputDir, mode, strategy string, maxAge time.Duration, current Checkpoint) (Selection, bool, error) {
	if strategy == "ignore" {
		return Selection{}, false, nil
	}
	mode = strings.TrimSpace(mode)
	if mode == "" || mode == "auto" {
		mode = "auto"
	}
	switch mode {
	case "off":
		return Selection{}, false, nil
	case "all":
		return selectLatest(outputDir, 0, current)
	case "auto":
		return selectLatest(outputDir, maxAge, current)
	default:
		if strings.HasSuffix(strings.ToLower(mode), ".ods") {
			path := filepath.Clean(mode)
			checkpoint, err := Read(path)
			if err == nil && !SameTeam(current, checkpoint) {
				return Selection{}, false, fmt.Errorf("resume file %s has a different team or target character", path)
			}
			return Selection{Path: path, Checkpoint: checkpoint, Explicit: true}, true, err
		}
		return Selection{}, false, fmt.Errorf("unsupported resume mode %q", mode)
	}
}

func selectLatest(outputDir string, maxAge time.Duration, current Checkpoint) (Selection, bool, error) {
	entries, err := os.ReadDir(outputDir)
	if os.IsNotExist(err) {
		return Selection{}, false, nil
	}
	if err != nil {
		return Selection{}, false, err
	}
	type candidate struct {
		path    string
		modTime time.Time
	}
	var candidates []candidate
	now := time.Now()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".ods") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return Selection{}, false, err
		}
		if maxAge > 0 && now.Sub(info.ModTime()) > maxAge {
			continue
		}
		candidates = append(candidates, candidate{path: filepath.Join(outputDir, entry.Name()), modTime: info.ModTime()})
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].modTime.After(candidates[j].modTime)
	})
	for _, candidate := range candidates {
		checkpoint, err := Read(candidate.path)
		if err != nil {
			return Selection{}, false, fmt.Errorf("read resume file %s: %w", candidate.path, err)
		}
		if SameTeam(current, checkpoint) {
			return Selection{Path: candidate.path, Checkpoint: checkpoint}, true, nil
		}
	}
	return Selection{}, false, nil
}

func Read(path string) (Checkpoint, error) {
	workbook, err := ods.Read(path)
	if err != nil {
		return Checkpoint{}, err
	}
	encoded, ok := ods.TechnicalValue(workbook, "checkpoint")
	if !ok {
		return Checkpoint{}, fmt.Errorf("ODS file %s has no roster_lab checkpoint", path)
	}
	var checkpoint Checkpoint
	if err := ods.DecodeJSON(encoded, &checkpoint); err != nil {
		return Checkpoint{}, fmt.Errorf("decode roster_lab checkpoint: %w", err)
	}
	if checkpoint.Version != CheckpointVersion {
		return Checkpoint{}, fmt.Errorf("unsupported checkpoint version %d", checkpoint.Version)
	}
	if len(checkpoint.Team) == 0 {
		var configRaw, simRaw string
		for _, sheet := range workbook.Sheets {
			if sheet.Name == "Technical" && len(sheet.Rows) >= 4 && len(sheet.Rows[2]) >= 2 && len(sheet.Rows[3]) >= 2 {
				configRaw, simRaw = sheet.Rows[2][1], sheet.Rows[3][1]
				break
			}
		}
		if strings.TrimSpace(configRaw) == "" || strings.TrimSpace(simRaw) == "" {
			return Checkpoint{}, fmt.Errorf("read resume team from %s: saved project or sim config is missing", path)
		}
		var config struct {
			Project struct {
				TargetCharacter string `yaml:"target_character"`
			} `yaml:"project"`
		}
		if err := yaml.Unmarshal([]byte(configRaw), &config); err != nil {
			return Checkpoint{}, fmt.Errorf("read resume team from %s: invalid saved project config: %w", path, err)
		}
		checkpoint.Team = configedit.CharacterOrder(simRaw)
		checkpoint.TargetCharacter = config.Project.TargetCharacter
		if len(checkpoint.Team) == 0 {
			return Checkpoint{}, fmt.Errorf("read resume team from %s: saved sim config has no characters", path)
		}
	}
	return checkpoint, nil
}

func SameTeam(current, previous Checkpoint) bool {
	if current.TargetCharacter != previous.TargetCharacter || len(current.Team) == 0 || len(current.Team) != len(previous.Team) {
		return false
	}
	counts := make(map[string]int, len(current.Team))
	for _, character := range current.Team {
		if character == "" {
			return false
		}
		counts[character]++
	}
	for _, character := range previous.Team {
		counts[character]--
	}
	for _, count := range counts {
		if count != 0 {
			return false
		}
	}
	return true
}

func Compatible(current, previous Checkpoint) bool {
	return current.ProjectName == previous.ProjectName &&
		current.ConfigHash == previous.ConfigHash &&
		SameSimulation(current, previous)
}

func SameSimulation(current, previous Checkpoint) bool {
	return current.SimHash != "" && current.EnginePath != "" &&
		current.SimHash == previous.SimHash &&
		current.EngineName == previous.EngineName &&
		current.EnginePath == previous.EnginePath
}

func ConfirmMerge(reader *bufio.Reader, path string) (bool, error) {
	fmt.Printf("Resume file differs from the current project: %s\n", path)
	fmt.Print("Continue and merge it? [Y/n]: ")
	answer, err := reader.ReadString('\n')
	if err != nil {
		return false, err
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "" || answer == "y" || answer == "yes", nil
}

func CompletedByKey(checkpoint Checkpoint) map[string]domain.RunResult {
	result := make(map[string]domain.RunResult, len(checkpoint.Results))
	for _, item := range checkpoint.Results {
		// failed is intentionally equivalent to "not computed" and must be planned again.
		if item.Status == domain.RunCompleted {
			result[item.Key] = item
		}
	}
	return result
}

func ResultsByKey(checkpoint Checkpoint) map[string]domain.RunResult {
	result := make(map[string]domain.RunResult, len(checkpoint.Results))
	for _, item := range checkpoint.Results {
		result[item.Key] = item
	}
	return result
}

func MergePlans(current []domain.Plan, checkpoint Checkpoint) ([]domain.Plan, error) {
	results := make(map[string]bool, len(checkpoint.Results))
	for _, result := range checkpoint.Results {
		if result.Key == "" || results[result.Key] {
			return nil, fmt.Errorf("resume checkpoint contains an empty or duplicate result key %q", result.Key)
		}
		results[result.Key] = true
	}
	merged := make([]domain.Plan, 0, len(current))
	scenarios := make(map[string]int, len(current))
	specs := make(map[string]string)
	for _, plan := range current {
		if _, exists := scenarios[plan.Scenario]; exists {
			return nil, fmt.Errorf("duplicate scenario %q in current plan", plan.Scenario)
		}
		scenarios[plan.Scenario] = len(merged)
		merged = append(merged, domain.Plan{Scenario: plan.Scenario, Specs: append([]domain.RunSpec(nil), plan.Specs...)})
		for _, spec := range plan.Specs {
			if spec.Key == "" || spec.Scenario != plan.Scenario {
				return nil, fmt.Errorf("invalid specification %q in scenario %q", spec.Key, plan.Scenario)
			}
			if _, exists := specs[spec.Key]; exists {
				return nil, fmt.Errorf("duplicate specification key %q", spec.Key)
			}
			specs[spec.Key] = spec.Scenario
		}
	}
	for _, spec := range checkpoint.Specs {
		if !results[spec.Key] {
			continue
		}
		if spec.Scenario == "" {
			return nil, fmt.Errorf("resume specification %q has no scenario", spec.Key)
		}
		if scenario, exists := specs[spec.Key]; exists {
			if scenario != spec.Scenario {
				return nil, fmt.Errorf("resume specification %q has conflicting scenarios", spec.Key)
			}
			continue
		}
		index, exists := scenarios[spec.Scenario]
		if !exists {
			index = len(merged)
			scenarios[spec.Scenario] = index
			merged = append(merged, domain.Plan{Scenario: spec.Scenario})
		}
		merged[index].Specs = append(merged[index].Specs, spec)
		specs[spec.Key] = spec.Scenario
	}
	for key := range results {
		if _, exists := specs[key]; !exists {
			return nil, fmt.Errorf("resume result %q has no specification", key)
		}
	}
	return merged, nil
}

func BetterResult(candidate, previous domain.RunResult, target domain.Target) bool {
	if previous.Status != domain.RunCompleted {
		return candidate.Status == domain.RunCompleted
	}
	if candidate.Status != domain.RunCompleted {
		return false
	}
	if target == domain.TargetCharDPS {
		return candidate.CharDPS > previous.CharDPS
	}
	return candidate.TeamDPS > previous.TeamDPS
}
