package internal

import (
	"context"
	"fmt"
	"time"

	"github.com/Salvadego/hac/hac"
	"github.com/Salvadego/hac/hac/profile"
)

// Options override a profile's settings for one command.
type Options struct {
	// Timeout bounds each HTTP request. Zero keeps the profile's timeout.
	Timeout time.Duration
	// SkipVerify overrides the profile's skipTLSVerify when not nil.
	SkipVerify *bool
}

// Connect builds a client for the profile HyCLI selected (HYCLI_CLIENT_NAME) and
// makes sure it has a session: a stored one when available, a fresh login
// otherwise. An expired session is renewed on the first request.
func Connect(ctx context.Context, opts Options) (*hac.HACClient, *profile.Profile, error) {
	selected, err := profile.FromEnvironment()
	if err != nil {
		return nil, nil, err
	}

	cfg, err := selected.Config(ctx)
	if err != nil {
		return nil, nil, err
	}
	if opts.Timeout > 0 {
		cfg.Timeout = opts.Timeout
	}
	if opts.SkipVerify != nil {
		cfg.SkipTLSVerify = *opts.SkipVerify
	}

	client := hac.NewClient(cfg)
	if err := client.Auth.EnsureSession(ctx); err != nil {
		return nil, nil, fmt.Errorf("connect to %s (%s): %w", selected.Name,
			selected.Client.Address, err)
	}
	return client, selected, nil
}
