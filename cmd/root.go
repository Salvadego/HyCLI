package cmd

import (
	"HyCLI/internal/config"
	"HyCLI/internal/paths"
	"HyCLI/internal/plugins"
	"HyCLI/internal/utils"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
)

// Version is set at build time: -ldflags "-X HyCLI/cmd.Version=v1.2.3".
var Version = "dev"

var rootCmd = &cobra.Command{
	Use:     "hycli",
	Version: Version,
	Short:   "Hybris Administration Console CLI",
	Long:    "hycli is a CLI for interacting with SAP Hybris HAC endpoints",
	// Errors are printed once, by Execute; usage only on request (--help).
	SilenceUsage:  true,
	SilenceErrors: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.InitializeConfig()
		if err != nil {
			return fmt.Errorf("failed to initialize config: %w", err)
		}

		dirs := cfg.DirSet
		scriptsDir, err := paths.ScriptsDir(dirs)
		if err != nil {
			return fmt.Errorf("failed to get scripts directory %w", err)
		}

		activeClient := cfg.DefaultClient
		if client != "" {
			if _, ok := cfg.Clients[client]; !ok {
				return fmt.Errorf("client %q not found", client)
			}
			activeClient = client
		}

		selectedClient = activeClient
		if activeClient != "" {
			clientCfg := cfg.Clients[activeClient]
			_ = os.Setenv("HYCLI_CONFIG_HOME", dirs.Config)
			_ = os.Setenv("HYCLI_SCRIPT_HOME", scriptsDir)
			_ = os.Setenv("HYCLI_DATA_HOME", dirs.Data)
			_ = os.Setenv("HYCLI_STATE_HOME", dirs.State)
			_ = os.Setenv("HYCLI_CLIENT_NAME", activeClient)
			_ = os.Setenv("HYCLI_CLIENT_URL", clientCfg.Address)
			_ = os.Setenv("HYCLI_CLIENT_USER", clientCfg.User)
			_ = os.Setenv("HYCLI_CLIENT_PASSWORD", clientCfg.Password)
		}

		return nil
	},
}

var client string

// selectedClient is the client the command runs against: --client, or else the
// config's defaultClient. Set by the root PersistentPreRunE.
var selectedClient string

func init() {
	rootCmd.PersistentFlags().StringVarP(&client, "client", "c", "", "Name of the client to use")
	rootCmd.RegisterFlagCompletionFunc("client", utils.ClientNameCompletion)

	rootCmd.AddCommand(completionCmd)
}

// addPlugins adds the discovered plugins once every built-in command exists, so
// a plugin cannot shadow a built-in command of the same name.
func addPlugins() {
	reserved := map[string]bool{"help": true}
	for _, c := range rootCmd.Commands() {
		reserved[c.Name()] = true
		for _, alias := range c.Aliases {
			reserved[alias] = true
		}
	}
	for _, p := range plugins.Discover(reserved) {
		rootCmd.AddCommand(p)
	}
}

var completionCmd = &cobra.Command{
	Use:   "completion [bash|zsh|fish|powershell]",
	Short: "Generate shell completion",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		shell := args[0]
		switch shell {
		case "zsh":
			rootCmd.GenZshCompletion(os.Stdout)
		case "bash":
			rootCmd.GenBashCompletion(os.Stdout)
		case "fish":
			rootCmd.GenFishCompletion(os.Stdout, true)
		}
	},
}

func Execute() {
	addPlugins()
	selected, args, err := takeLeadingClient(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	if selected != "" {
		client = selected
	}
	rootCmd.SetArgs(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = rootCmd.ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// takeLeadingClient removes -c/--client from the arguments before the command
// name and returns its value. Plugin commands don't parse flags, so without
// this `hycli -c ProdX script run ...` would hand "-c ProdX" to the plugin:
// there -c means --commit, and the default client would be used instead.
// Shell completion requests (__complete) are handled the same way.
func takeLeadingClient(args []string) (string, []string, error) {
	start := 0
	if len(args) > 0 && strings.HasPrefix(args[0], "__complete") {
		start = 1
	}
	out := append([]string{}, args[:start]...)
	selected := ""
	for i := start; i < len(args); i++ {
		arg := args[i]
		value, isClient := "", true
		switch {
		case arg == "-c" || arg == "--client":
			if i+1 >= len(args) || (start == 1 && i+2 == len(args)) {
				// "hycli -c" alone, or completing the client name: cobra handles it.
				return "", args, nil
			}
			value = args[i+1]
			i++
		case strings.HasPrefix(arg, "--client="):
			value = strings.TrimPrefix(arg, "--client=")
		case strings.HasPrefix(arg, "-c") && !strings.HasPrefix(arg, "--"):
			value = strings.TrimPrefix(strings.TrimPrefix(arg, "-c"), "=")
		default:
			isClient = false
		}
		if isClient {
			if value == "" {
				return "", nil, fmt.Errorf("--client needs a client name")
			}
			selected = value
			continue
		}
		if strings.HasPrefix(arg, "-") {
			out = append(out, arg) // another root flag (-v, --help): keep it
			continue
		}
		// The command name: everything from here on belongs to it.
		return selected, append(out, args[i:]...), nil
	}
	return selected, out, nil
}
