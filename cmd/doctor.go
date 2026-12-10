package cmd

import (
	"HyCLI/internal/config"
	"HyCLI/internal/hacconn"
	"HyCLI/internal/output"
	"HyCLI/internal/paths"
	"HyCLI/internal/plugins"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Salvadego/hac/hac"
	"github.com/spf13/cobra"
)

const (
	doctorConnectTimeout = 20 * time.Second
	doctorPluginTimeout  = 5 * time.Second
)

type checkStatus string

const (
	statusOK   checkStatus = "ok"
	statusWarn checkStatus = "warn"
	statusFail checkStatus = "fail"
)

// check is one line of the doctor's report.
type check struct {
	Area   string      `json:"area"`
	Status checkStatus `json:"status"`
	Detail string      `json:"detail"`
	// Hint says how to fix a warning or failure.
	Hint string `json:"hint,omitempty"`
}

var (
	doctorAll       bool
	doctorNoConnect bool
	doctorFormat    output.Format
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check the installation, config, plugins and the connection to HAC",
	Long: `Check that hycli is ready to use: the config file and its permissions, the
data directories, the plugins, the tools "hycli install" needs, and a login plus
a small read-only script on the selected client (--all: every client).

Exits with 1 when a check fails.`,
	Args:              cobra.NoArgs,
	PersistentPreRunE: noConfig,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := doctorFormat.Validate(); err != nil {
			return err
		}
		checks := []check{{Area: "hycli", Status: statusOK,
			Detail: fmt.Sprintf("%s, %s %s/%s", Version, runtime.Version(), runtime.GOOS,
				runtime.GOARCH)}}

		cfg, configChecks := checkConfig()
		checks = append(checks, configChecks...)
		checks = append(checks, checkDirectories()...)
		checks = append(checks, checkPlugins(cmd.Context())...)
		checks = append(checks, checkTools()...)
		if cfg != nil && !doctorNoConnect {
			checks = append(checks, checkClients(cmd.Context(), cfg)...)
		}

		if doctorFormat == output.JSON {
			if err := output.PrintJSON(checks); err != nil {
				return err
			}
		} else {
			printChecks(checks)
		}
		failed := 0
		for _, c := range checks {
			if c.Status == statusFail {
				failed++
			}
		}
		if failed > 0 {
			return fmt.Errorf("%d check(s) failed", failed)
		}
		return nil
	},
}

func checkConfig() (*config.Config, []check) {
	dirs, err := config.DefaultDirectories()
	if err != nil {
		return nil, []check{{Area: "config", Status: statusFail, Detail: err.Error()}}
	}
	path, _ := paths.GetConfigPath(*dirs)

	cfg, err := config.LoadConfig()
	if errors.Is(err, config.ErrNotFound) {
		return nil, []check{{Area: "config", Status: statusWarn, Detail: "no config at " + path,
			Hint: "add a client: hycli config add"}}
	}
	if err != nil {
		return nil, []check{{Area: "config", Status: statusFail, Detail: err.Error(),
			Hint: "fix the YAML in " + path}}
	}

	checks := []check{{Area: "config", Status: statusOK,
		Detail: fmt.Sprintf("%s, %d client(s)", path, len(cfg.Clients))}}

	plainPasswords := 0
	for name, client := range cfg.Clients {
		if client.Address == "" {
			checks = append(checks, check{Area: "config", Status: statusFail,
				Detail: "client " + name + " has no address",
				Hint:   "hycli config edit -c " + name + " --address URL"})
		}
		if client.Password == "" && client.PasswordCmd == "" {
			checks = append(checks, check{Area: "config", Status: statusWarn,
				Detail: "client " + name + " has no password or passwordCmd"})
		}
		if client.Password != "" && client.PasswordCmd == "" {
			plainPasswords++
		}
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 != 0 &&
		plainPasswords > 0 {
		checks = append(checks, check{Area: "config", Status: statusWarn,
			Detail: fmt.Sprintf("%s holds %d password(s) and is readable by others (%v)", path,
				plainPasswords, info.Mode().Perm()),
			Hint: "chmod 600 " + path + " (or use passwordCmd)"})
	}

	switch {
	case cfg.DefaultClient == "":
		checks = append(checks, check{Area: "config", Status: statusWarn,
			Detail: "no default client", Hint: "hycli config select -c NAME"})
	case !hasClient(cfg, cfg.DefaultClient):
		checks = append(checks, check{Area: "config", Status: statusFail,
			Detail: "default client " + cfg.DefaultClient + " does not exist",
			Hint:   "hycli config select -c NAME"})
	}
	return cfg, checks
}

func hasClient(cfg *config.Config, name string) bool {
	_, ok := cfg.Clients[name]
	return ok
}

// checkDirectories makes sure hycli can write where it keeps sessions and plugins.
func checkDirectories() []check {
	dirs, err := config.DefaultDirectories()
	if err != nil {
		return []check{{Area: "dirs", Status: statusFail, Detail: err.Error()}}
	}
	var checks []check
	for _, dir := range []string{dirs.Data, dirs.State, plugins.Dir()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			checks = append(checks, check{Area: "dirs", Status: statusFail, Detail: err.Error()})
			continue
		}
		probe, err := os.CreateTemp(dir, ".doctor-*")
		if err != nil {
			checks = append(checks, check{Area: "dirs", Status: statusFail,
				Detail: dir + " is not writable: " + err.Error()})
			continue
		}
		probe.Close()
		os.Remove(probe.Name())
	}
	if len(checks) == 0 {
		checks = append(checks, check{Area: "dirs", Status: statusOK,
			Detail: "data, state and plugin directories are writable"})
	}
	return checks
}

