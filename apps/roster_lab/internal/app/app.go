package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/genshinsim/gcsim/apps/roster_lab/internal/configedit"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/domain"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/engine"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/planner"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/project"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/report"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/resume"
	"github.com/genshinsim/gcsim/apps/roster_lab/internal/sim"
	"gopkg.in/yaml.v3"
)

type Options struct {
	UseExamples bool
	Resume      string
	ConfigTable string
	CopyConfigs bool
}

func Run(opts Options) int {
	root, err := FindRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := run(root, opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func run(root string, opts Options) error {
	started := time.Now()
	loaded, err := project.Load(root, root, opts.UseExamples, opts.ConfigTable)
	if err != nil {
		return err
	}
	if opts.CopyConfigs {
		if strings.TrimSpace(opts.ConfigTable) == "" {
			return fmt.Errorf("-copyConfigs requires -configTable")
		}
		dir := filepath.Join(root, "input", "roster_lab")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		for name, raw := range map[string][]byte{
			"roster_lab.yaml": loaded.ConfigRaw,
			"sim_config.dart": loaded.SimRaw,
		} {
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, raw, 0o644); err != nil {
				return err
			}
			fmt.Println("Copied", name, "to", path)
		}
		return nil
	}
	var runElapsed time.Duration
	defer func() {
		total := time.Since(started)
		fmt.Printf("Timing: total=%s, app=%s, runs=%s\n",
			total.Round(time.Second), (total - runElapsed).Round(time.Second), runElapsed.Round(time.Second))
		fmt.Println("Finished at", time.Now().Format(time.RFC3339))
	}()
	engineRoot, err := engine.ResolveRoot(root, loaded.Config.Engine, loaded.Config.EnginePath)
	if err != nil {
		return err
	}
	metadata, err := engine.LoadMetadata(engineRoot)
	if err != nil {
		return err
	}
	sources, err := loadWeaponSources(root)
	if err != nil {
		return err
	}
	weaponClass := ""
	if loaded.Config.Scenarios.Weapons.Enabled {
		weaponClass, err = resolveWeaponClass(string(loaded.SimRaw), loaded.Config.Project.TargetCharacter, metadata, os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
	}
	plans, err := planner.Build(planner.Context{
		Config: string(loaded.SimRaw), Project: loaded.Config,
		Metadata: metadata, Sources: sources, WeaponClassOverride: weaponClass,
	})
	if err != nil {
		return err
	}
	if len(plans) == 0 {
		return fmt.Errorf("no scenarios are enabled")
	}
	if loaded.Config.Scenarios.Weapons.Enabled {
		ready, err := ensureWeaponSources(root, plans, metadata, sources)
		if err != nil {
			return err
		}
		if !ready {
			return fmt.Errorf("weapon sources are incomplete; fill the generated entries and rerun")
		}
	}
	charIndex := -1
	if loaded.Config.Project.TargetCharacter != "" {
		charIndex, err = configedit.FindCharacter(string(loaded.SimRaw), loaded.Config.Project.TargetCharacter)
		if err != nil {
			return err
		}
	}

	outputDir := loaded.Config.Output.Directory
	if !filepath.IsAbs(outputDir) {
		outputDir = filepath.Join(root, filepath.FromSlash(outputDir))
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	checkpoint := resume.Checkpoint{
		ProjectName: loaded.Config.Project.Name,
		ConfigHash:  loaded.ConfigHash, SimHash: loaded.SimHash,
		EngineName: loaded.Config.Engine, EnginePath: engineRoot,
		Team:            configedit.CharacterOrder(string(loaded.SimRaw)),
		TargetCharacter: loaded.Config.Project.TargetCharacter,
	}
	mode := strings.TrimSpace(opts.Resume)
	if mode == "" {
		mode = loaded.Config.Resume.Mode
		if loaded.Config.Resume.Path != "" {
			mode = loaded.Config.Resume.Path
		}
	}
	if strings.HasSuffix(strings.ToLower(mode), ".ods") && !filepath.IsAbs(mode) {
		mode = filepath.Join(root, filepath.FromSlash(mode))
	}
	selection, found, err := resume.Select(outputDir, mode, loaded.Config.Resume.Strategy, time.Duration(loaded.Config.Resume.MaxAgeHours)*time.Hour, checkpoint)
	if err != nil {
		return err
	}
	outputPath := report.DefaultPath(outputDir, sanitize(loaded.Config.Project.TargetCharacter), sanitize(loaded.Config.Project.Name))
	if loaded.Config.Output.Path != "" {
		outputPath = loaded.Config.Output.Path
		if !filepath.IsAbs(outputPath) {
			outputPath = filepath.Join(root, filepath.FromSlash(outputPath))
		}
	}
	results := make(map[string]domain.RunResult)
	reportPlans := plans
	resumed := false
	if found {
		useResume := resume.Compatible(checkpoint, selection.Checkpoint)
		if !useResume && selection.Explicit {
			fmt.Printf("Explicit resume file will be merged despite project metadata differences: %s\n", selection.Path)
			useResume = true
		} else if !useResume {
			useResume, err = resume.ConfirmMerge(bufio.NewReader(os.Stdin), selection.Path)
			if err != nil {
				return err
			}
		}
		if useResume {
			reportPlans, err = resume.MergePlans(plans, selection.Checkpoint)
			if err != nil {
				return err
			}
			resumed = true
			if loaded.Config.Output.Path == "" {
				outputPath = selection.Path
			}
			results = resume.ResultsByKey(selection.Checkpoint)
			fmt.Println("Resuming from", outputPath)
		}
	}
	if !resumed || !strings.EqualFold(filepath.Clean(outputPath), filepath.Clean(selection.Path)) {
		if loaded.Config.Output.Path == "" {
			outputPath, err = unusedOutputPath(outputPath)
			if err != nil {
				return err
			}
		} else if _, err := os.Stat(outputPath); err == nil {
			return fmt.Errorf("output file %s already exists and is not the selected resume file", outputPath)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("check output file %s: %w", outputPath, err)
		}
	}

	workDir := filepath.Join(root, "work", "roster_lab")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return err
	}
	runner := sim.Runner{EngineRoot: engineRoot, WorkDir: workDir}
	sourceFiles := report.SourceFiles{
		ConfigName: filepath.Base(loaded.ConfigPath), Config: string(loaded.ConfigRaw),
		SimName: filepath.Base(loaded.SimPath), SimConfig: string(loaded.SimRaw),
	}
	save := func() error {
		return report.Write(outputPath, reportPlans, results, checkpoint, sourceFiles)
	}
	if err := save(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	logSkippedRuns(os.Stdout, plans, results, loaded.Config.Resume.Strategy)
	total := logPlan(os.Stdout, plans, results, loaded.Config.Resume.Strategy)
	progress := runProgress{total: total}
	if total == 0 {
		fmt.Println(progress.line())
	}
	for _, plan := range plans {
		progress.beginScenario()
		for _, spec := range plan.Specs {
			previous, hasPrevious := results[spec.Key]
			if shouldSkip(spec, results, loaded.Config.Resume.Strategy) {
				continue
			}
			if ctx.Err() != nil {
				fmt.Fprintln(os.Stderr, "Interrupted; completed and failed runs were saved.")
				return save()
			}
			fmt.Printf("Running %d/%d [%s]: %s\n", progress.attempted+1, total, plan.Scenario, spec.Label)
			runStart := time.Now()
			result := runner.Run(ctx, string(loaded.SimRaw), spec, charIndex)
			runElapsed += time.Since(runStart)
			succeeded := result.Status == domain.RunCompleted
			if !succeeded {
				fmt.Fprintln(os.Stderr, "FAILED:", result.Error)
			}
			if hasPrevious && loaded.Config.Resume.Strategy == "better" && !resume.BetterResult(result, previous, spec.Target) {
				result = previous
			}
			results[spec.Key] = result
			if err := save(); err != nil {
				return err
			}
			progress.record(time.Since(runStart), succeeded)
			fmt.Println(progress.line())
		}
	}
	fmt.Println("Exported results to", outputPath)
	return nil
}

func unusedOutputPath(path string) (string, error) {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for index := 1; ; index++ {
		candidate := path
		if index > 1 {
			candidate = fmt.Sprintf("%s_%d%s", base, index, ext)
		}
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		} else if err != nil {
			return "", fmt.Errorf("check output file %s: %w", candidate, err)
		}
	}
}

func shouldSkip(spec domain.RunSpec, results map[string]domain.RunResult, strategy string) bool {
	result, ok := results[spec.Key]
	return strategy == "skip" && ok && result.Status == domain.RunCompleted
}

func logSkippedRuns(output io.Writer, plans []domain.Plan, results map[string]domain.RunResult, strategy string) int {
	if strategy != "skip" {
		return 0
	}
	count := 0
	for _, plan := range plans {
		for _, spec := range plan.Specs {
			if shouldSkip(spec, results, strategy) {
				count++
			}
		}
	}
	if count > 0 {
		fmt.Fprintf(output, "Skipped %d completed runs.\n", count)
	}
	return count
}

func logPlan(output io.Writer, plans []domain.Plan, results map[string]domain.RunResult, strategy string) int {
	total, skipped := 0, 0
	for _, plan := range plans {
		scenarioSkipped := 0
		for _, spec := range plan.Specs {
			if shouldSkip(spec, results, strategy) {
				scenarioSkipped++
			}
		}
		total += len(plan.Specs)
		skipped += scenarioSkipped
		fmt.Fprintf(output, "Plan [%s]: %d runs, %d skipped, %d to run\n",
			plan.Scenario, len(plan.Specs), scenarioSkipped, len(plan.Specs)-scenarioSkipped)
	}
	fmt.Fprintf(output, "Plan total: %d runs, %d skipped, %d to run\n", total, skipped, total-skipped)
	return total - skipped
}

type runProgress struct {
	total     int
	attempted int
	recent    []time.Duration
}

func (p *runProgress) beginScenario() {
	p.recent = p.recent[:0]
}

func (p *runProgress) record(duration time.Duration, succeeded bool) {
	p.attempted++
	if !succeeded {
		return
	}
	if len(p.recent) == 5 {
		p.recent = p.recent[1:]
	}
	p.recent = append(p.recent, duration)
}

func (p runProgress) line() string {
	percentage := 100.0
	if p.total > 0 {
		percentage = float64(p.attempted) / float64(p.total) * 100
	}
	eta := "unknown"
	if p.attempted == p.total {
		eta = "0s"
	} else if len(p.recent) > 0 {
		var sum time.Duration
		for _, duration := range p.recent {
			sum += duration
		}
		remaining := time.Duration(float64(sum) / float64(len(p.recent)) * float64(p.total-p.attempted))
		eta = remaining.Round(time.Second).String()
	}
	return fmt.Sprintf("Progress: %d/%d (%.1f%%), ETA %s", p.attempted, p.total, percentage, eta)
}

func loadWeaponSources(root string) (map[string][]string, error) {
	path := filepath.Join(root, "data", "weapon_sources_ru.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string][]string{}, nil
		}
		return nil, err
	}
	var result map[string][]string
	if err := yaml.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return result, nil
}

func resolveWeaponClass(simConfig, char string, metadata engine.Metadata, input io.Reader, output io.Writer) (string, error) {
	character, ok := metadata.Characters[char]
	if !ok {
		return "", fmt.Errorf("character %q missing from engine metadata", char)
	}
	equipped, err := configedit.ParseEquippedWeapon(simConfig, char)
	if err != nil {
		return "", err
	}
	key := metadata.Aliases[strings.ToLower(equipped)]
	if key == "" {
		key = equipped
	}
	weapon, ok := metadata.Weapons[key]
	if !ok {
		return "", fmt.Errorf("equipped weapon %q is not registered", equipped)
	}
	if weapon.WeaponClass == character.WeaponClass {
		return character.WeaponClass, nil
	}
	reader := bufio.NewReader(input)
	fmt.Fprintf(output, "Weapon class mismatch for %s: character=%s, equipped weapon=%s.\n1) Use character class [default]\n2) Use equipped weapon class\nChoice [1]: ",
		char, character.WeaponClass, weapon.WeaponClass)
	answer, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	switch strings.TrimSpace(answer) {
	case "", "1":
		return character.WeaponClass, nil
	case "2":
		return weapon.WeaponClass, nil
	default:
		return "", fmt.Errorf("invalid weapon class choice %q", strings.TrimSpace(answer))
	}
}

func ensureWeaponSources(root string, plans []domain.Plan, metadata engine.Metadata, sources map[string][]string) (bool, error) {
	path := filepath.Join(root, "data", "weapon_sources_ru.yaml")
	selected := make(map[string]bool)
	for _, plan := range plans {
		if plan.Scenario != "weapons" {
			continue
		}
		for _, spec := range plan.Specs {
			for _, mutation := range spec.Mutations {
				if mutation.Type == domain.MutationWeapon && len(mutation.Values) == 2 {
					selected[mutation.Values[0]] = true
				}
			}
		}
	}
	var stubs []string
	for key := range selected {
		weapon, ok := metadata.Weapons[key]
		if !ok {
			return false, fmt.Errorf("selected weapon %q is missing from engine metadata", key)
		}
		if weapon.Rarity != 4 {
			continue
		}
		if _, ok := sources[key]; !ok {
			stubs = append(stubs, fmt.Sprintf("# %s\n%s: []\n", metadata.WeaponNames[key], key))
		}
	}
	sort.Strings(stubs)
	if len(stubs) > 0 {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return false, err
		}
		_, err = file.WriteString("\n" + strings.Join(stubs, "\n"))
		closeErr := file.Close()
		if err != nil {
			return false, err
		}
		if closeErr != nil {
			return false, closeErr
		}
		fmt.Printf("weapon_sources_ru.yaml: added %d missing 4-star weapon stubs\n", len(stubs))
		return false, nil
	}
	empty := 0
	for key := range selected {
		if metadata.Weapons[key].Rarity == 4 && len(sources[key]) == 0 {
			empty++
		}
	}
	if empty > 0 {
		fmt.Printf("weapon_sources_ru.yaml: %d selected 4-star weapons still have empty source lists\n", empty)
		return false, nil
	}
	return true, nil
}

func sanitize(value string) string {
	value = strings.TrimSpace(value)
	replacer := strings.NewReplacer("<", "_", ">", "_", ":", "_", "\"", "_", "/", "_", "\\", "_", "|", "_", "?", "_", "*", "_", " ", "_")
	value = replacer.Replace(value)
	for strings.Contains(value, "__") {
		value = strings.ReplaceAll(value, "__", "_")
	}
	return value
}
