package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("$x=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCollectFilesKeepsArgumentOrderAndSortsDirectories(t *testing.T) {
	dir := t.TempDir()
	touch(t, filepath.Join(dir, "set", "002_b.impex"))
	touch(t, filepath.Join(dir, "set", "001_a.impex"))
	touch(t, filepath.Join(dir, "set", "notes.txt"))
	touch(t, filepath.Join(dir, "set", "nested", "003_c.impex"))
	touch(t, filepath.Join(dir, "first.impex"))

	files, err := collectFiles([]string{filepath.Join(dir, "first.impex"),
		filepath.Join(dir, "set")}, false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range files {
		names = append(names, filepath.Base(file))
	}
	if got := strings.Join(names, ","); got != "first.impex,001_a.impex,002_b.impex" {
		t.Fatalf("order = %s", got)
	}

	files, err = collectFiles([]string{filepath.Join(dir, "set")}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("recursive found %d files, want 3", len(files))
	}
}

func TestCollectFilesGlobAndDuplicates(t *testing.T) {
	dir := t.TempDir()
	touch(t, filepath.Join(dir, "b.impex"))
	touch(t, filepath.Join(dir, "a.impex"))

	files, err := collectFiles([]string{filepath.Join(dir, "b.impex"),
		filepath.Join(dir, "*.impex")}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("got %v, want b.impex then a.impex once each", files)
	}
	if filepath.Base(files[0]) != "b.impex" {
		t.Fatalf("explicit file should keep its first position: %v", files)
	}
}

func TestCollectFilesErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := collectFiles([]string{filepath.Join(dir, "*.impex")}, false); err == nil {
		t.Fatal("an empty glob must be an error")
	}
	if _, err := collectFiles([]string{filepath.Join(dir, "missing.impex")}, false); err == nil {
		t.Fatal("a missing file must be an error")
	}
	if _, err := collectFiles([]string{dir}, false); err == nil {
		t.Fatal("a directory without impex files must be an error")
	}
}

func TestBatchErrorCountsFailures(t *testing.T) {
	ok := []fileResult{{Status: statusOK}}
	if batchError(ok) != nil {
		t.Fatal("no failures should mean no error")
	}
	failed := []fileResult{{Status: statusOK}, {Status: statusFailed}, {Status: statusSkipped}}
	err := batchError(failed)
	if err == nil {
		t.Fatal("want an error")
	}
	if err.Error() != "1 of 3 file(s) failed, 1 skipped" {
		t.Fatalf("error = %q", err)
	}
}
