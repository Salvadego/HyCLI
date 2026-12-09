package cmd

import (
	"context"
	"os"
	"os/signal"
	"time"

	"hycli-impex/internal"

	"github.com/Salvadego/hac/hac"
	"github.com/Salvadego/hac/hac/profile"
	"github.com/spf13/cobra"
)

var skipVerify bool

var rootCmd = &cobra.Command{
	Use:   "impex",
	Short: "Impex import/export CLI for HAC",
	// Errors are printed once by cobra; a failed request is not a usage mistake.
	SilenceUsage: true,
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&skipVerify, "skip-verify", true,
		"Skip TLS verification (only applied when given; otherwise the client's skipTLSVerify)")
}

// connect opens a session for the client HyCLI selected. timeout bounds each
// request; zero keeps the client's configured timeout.
func connect(cmd *cobra.Command, timeout time.Duration) (*hac.HACClient, *profile.Profile,
	error) {
	options := internal.Options{Timeout: timeout}
	if cmd.Flags().Changed("skip-verify") {
		value := skipVerify
		options.SkipVerify = &value
	}
	return internal.Connect(cmd.Context(), options)
}

// Execute runs the command and exits non-zero on any error, so scripts and CI
// can rely on the exit code. Ctrl-C cancels in-flight requests.
func Execute() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := rootCmd.ExecuteContext(ctx)
	stop()
	if err != nil {
		os.Exit(1)
	}
}
