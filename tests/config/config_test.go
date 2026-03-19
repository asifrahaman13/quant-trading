package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/asifr/quant-trading/internal/config"
)

// minimalConfigYAML contains only the truly required shared config values
const minimalConfigYAML = `
redis:
  host: "localhost"
  port: 6379
  key_prefix: "test"

logging:
  level: "INFO"
`

func TestLoad_ValidConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	if err := os.WriteFile(configPath, []byte(minimalConfigYAML), 0644); err != nil {
		t.Fatalf("Failed to write test config: %v", err)
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Redis.Host != "localhost" {
		t.Errorf("Redis.Host = %s, want localhost", cfg.Redis.Host)
	}
	if cfg.Redis.Port != 6379 {
		t.Errorf("Redis.Port = %d, want 6379", cfg.Redis.Port)
	}
	if cfg.Redis.KeyPrefix != "test" {
		t.Errorf("Redis.KeyPrefix = %s, want test", cfg.Redis.KeyPrefix)
	}
}

func TestLoad_NonExistentFile(t *testing.T) {
	_, err := config.Load("/nonexistent/path/config.yaml")
	if err == nil {
		t.Error("Load() should return error for non-existent file")
	}
}

func TestLoad_InvalidYAML(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	invalidContent := `
redis:
  host: "localhost"
  port: not_a_number
`

	if err := os.WriteFile(configPath, []byte(invalidContent), 0644); err != nil {
		t.Fatalf("Failed to write test config: %v", err)
	}

	defer func() {
		if r := recover(); r == nil {
			t.Error("Load() should panic for invalid YAML")
		}
	}()

	_, _ = config.Load(configPath)
}

func TestLoad_MissingRequiredValues(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	// Missing redis.key_prefix
	incompleteContent := `
redis:
  host: "localhost"
  port: 6379

logging:
  level: "INFO"
`

	if err := os.WriteFile(configPath, []byte(incompleteContent), 0644); err != nil {
		t.Fatalf("Failed to write test config: %v", err)
	}

	defer func() {
		if r := recover(); r == nil {
			t.Error("Load() should panic for missing required values")
		}
	}()

	_, _ = config.Load(configPath)
}

func TestConfig_GetEnabledExchanges(t *testing.T) {
	cfg := &config.Config{
		Exchanges: config.MultiExchangeConfig{
			Exchanges: []config.ExchangeInstanceConfig{
				{Name: "exchange1", Enabled: true},
				{Name: "exchange2", Enabled: false},
				{Name: "exchange3", Enabled: true},
			},
		},
	}

	enabled := cfg.GetEnabledExchanges()

	if len(enabled) != 2 {
		t.Errorf("GetEnabledExchanges() count = %d, want 2", len(enabled))
	}

	names := make(map[string]bool)
	for _, ex := range enabled {
		names[ex.Name] = true
	}

	if !names["exchange1"] {
		t.Error("exchange1 should be in enabled list")
	}
	if names["exchange2"] {
		t.Error("exchange2 should not be in enabled list")
	}
	if !names["exchange3"] {
		t.Error("exchange3 should be in enabled list")
	}
}

func TestConfig_GetEnabledExchangeNames(t *testing.T) {
	cfg := &config.Config{
		Exchanges: config.MultiExchangeConfig{
			Exchanges: []config.ExchangeInstanceConfig{
				{Name: "coindcx", Enabled: true},
				{Name: "binance", Enabled: false},
				{Name: "bybit", Enabled: true},
			},
		},
	}

	names := cfg.GetEnabledExchangeNames()

	if len(names) != 2 {
		t.Errorf("GetEnabledExchangeNames() count = %d, want 2", len(names))
	}

	nameMap := make(map[string]bool)
	for _, n := range names {
		nameMap[n] = true
	}

	if !nameMap["coindcx"] {
		t.Error("coindcx should be in enabled names")
	}
	if !nameMap["bybit"] {
		t.Error("bybit should be in enabled names")
	}
}

func TestMultiExchangeCredentials_GetCredentialsForExchange(t *testing.T) {
	creds := &config.MultiExchangeCredentials{
		Credentials: []config.ExchangeCredentials{
			{Name: "coindcx", APIKey: "key1", APISecret: "secret1"},
			{Name: "binance", APIKey: "key2", APISecret: "secret2"},
		},
	}

	c, err := creds.GetCredentialsForExchange("coindcx")
	if err != nil {
		t.Errorf("GetCredentialsForExchange(coindcx) error = %v", err)
	}
	if c.APIKey != "key1" {
		t.Errorf("APIKey = %s, want key1", c.APIKey)
	}

	c, err = creds.GetCredentialsForExchange("BINANCE")
	if err != nil {
		t.Errorf("GetCredentialsForExchange(BINANCE) error = %v", err)
	}
	if c.APIKey != "key2" {
		t.Errorf("APIKey = %s, want key2", c.APIKey)
	}

	_, err = creds.GetCredentialsForExchange("nonexistent")
	if err == nil {
		t.Error("GetCredentialsForExchange(nonexistent) should return error")
	}
}

func TestLoadMultiExchangeCredentials(t *testing.T) {
	os.Setenv("TEST_API_KEY", "test-key")
	os.Setenv("TEST_API_SECRET", "test-secret")
	defer func() {
		os.Unsetenv("TEST_API_KEY")
		os.Unsetenv("TEST_API_SECRET")
	}()

	creds, err := config.LoadMultiExchangeCredentials("", []string{"test"})
	if err != nil {
		t.Fatalf("LoadMultiExchangeCredentials() error = %v", err)
	}

	if len(creds.Credentials) != 1 {
		t.Errorf("Credentials count = %d, want 1", len(creds.Credentials))
	}

	if creds.Credentials[0].APIKey != "test-key" {
		t.Errorf("APIKey = %s, want test-key", creds.Credentials[0].APIKey)
	}
}

func TestLoadMultiExchangeCredentials_MissingCredentials(t *testing.T) {
	os.Unsetenv("MISSING_API_KEY")
	os.Unsetenv("MISSING_API_SECRET")

	_, err := config.LoadMultiExchangeCredentials("", []string{"missing"})
	if err == nil {
		t.Error("LoadMultiExchangeCredentials() should return error for missing credentials")
	}
}

func TestFindConfigPath(t *testing.T) {
	tmpDir := t.TempDir()

	configPath := filepath.Join(tmpDir, "config.yaml")
	if err := os.WriteFile(configPath, []byte("test: true"), 0644); err != nil {
		t.Fatalf("Failed to write test config: %v", err)
	}

	found := config.FindConfigPath(tmpDir)
	if found != configPath {
		t.Errorf("FindConfigPath() = %s, want %s", found, configPath)
	}

	found = config.FindConfigPath("/nonexistent/path")
	if found != "config.yaml" {
		t.Errorf("FindConfigPath() for non-existent = %s, want config.yaml", found)
	}
}
