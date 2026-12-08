package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadCharactersIncludesConfigShortcuts(t *testing.T) {
	root := t.TempDir()
	writeFixture := func(name, content string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture(filepath.Join("internal", "characters", "anastasya", "config.yml"), "name: anastasya\nshortcuts:\n  - tsaritsa\n")
	writeFixture(filepath.Join("ui", "packages", "ui", "src", "data", "character.dm.json"), `{"data":{"anastasya":{"key":"anastasya","weapon_class":"WEAPON_BOW"}}}`)

	characters, err := loadCharacters(root)
	if err != nil {
		t.Fatal(err)
	}
	want := Character{Key: "anastasya", WeaponClass: "WEAPON_BOW"}
	if got := characters["tsaritsa"]; got != want {
		t.Fatalf("characters[tsaritsa] = %+v, want %+v", got, want)
	}
}
