package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// A save after a load must keep the settings the hac library reads.
func TestClientEntryRoundTripKeepsLibrarySettings(t *testing.T) {
	input := `clients:
    Prod:
        address: https://example.invalid
        user: me
        passwordCmd: pass show hac/prod
        timeout: 5m
        skipTLSVerify: false
`
	var cfg Config
	if err := yaml.Unmarshal([]byte(input), &cfg); err != nil {
		t.Fatal(err)
	}
	output, err := yaml.Marshal(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"passwordCmd: pass show hac/prod", "timeout: 5m",
		"skipTLSVerify: false"} {
		if !strings.Contains(string(output), want) {
			t.Errorf("lost %q after round trip:\n%s", want, output)
		}
	}
	if strings.Contains(string(output), "password: \"\"") {
		t.Errorf("empty password written out:\n%s", output)
	}
}

// A first run creates an empty config; a broken config is reported, never
// replaced. One test, because the paths package caches the config path.
func TestInitializeConfigCreatesOnceAndNeverOverwrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfg, err := InitializeConfig()
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	if cfg.DirSet.Config == "" || len(cfg.Clients) != 0 {
		t.Fatalf("unexpected default config: %+v", cfg)
	}

	path := filepath.Join(home, ".config", "hycli", "config.yaml")
	broken := []byte("clients:\n  Prod: [this is: not valid\n")
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := InitializeConfig(); err == nil {
		t.Fatal("a broken config must be an error")
	}
	kept, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != string(broken) {
		t.Fatalf("the broken config was overwritten with:\n%s", kept)
	}
}
