package cmd

import (
	"HyCLI/internal/output"
	"HyCLI/internal/plugins"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	repositoryURL = "https://github.com/Salvadego/HyCLI.git"
	// selfName installs the hycli binary itself instead of a plugin.
	selfName = "hycli"
	// buildTimeout bounds one `go build`, dependency downloads included.
	buildTimeout = 10 * time.Minute
	gitTimeout   = 5 * time.Minute
)

// bundledPlugins are the plugins that live in this repository under plugins/.
var bundledPlugins = []string{"flex", "impex", "log", "script"}

// noConfig replaces the root PersistentPreRunE for commands that must work
// without a valid config (installing, diagnosing).
func noConfig(*cobra.Command, []string) error { return nil }

var pluginCmd = &cobra.Command{
	Use:               "plugin",
	Aliases:           []string{"plugins"},
	Short:             "Install, update, list and remove hycli plugins",
	PersistentPreRunE: noConfig,
}

var (
	installAll    bool
	installRef    string
	installSource string
)

const installLong = `Build plugins from source and install them into the plugin directory
(~/.local/share/hycli/plugins), which hycli searches before $PATH.

The source is a shallow clone of the hycli repository at --ref, kept in your
cache directory, or a local checkout given with --source. Needs git and Go.
Name "hycli" rebuilds hycli itself; installing an installed plugin updates it.`

var pluginInstallCmd = &cobra.Command{
	Use:   "install [PLUGIN...]",
	Short: "Build and install plugins (or update them)",
	Long:  installLong,
	Example: `  hycli install flex impex
  hycli install --all             # every bundled plugin
  hycli install --all hycli       # every plugin and hycli itself
  hycli install --ref v1.3.0 log
  hycli install --source ~/src/hycli script`,
	ValidArgsFunction: completeInstallable,
	RunE:              runInstall,
}

// installCmd is "hycli install", a shortcut for "hycli plugin install".
var installCmd = &cobra.Command{
	Use:               "install [PLUGIN...]",
	Short:             "Build and install plugins (shortcut for `plugin install`)",
	Long:              installLong,
	Example:           pluginInstallCmd.Example,
	PersistentPreRunE: noConfig,
	ValidArgsFunction: completeInstallable,
	RunE:              runInstall,
}

func runInstall(cmd *cobra.Command, args []string) error {
	names, err := installNames(args, installAll)
	if err != nil {
		return err
	}
	for _, tool := range []string{"go", "git"} {
		if _, err := exec.LookPath(tool); err != nil && (tool == "go" || installSource == "") {
			return fmt.Errorf("%s is not on $PATH; it is needed to build plugins", tool)
		}
	}

	source, err := installSourceDir(cmd.Context(), installSource, installRef)
	if err != nil {
		return err
	}
	version := describeSource(cmd.Context(), source)
	fmt.Fprintf(os.Stderr, "source %s (%s)\n", source, version)

	if err := os.MkdirAll(plugins.Dir(), 0o755); err != nil {
		return err
	}
	for _, name := range names {
		target, dir := filepath.Join(plugins.Dir(), "hycli-"+name), filepath.Join(source,
			"plugins", name)
		if name == selfName {
			target, err = selfPath()
			if err != nil {
				return err
			}
			dir = source
		}
		fmt.Fprintf(os.Stderr, "building %-7s ", name)
		started := time.Now()
		if err := buildInto(cmd.Context(), dir, target, version, installSource == ""); err != nil {
			fmt.Fprintln(os.Stderr, "failed")
			return fmt.Errorf("build %s: %w", name, err)
		}
		fmt.Fprintf(os.Stderr, "-> %s (%.1fs)\n", target, time.Since(started).Seconds())
	}
	warnShadowed(names)
	return nil
}

// installNames validates the requested names, adding every bundled plugin for --all.
func installNames(args []string, all bool) ([]string, error) {
	names := slices.Clone(args)
	if all {
		names = append(names, bundledPlugins...)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("name the plugins to install (%s, or %s itself), or use --all",
			strings.Join(bundledPlugins, ", "), selfName)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	for _, name := range names {
		if name != selfName && !slices.Contains(bundledPlugins, name) {
			return nil, fmt.Errorf("unknown plugin %q; bundled plugins: %s", name,
				strings.Join(bundledPlugins, ", "))
		}
	}
	return names, nil
}

// installSourceDir returns the checkout to build from: --source as given, or
// the cached clone updated to ref.
func installSourceDir(ctx context.Context, source, ref string) (string, error) {
	if source != "" {
		absolute, err := filepath.Abs(source)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(filepath.Join(absolute, "plugins")); err != nil {
			return "", fmt.Errorf("%s does not look like a hycli checkout (no plugins/ directory)",
				absolute)
		}
		return absolute, nil
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "hycli", "src")
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return "", err
		}
		_ = os.RemoveAll(dir) // a half-finished clone from an earlier run
		fmt.Fprintf(os.Stderr, "cloning %s (%s)\n", repositoryURL, ref)
		return dir, git(ctx, "", "clone", "--quiet", "--depth", "1", "--branch", ref,
			repositoryURL, dir)
	}
	fmt.Fprintf(os.Stderr, "updating %s to %s\n", dir, ref)
	if err := git(ctx, dir, "fetch", "--quiet", "--depth", "1", "origin", ref); err != nil {
		return "", err
	}
	return dir, git(ctx, dir, "checkout", "--quiet", "--force", "FETCH_HEAD")
}

