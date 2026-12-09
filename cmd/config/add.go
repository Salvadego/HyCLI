package config

import (
	"HyCLI/internal/config"
	"HyCLI/internal/utils"
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var (
	address string
	user    string
	pass    string
	client  string

	addOptions clientOptions
)

func init() {
	ConfigAddCmd.Flags().StringVarP(&address, "address", "a", "", "address of the server")
	ConfigAddCmd.Flags().StringVarP(&user, "user", "u", "", "username")
	ConfigAddCmd.Flags().StringVarP(&pass, "password", "p", "", "password")
	ConfigAddCmd.Flags().StringVarP(&client, "client", "c", "", "client name")
	addOptions.register(ConfigAddCmd)
}

var ConfigAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a new client configuration",
	Run: func(cmd *cobra.Command, args []string) {
		utils.Header("Add New Client Configuration")

		reader := bufio.NewReader(os.Stdin)
		if client == "" {
			fmt.Print("Client name: ")
			input, _ := reader.ReadString('\n')
			client = strings.TrimSpace(input)
		}
		if address == "" {
			fmt.Print("HAC URL: ")
			input, _ := reader.ReadString('\n')
			address = strings.TrimSpace(input)
		}
		if user == "" {
			fmt.Print("Username: ")
			input, _ := reader.ReadString('\n')
			user = strings.TrimSpace(input)
		}
		if pass == "" && addOptions.passwordCmd == "" {
			fmt.Print("Password: ")
			input, _ := reader.ReadString('\n')
			pass = strings.TrimSpace(input)
		}

		cfg, err := config.LoadConfig()
		if err != nil {
			utils.Error("failed to load config: %s", err.Error())
			return
		}

		if _, exists := cfg.Clients[client]; exists {
			utils.Error("Client %q already exists.", client)
			return
		}

		entry := config.ClientEntry{Address: address, User: user, Password: pass}
		if err := addOptions.apply(cmd, &entry); err != nil {
			utils.Error("%s", err.Error())
			return
		}
		cfg.Clients[client] = entry
		err = config.SaveConfig(cfg)
		if err != nil {
			utils.Error("failed to save config: %s", err.Error())
			return
		}

		utils.Success("Client %s added successfully", client)
	},
}

// clientOptions are the optional per-client settings shared by add and edit.
type clientOptions struct {
	passwordCmd   string
	timeout       string
	skipTLSVerify bool
}

func (o *clientOptions) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.passwordCmd, "password-cmd", "",
		"command whose output is the password, e.g. 'pass show hac/prod'")
	cmd.Flags().StringVar(&o.timeout, "timeout", "", "request timeout, e.g. 5m")
	cmd.Flags().BoolVar(&o.skipTLSVerify, "skip-tls-verify", true,
		"skip TLS certificate verification")
}

// apply copies the flags that were given onto entry, leaving the others as they are.
func (o *clientOptions) apply(cmd *cobra.Command, entry *config.ClientEntry) error {
	if cmd.Flags().Changed("password-cmd") {
		entry.PasswordCmd = o.passwordCmd
	}
	if cmd.Flags().Changed("timeout") {
		if o.timeout != "" {
			parsed, err := time.ParseDuration(o.timeout)
			if err != nil {
				return fmt.Errorf("invalid --timeout: %w", err)
			}
			if parsed <= 0 {
				return fmt.Errorf("--timeout must be positive")
			}
		}
		entry.Timeout = o.timeout
	}
	if cmd.Flags().Changed("skip-tls-verify") {
		value := o.skipTLSVerify
		entry.SkipTLSVerify = &value
	}
	return nil
}
