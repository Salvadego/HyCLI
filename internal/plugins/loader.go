package plugins

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
)

var pluginDirs = []string{
	filepath.Join(os.Getenv("HOME"), ".local", "share", "hycli", "plugins"),
}

func makePluginCmd(path string) *cobra.Command {
	name := filepath.Base(path)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	name = strings.TrimPrefix(name, "hycli-")

	cmd := &cobra.Command{
		Use:   name,
		Short: "External plugin: " + name,

		DisableFlagParsing: true,
		RunE: func(c *cobra.Command, args []string) error {

			execCmd := exec.Command(path, args...)
			execCmd.Stdin = os.Stdin
			execCmd.Stdout = os.Stdout
			execCmd.Stderr = os.Stderr

			err := execCmd.Run()
			// The plugin has already reported its own error on stderr: exit with
			// its code instead of letting cobra print "exit status N" on top.
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				os.Exit(exitErr.ExitCode())
			}
			return err
		},
	}

	cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {

		completeArgs := []string{"__complete"}
		completeArgs = append(completeArgs, args...)

		if toComplete != "" {
			completeArgs = append(completeArgs, toComplete)
		} else {

			completeArgs = append(completeArgs, "")
		}

		out, err := runPluginCapture(path, completeArgs)
		if err != nil {

			return nil, cobra.ShellCompDirectiveError
		}

		lines := splitLines(out)
		directive := 0

		if len(lines) > 0 && len(lines[len(lines)-1]) > 0 && lines[len(lines)-1][0] == ':' {
			last := lines[len(lines)-1]

			if v, parseErr := parseDirective(last[1:]); parseErr == nil {
				directive = v
				lines = lines[:len(lines)-1]
			}
		}

		return lines, cobra.ShellCompDirective(directive)
	}

	cmd.SetUsageFunc(func(cmd *cobra.Command) error { return errors.New("") })

	return cmd
}

// Candidate is a plugin executable found on disk.
type Candidate struct {
	Name string
	Path string
	// Active is false when an earlier directory already has a plugin of the
	// same name: the plugin directory wins over $PATH, earlier $PATH entries
	// over later ones.
	Active bool
}

// Dir is where hycli installs plugins; it is searched before $PATH.
func Dir() string {
	return pluginDirs[0]
}

// Candidates lists every hycli-* executable in the plugin directory and on
// $PATH, in lookup order.
func Candidates() []Candidate {
	seen := map[string]bool{}
	var found []Candidate
	add := func(path string) {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		name = strings.TrimPrefix(name, "hycli-")
		if name == "" || !isExecutable(path) {
			return
		}
		found = append(found, Candidate{Name: name, Path: path, Active: !seen[name]})
		seen[name] = true
	}

	for _, dir := range pluginDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasPrefix(entry.Name(), "hycli-") {
				add(filepath.Join(dir, entry.Name()))
			}
		}
	}
	for dir := range strings.SplitSeq(os.Getenv("PATH"), string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(dir, "hycli-*"))
		for _, match := range matches {
			add(match)
		}
	}
	return found
}

// Discover returns a command for each active plugin whose name is not taken
// by one of reserved (the built-in commands).
func Discover(reserved map[string]bool) []*cobra.Command {
	var cmds []*cobra.Command
	for _, candidate := range Candidates() {
		if candidate.Active && !reserved[candidate.Name] {
			cmds = append(cmds, makePluginCmd(candidate.Path))
		}
	}
	return cmds
}

func runPluginCapture(path string, args []string) (string, error) {
	cmd := exec.Command(path, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return stdout.String(), nil
}

func splitLines(s string) []string {
	scanner := bufio.NewScanner(strings.NewReader(s))
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}

	return lines
}

func parseDirective(s string) (int, error) {
	var v int
	_, err := fmt.Sscanf(s, "%d", &v)
	return v, err
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		ext := strings.ToLower(filepath.Ext(path))
		return ext == ".exe" || ext == ".bat" || ext == ".cmd" || ext == ".ps1"
	}
	return info.Mode()&0111 != 0
}
