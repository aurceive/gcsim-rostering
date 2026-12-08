package domain

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestWeaponSelectionRejectsUnknownMappingKeys(t *testing.T) {
	raw := "version: 1\nscenarios:\n  weapons:\n    items:\n      apend: true\n      items: [example]\n"
	var cfg ProjectConfig
	decoder := yaml.NewDecoder(strings.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err == nil || !strings.Contains(err.Error(), "apend") {
		t.Fatalf("expected unknown key error, got %v", err)
	}
}

func TestEmptyProjectNameIsValid(t *testing.T) {
	cfg := ProjectConfig{Version: FormatVersion}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("empty project name should be valid: %v", err)
	}
}
