package config

import (
	"HyCLI/internal/paths"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Config struct {
	DefaultClient string                 `yaml:"defaultClient"`
	DirSet        paths.DirSet           `yaml:"dirSet"`
	Clients       map[string]ClientEntry `yaml:"clients"`
}

// ClientEntry must list every key the hac library's profile package reads
// (github.com/Salvadego/hac/hac/profile), or saving the config drops them.
type ClientEntry struct {
	Address  string `yaml:"address"`
	User     string `yaml:"user"`
	Password string `yaml:"password,omitempty"`
	// PasswordCmd runs through `sh -c`; its stdout is the password. Wins over Password.
	PasswordCmd string `yaml:"passwordCmd,omitempty"`
	// Timeout is a Go duration such as "5m".
	Timeout string `yaml:"timeout,omitempty"`
	// SkipTLSVerify defaults to true when absent.
	SkipTLSVerify *bool `yaml:"skipTLSVerify,omitempty"`
}

func LoadConfig() (*Config, error) {
	dirs, err := DefaultDirectories()
	if err != nil {
		return nil, err
	}

	configPath, err := paths.GetConfigPath(*dirs)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("configuration file not found at %s. Please create it.", configPath)
		}
		return nil, fmt.Errorf("failed to read configuration file: %w", err)
	}

	var cfg Config
	err = yaml.Unmarshal(data, &cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal configuration file: %w", err)
	}

	return &cfg, nil
}

func SaveConfig(cfg *Config) error {
	dirs, err := DefaultDirectories()
	if err != nil {
		return err
	}

	configPath, err := paths.GetConfigPath(*dirs)
	if err != nil {
		return err
	}

	configDir := filepath.Dir(configPath)
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("failed to create config directory %s: %w", configDir, err)
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("failed to marshal configuration: %w", err)
	}

	// The file holds passwords: readable by the owner only.
	err = os.WriteFile(configPath, data, 0o600)
	if err != nil {
		return fmt.Errorf("failed to write configuration file: %w", err)
	}

	return nil
}

func DefaultDirectories() (*paths.DirSet, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dirs := &paths.DirSet{
		Config: filepath.Join(home, ".config", "hycli"),
		Data:   filepath.Join(home, ".local", "share", "hycli"),
		State:  filepath.Join(home, ".local", "state", "hycli"),
	}
	for _, d := range []string{dirs.Config, dirs.Data, dirs.State} {
		if err := os.MkdirAll(d, 0755); err != nil {
			return nil, fmt.Errorf("failed to create %s: %w", d, err)
		}
	}

	return dirs, nil
}

func ValidateConfig(cfg *Config) error {
	if cfg.DirSet.Config == "" {
		dirs, err := DefaultDirectories()
		if err != nil {
			return fmt.Errorf("failed to get hycli directories %w", err)
		}

		cfg.DirSet = *dirs
		err = SaveConfig(cfg)
		if err != nil {
			return fmt.Errorf("failed to save config: %w", err)
		}
	}

	return nil
}

func InitializeConfig() (*Config, error) {
	cfg, err := LoadConfig()
	if err == nil {

		err = ValidateConfig(cfg)
		if err != nil {
			return nil, err
		}

		return cfg, nil
	}

	cfgPath, err := paths.GetConfigPath(cfg.DirSet)
	if err != nil {
		return nil, err
	}

	fmt.Printf("Configuration file not found. Creating a default config at %s...\n", cfgPath)

	dirs, err := DefaultDirectories()
	if err != nil {
		return nil, fmt.Errorf("failed to get hycli directories %w", err)
	}

	defaultCfg := &Config{
		DefaultClient: "",
		Clients:       make(map[string]ClientEntry),
		DirSet:        *dirs,
	}

	if saveErr := SaveConfig(defaultCfg); saveErr != nil {
		return nil, fmt.Errorf("failed to save default config: %w", saveErr)
	}

	fmt.Println("Default config created successfully.")
	return defaultCfg, nil
}