// checkPlugins runs every active plugin's --help and reports shadowed or
// missing bundled plugins.
func checkPlugins(ctx context.Context) []check {
	var checks []check
	for _, info := range listPlugins() {
		switch info.Status {
		case "not installed":
			checks = append(checks, check{Area: "plugins", Status: statusWarn,
				Detail: info.Name + " is not installed", Hint: "hycli install " + info.Name})
		case "shadowed":
			checks = append(checks, check{Area: "plugins", Status: statusWarn,
				Detail: info.Path + " is hidden by another " + info.Name,
				Hint:   "remove the copy you do not use"})
		default:
			checks = append(checks, runPluginHelp(ctx, info))
		}
	}
	return checks
}

func runPluginHelp(ctx context.Context, info pluginInfo) check {
	ctx, cancel := context.WithTimeout(ctx, doctorPluginTimeout)
	defer cancel()
	if err := exec.CommandContext(ctx, info.Path, "--help").Run(); err != nil {
		return check{Area: "plugins", Status: statusFail,
			Detail: fmt.Sprintf("%s (%s) does not run: %v", info.Name, info.Path, err),
			Hint:   "reinstall it: hycli install " + info.Name}
	}
	detail := info.Name + " " + info.Path
	if stat, err := os.Stat(info.Path); err == nil {
		detail += ", built " + stat.ModTime().Format("2006-01-02")
	}
	return check{Area: "plugins", Status: statusOK, Detail: detail}
}

func checkTools() []check {
	var checks []check
	for _, tool := range []string{"go", "git"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			checks = append(checks, check{Area: "tools", Status: statusWarn,
				Detail: tool + " not found", Hint: "needed only by hycli install"})
			continue
		}
		checks = append(checks, check{Area: "tools", Status: statusOK, Detail: tool + " " + path})
	}
	return checks
}

// checkClients logs in to the selected client (or every client with --all)
// and runs the read-only ping template.
func checkClients(ctx context.Context, cfg *config.Config) []check {
	names := []string{client}
	if client == "" {
		names = []string{cfg.DefaultClient}
	}
	if doctorAll {
		names = sortedKeys(cfg.Clients)
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == "" })

	var checks []check
	for _, name := range names {
		checks = append(checks, checkClient(ctx, name))
	}
	return checks
}

func checkClient(ctx context.Context, name string) check {
	ctx, cancel := context.WithTimeout(ctx, doctorConnectTimeout)
	defer cancel()

	started := time.Now()
	hacClient, selected, err := hacconn.Connect(ctx, name, hacconn.Options{
		Timeout: doctorConnectTimeout})
	if err != nil {
		return check{Area: "connect", Status: statusFail, Detail: name + ": " + err.Error(),
			Hint: connectHint(err)}
	}
	loggedIn := time.Since(started)

	var ping struct {
		BuildVersion string `json:"buildVersion"`
		Tenant       string `json:"tenant"`
		NodeID       int    `json:"clusterNodeId"`
	}
	if _, err := hacClient.Templates.Run(ctx, hac.TemplateRun{Name: "ping"}, &ping); err != nil {
		return check{Area: "connect", Status: statusFail,
			Detail: name + ": logged in, but scripts fail: " + err.Error(),
			Hint:   "templates (prop, type, cron, log tail...) need the scripting console"}
	}
	return check{Area: "connect", Status: statusOK,
		Detail: fmt.Sprintf("%s %s: %s, tenant %s, node %d (session %s, script %s)", name,
			selected.Client.Address, ping.BuildVersion, ping.Tenant, ping.NodeID,
			loggedIn.Round(time.Millisecond), (time.Since(started) - loggedIn).Round(
				time.Millisecond))}
}

func connectHint(err error) string {
	message := err.Error()
	switch {
	case strings.Contains(message, "x509") || strings.Contains(message, "certificate"):
		return "the TLS certificate is not trusted: set skipTLSVerify: true for this client"
	case strings.Contains(message, "connection refused"),
		strings.Contains(message, "no such host"),
		strings.Contains(message, "deadline exceeded"):
		return "is the server up and the address right? hycli config edit -c NAME --address URL"
	case strings.Contains(message, "login"), strings.Contains(message, "credentials"):
		return "check the user and password (or passwordCmd) of this client"
	default:
		return ""
	}
}

func printChecks(checks []check) {
	color, _ := isTerminal(os.Stdout)
	symbols := map[checkStatus]string{statusOK: "✓", statusWarn: "!", statusFail: "✗"}
	colors := map[checkStatus]string{statusOK: "\x1b[32m", statusWarn: "\x1b[33m",
		statusFail: "\x1b[31m"}
	for _, c := range checks {
		symbol := symbols[c.Status]
		if color {
			symbol = colors[c.Status] + symbol + "\x1b[0m"
		}
		fmt.Printf("%s %-8s %s\n", symbol, c.Area, c.Detail)
		if c.Hint != "" {
			fmt.Printf("  %-8s → %s\n", "", c.Hint)
		}
	}
}

func isTerminal(file *os.File) (bool, error) {
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	return info.Mode()&os.ModeCharDevice != 0, nil
}

func init() {
	doctorCmd.Flags().BoolVar(&doctorAll, "all", false, "Check the connection to every client")
	doctorCmd.Flags().BoolVar(&doctorNoConnect, "no-connect", false,
		"Skip the connection check (offline)")
	output.AddFlag(doctorCmd, &doctorFormat)
	rootCmd.AddCommand(doctorCmd)
}
