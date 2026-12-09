package ods

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceFailurePreservesExistingDestination(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.ods")
	if err := os.WriteFile(path, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(filepath.Join(dir, "missing.tmp"), path); err == nil {
		t.Fatal("expected rename to fail")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "existing" {
		t.Fatalf("original destination was damaged: %q, %v", raw, err)
	}
}

func TestWriteDoesNotTouchExistingTemporaryFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.ods")
	unrelated := path + ".tmp"
	if err := os.WriteFile(unrelated, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, Workbook{Sheets: []Sheet{{Name: "Results", Rows: [][]string{{"value"}}}}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(unrelated)
	if err != nil || string(raw) != "existing" {
		t.Fatalf("unrelated temporary file was damaged: %q, %v", raw, err)
	}
}
