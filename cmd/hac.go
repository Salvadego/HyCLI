package cmd

import (
	"HyCLI/internal/hacconn"
	"strings"
	"time"

	"github.com/Salvadego/hac/hac"
	"github.com/Salvadego/hac/hac/profile"
	"github.com/spf13/cobra"
)

// connect opens a session to the selected client for a built-in command.
func connect(cmd *cobra.Command, timeout time.Duration) (*hac.HACClient, *profile.Profile,
	error) {
	return hacconn.Connect(cmd.Context(), selectedClient, hacconn.Options{Timeout: timeout})
}

// completionClient connects for shell completion: short timeout, and no error
// output, since anything printed would end up in the user's prompt.
func completionClient(cmd *cobra.Command) *hac.HACClient {
	name := selectedClient
	if flag := cmd.Flag("client"); flag != nil && flag.Value.String() != "" {
		name = flag.Value.String()
	}
	client, _, err := hacconn.Connect(cmd.Context(), name, hacconn.Options{
		Timeout: 10 * time.Second})
	if err != nil {
		return nil
	}
	return client
}

// filterPrefix keeps the values starting with prefix.
func filterPrefix(values []string, prefix string) []string {
	kept := values[:0:0]
	for _, value := range values {
		if strings.HasPrefix(value, prefix) {
			kept = append(kept, value)
		}
	}
	return kept
}
