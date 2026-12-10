// Package hacconn connects the built-in commands to a HAC client from the
// hycli config, with the same session reuse and re-login the plugins get.
package hacconn

import (
	"HyCLI/internal/config"
	"HyCLI/internal/paths"
	"context"
	"fmt"
	"time"

	"github.com/Salvadego/hac/hac"
	"github.com/Salvadego/hac/hac/profile"
)

// Options tune one connection.
type Options struct {
	// Timeout bounds each HTTP request. Zero keeps the client's own timeout.
	Timeout time.Duration
}

// LoadProfiles reads the hycli config through the hac profile package.
func LoadProfiles() (*profile.File, error) {
	dirs, err := config.DefaultDirectories()
	if err != nil {
		return nil, err
	}
	path, err := paths.GetConfigPath(*dirs)
	if err != nil {
		return nil, err
	}
	return profile.Load(path)
}

// Connect returns a client for the named profile ("" means defaultClient) with
// a session: a stored one when available, a fresh login otherwise.
func Connect(ctx context.Context, name string, opts Options) (*hac.HACClient, *profile.Profile,
	error) {
	file, err := LoadProfiles()
	if err != nil {
		return nil, nil, err
	}
	selected, err := file.Profile(name)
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

	client := hac.NewClient(cfg)
	if err := client.Auth.EnsureSession(ctx); err != nil {
		return nil, nil, fmt.Errorf("connect to %s (%s): %w", selected.Name,
			selected.Client.Address, err)
	}
	return client, selected, nil
}
