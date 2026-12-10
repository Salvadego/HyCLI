package config

import (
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
