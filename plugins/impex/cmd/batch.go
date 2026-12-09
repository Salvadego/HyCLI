package cmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// fileCountMax bounds how many files one batch may hold, so a mistyped glob or
// directory cannot queue an unbounded import.
const fileCountMax = 1000

// fileSizeMax bounds a single impex or zip file read into memory.
const fileSizeMax = 512 << 20

var zipHeader = []byte{0x50, 0x4B, 0x03, 0x04}

func isZipFile(data []byte) bool {
	return bytes.HasPrefix(data, zipHeader)
}

// isImpexCandidate reports whether a file found inside a directory belongs in a batch.
func isImpexCandidate(name string) bool {
	extension := strings.ToLower(filepath.Ext(name))
	return extension == ".impex" || extension == ".csv" || extension == ".zip"
}

// collectFiles expands files, directories and glob patterns into an ordered list.
// Each argument keeps its position; files inside a directory or a glob are sorted
// by name, which is how ordered impex sets (001_*.impex, 002_*.impex) are named.
// A file named twice is imported once, at its first position.
func collectFiles(paths []string, recursive bool) ([]string, error) {
	files := make([]string, 0, len(paths))
	seen := map[string]bool{}

	add := func(path string) error {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if seen[absolute] {
			return nil
		}
		if len(files) >= fileCountMax {
			return fmt.Errorf("more than %d files in one batch", fileCountMax)
		}
		seen[absolute] = true
		files = append(files, path)
		return nil
	}

	for _, path := range paths {
		expanded, err := expandPath(path, recursive)
		if err != nil {
			return nil, err
		}
		for _, file := range expanded {
			if err := add(file); err != nil {
				return nil, err
			}
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no impex files found in %s", strings.Join(paths, ", "))
	}
	return files, nil
}

func expandPath(path string, recursive bool) ([]string, error) {
	if strings.ContainsAny(path, "*?[") {
		matches, err := filepath.Glob(path)
		if err != nil {
			return nil, fmt.Errorf("bad pattern %q: %w", path, err)
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("pattern %q matches no files", path)
		}
		sort.Strings(matches)
		return matches, nil
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	return listDirectory(path, recursive)
}

func listDirectory(directory string, recursive bool) ([]string, error) {
	var files []string
	err := filepath.WalkDir(directory, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != directory && !recursive {
				return filepath.SkipDir
			}
			return nil
		}
		if isImpexCandidate(entry.Name()) {
			files = append(files, path)
		}
		if len(files) > fileCountMax {
			return fmt.Errorf("more than %d files under %s", fileCountMax, directory)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func readImpexFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > fileSizeMax {
		return nil, fmt.Errorf("%s is %d bytes, more than %d", path, info.Size(), fileSizeMax)
	}
	return os.ReadFile(path)
}