func git(ctx context.Context, dir string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("git %s: %w", args[0], err)
	}
	return nil
}

// describeSource names the checkout's version, e.g. "v1.3.0-2-gabc123".
func describeSource(ctx context.Context, dir string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "describe", "--tags", "--always",
		"--dirty").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// buildInto builds the Go main package in dir to target, replacing it only
// once the build succeeded. isolated ignores any go.work, so a cached clone
// builds exactly against its go.mod.
func buildInto(ctx context.Context, dir, target, version string, isolated bool) error {
	ctx, cancel := context.WithTimeout(ctx, buildTimeout)
	defer cancel()

	temporary := target + ".new"
	// The linker ignores -X for a symbol the package does not have, so the
	// version is harmless for plugins.
	command := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", temporary,
		"-ldflags", "-X HyCLI/cmd.Version="+version, ".")
	command.Dir = dir
	command.Env = os.Environ()
	if isolated {
		command.Env = append(command.Env, "GOWORK=off")
	}
	combined, err := command.CombinedOutput()
	if err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("%w\n%s", err, strings.TrimSpace(string(combined)))
	}
	if err := os.Chmod(temporary, 0o755); err != nil {
		return err
	}
	// rename is atomic, and works over a running binary on Linux and macOS.
	return os.Rename(temporary, target)
}

// selfPath is the real path of the running hycli binary.
func selfPath() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

// warnShadowed tells the user when an installed plugin is hidden by another.
func warnShadowed(names []string) {
	for _, candidate := range plugins.Candidates() {
		if slices.Contains(names, candidate.Name) && candidate.Active &&
			filepath.Dir(candidate.Path) != plugins.Dir() {
			output.Note("warning: %s at %s is used instead of the one just installed",
				candidate.Name, candidate.Path)
		}
	}
}

var pluginListFormat output.Format

type pluginInfo struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Bundled bool   `json:"bundled"`
}

var pluginListCmd = &cobra.Command{
	Use:     "ls",
	Aliases: []string{"list"},
	Short:   "List installed plugins, the ones they shadow and missing bundled ones",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := pluginListFormat.Validate(); err != nil {
			return err
		}
		infos := listPlugins()
		if pluginListFormat == output.JSON {
			return output.PrintJSON(infos)
		}
		rows := make([][]string, 0, len(infos))
		for _, info := range infos {
			rows = append(rows, []string{info.Name, info.Status, info.Path})
		}
		return output.PrintTable([]string{"PLUGIN", "STATUS", "PATH"}, rows)
	},
}

func listPlugins() []pluginInfo {
	var infos []pluginInfo
	installed := map[string]bool{}
	for _, candidate := range plugins.Candidates() {
		status := "active"
		if !candidate.Active {
			status = "shadowed"
		}
		installed[candidate.Name] = true
		infos = append(infos, pluginInfo{Name: candidate.Name, Path: candidate.Path,
			Status: status, Bundled: slices.Contains(bundledPlugins, candidate.Name)})
	}
	for _, name := range bundledPlugins {
		if !installed[name] {
			infos = append(infos, pluginInfo{Name: name, Status: "not installed", Bundled: true})
		}
	}
	return infos
}

var pluginUninstallCmd = &cobra.Command{
	Use:     "uninstall PLUGIN...",
	Aliases: []string{"rm", "remove"},
	Short:   "Remove plugins from the plugin directory",
	Args:    cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var failed []string
		for _, name := range args {
			if strings.ContainsAny(name, `/\`) || name == "" || name == "." || name == ".." {
				return fmt.Errorf("invalid plugin name %q", name)
			}
			path := filepath.Join(plugins.Dir(), "hycli-"+name)
			err := os.Remove(path)
			if errors.Is(err, os.ErrNotExist) {
				output.Note("%s is not in %s", name, plugins.Dir())
				failed = append(failed, name)
				continue
			}
			if err != nil {
				return err
			}
			fmt.Printf("removed %s\n", path)
		}
		if len(failed) > 0 {
			return fmt.Errorf("not installed: %s", strings.Join(failed, ", "))
		}
		return nil
	},
}

func completeInstallable(cmd *cobra.Command, args []string, toComplete string) ([]string,
	cobra.ShellCompDirective) {
	names := append(slices.Clone(bundledPlugins), selfName)
	names = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(args, name) })
	return filterPrefix(names, toComplete), cobra.ShellCompDirectiveNoFileComp
}

func init() {
	for _, c := range []*cobra.Command{pluginInstallCmd, installCmd} {
		c.Flags().BoolVarP(&installAll, "all", "a", false, "Install every bundled plugin")
		c.Flags().StringVar(&installRef, "ref", "master", "Branch or tag to build from")
		c.Flags().StringVar(&installSource, "source", "",
			"Build from this local checkout instead of a clone")
	}
	output.AddFlag(pluginListCmd, &pluginListFormat)

	pluginCmd.AddCommand(pluginInstallCmd, pluginListCmd, pluginUninstallCmd)
	rootCmd.AddCommand(pluginCmd, installCmd)
}
