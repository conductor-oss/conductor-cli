/*
 * Copyright 2026 Conductor Authors.
 * <p>
 * Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with
 * the License. You may obtain a copy of the License at
 * <p>
 * http://www.apache.org/licenses/LICENSE-2.0
 * <p>
 * Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on
 * an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the
 * specific language governing permissions and limitations under the License.
 */

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

// setupTestConfig creates a temp config directory with the given profile config,
// resets viper, and sets the cfgFile global to point at it. Returns a cleanup function.
func setupTestConfig(t *testing.T, profileName string, configContent string) (configDir string, cleanup func()) {
	t.Helper()

	configDir = t.TempDir()

	fileName := "config.yaml"
	if profileName != "" {
		fileName = "config-" + profileName + ".yaml"
	}

	configPath := filepath.Join(configDir, fileName)
	if err := os.WriteFile(configPath, []byte(configContent), 0600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	// Save globals
	oldProfile := profile
	oldCfgFile := cfgFile

	cleanup = func() {
		profile = oldProfile
		cfgFile = oldCfgFile
		viper.Reset()
		// Clean up env vars that tests may have set
		if err := os.Unsetenv("CONDUCTOR_SERVER_URL"); err != nil {
			t.Fatal(err)
		}
		if err := os.Unsetenv("CONDUCTOR_AUTH_TOKEN"); err != nil {
			t.Fatal(err)
		}
		if err := os.Unsetenv("CONDUCTOR_PROFILE"); err != nil {
			t.Fatal(err)
		}
	}

	return configDir, cleanup
}

// initConfigForTest replicates the config loading logic from initConfig()
// but uses a provided configDir instead of ~/.conductor-cli, avoiding os.Exit
// and os.Args dependencies.
func initConfigForTest(t *testing.T, configDir string, activeProfile string) {
	viper.Reset()
	viper.AddConfigPath(configDir)
	viper.SetConfigType("yaml")

	if activeProfile != "" {
		viper.SetConfigName("config-" + activeProfile)
	}
	// When no profile is active, no config file is loaded.
	// The CLI relies on environment variables and CLI flags only.

	// Replicate the env var binding logic from initConfig:
	// Only bind env vars when no profile is active.
	if activeProfile == "" {
		viper.SetEnvPrefix("CONDUCTOR")
		viper.AutomaticEnv()
		if err := viper.BindEnv("server", "CONDUCTOR_SERVER_URL"); err != nil {
			t.Fatal(err)
		}
		if err := viper.BindEnv("auth-key", "CONDUCTOR_AUTH_KEY"); err != nil {
			t.Fatal(err)
		}
		if err := viper.BindEnv("auth-secret", "CONDUCTOR_AUTH_SECRET"); err != nil {
			t.Fatal(err)
		}
		if err := viper.BindEnv("auth-token", "CONDUCTOR_AUTH_TOKEN"); err != nil {
			t.Fatal(err)
		}
		if err := viper.BindEnv("server-type", "CONDUCTOR_SERVER_TYPE"); err != nil {
			t.Fatal(err)
		}
	}

	_ = viper.ReadInConfig() // A missing default config is allowed.
}

func TestProfileOverridesEnvVar(t *testing.T) {
	profileConfig := `server: https://profile-server.example.com/api
auth-token: profile-token-123
`
	configDir, cleanup := setupTestConfig(t, "prod", profileConfig)
	defer cleanup()

	// Set env vars that should be overridden by profile
	if err := os.Setenv("CONDUCTOR_SERVER_URL", "https://env-server.example.com/api"); err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("CONDUCTOR_AUTH_TOKEN", "env-token-456"); err != nil {
		t.Fatal(err)
	}

	initConfigForTest(t, configDir, "prod")

	got := viper.GetString("server")
	if got != "https://profile-server.example.com/api" {
		t.Errorf("with --profile, server = %q, want profile value %q", got, "https://profile-server.example.com/api")
	}

	gotToken := viper.GetString("auth-token")
	if gotToken != "profile-token-123" {
		t.Errorf("with --profile, auth-token = %q, want profile value %q", gotToken, "profile-token-123")
	}
}

func TestEnvVarUsedWithoutProfile(t *testing.T) {
	configDir := t.TempDir() // no config file needed
	defer func() {
		viper.Reset()
		if err := os.Unsetenv("CONDUCTOR_SERVER_URL"); err != nil {
			t.Fatal(err)
		}
	}()

	// Set env var — should be used when no profile is active
	if err := os.Setenv("CONDUCTOR_SERVER_URL", "https://env-server.example.com/api"); err != nil {
		t.Fatal(err)
	}

	initConfigForTest(t, configDir, "")

	got := viper.GetString("server")
	if got != "https://env-server.example.com/api" {
		t.Errorf("without profile, server = %q, want env value %q", got, "https://env-server.example.com/api")
	}
}

func TestEnvVarUsedWhenNoConfigFile(t *testing.T) {
	configDir := t.TempDir() // empty dir, no config file
	defer func() {
		viper.Reset()
		if err := os.Unsetenv("CONDUCTOR_SERVER_URL"); err != nil {
			t.Fatal(err)
		}
	}()

	if err := os.Setenv("CONDUCTOR_SERVER_URL", "https://env-server.example.com/api"); err != nil {
		t.Fatal(err)
	}

	initConfigForTest(t, configDir, "")

	got := viper.GetString("server")
	if got != "https://env-server.example.com/api" {
		t.Errorf("with no config file, server = %q, want env value %q", got, "https://env-server.example.com/api")
	}
}

func TestProfileConfigUsedWithoutEnvVar(t *testing.T) {
	profileConfig := `server: https://profile-server.example.com/api
auth-token: profile-token-123
`
	configDir, cleanup := setupTestConfig(t, "staging", profileConfig)
	defer cleanup()

	// No env vars set — profile config should be used
	if err := os.Unsetenv("CONDUCTOR_SERVER_URL"); err != nil {
		t.Fatal(err)
	}
	if err := os.Unsetenv("CONDUCTOR_AUTH_TOKEN"); err != nil {
		t.Fatal(err)
	}

	initConfigForTest(t, configDir, "staging")

	got := viper.GetString("server")
	if got != "https://profile-server.example.com/api" {
		t.Errorf("server = %q, want profile value %q", got, "https://profile-server.example.com/api")
	}

	gotToken := viper.GetString("auth-token")
	if gotToken != "profile-token-123" {
		t.Errorf("auth-token = %q, want profile value %q", gotToken, "profile-token-123")
	}
}

func TestAllConfigKeysOverriddenByProfile(t *testing.T) {
	profileConfig := `server: https://profile-server.example.com/api
auth-key: profile-key
auth-secret: profile-secret
auth-token: profile-token
server-type: Enterprise
`
	configDir, cleanup := setupTestConfig(t, "prod", profileConfig)
	defer cleanup()

	// Set ALL env vars
	if err := os.Setenv("CONDUCTOR_SERVER_URL", "https://env-server.example.com/api"); err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("CONDUCTOR_AUTH_TOKEN", "env-token"); err != nil {
		t.Fatal(err)
	}

	initConfigForTest(t, configDir, "prod")

	tests := []struct {
		key  string
		want string
	}{
		{"server", "https://profile-server.example.com/api"},
		{"auth-key", "profile-key"},
		{"auth-secret", "profile-secret"},
		{"auth-token", "profile-token"},
		{"server-type", "Enterprise"},
	}

	for _, tt := range tests {
		got := viper.GetString(tt.key)
		if got != tt.want {
			t.Errorf("with profile, %s = %q, want %q", tt.key, got, tt.want)
		}
	}
}

func TestConductorProfileEnvVarActivatesProfile(t *testing.T) {
	profileConfig := `server: https://profile-server.example.com/api
`
	configDir, cleanup := setupTestConfig(t, "dev", profileConfig)
	defer cleanup()

	// CONDUCTOR_PROFILE env var should activate the profile
	if err := os.Setenv("CONDUCTOR_PROFILE", "dev"); err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("CONDUCTOR_SERVER_URL", "https://env-server.example.com/api"); err != nil {
		t.Fatal(err)
	}

	// Simulate: no --profile flag, but CONDUCTOR_PROFILE is set
	activeProfile := os.Getenv("CONDUCTOR_PROFILE")
	initConfigForTest(t, configDir, activeProfile)

	got := viper.GetString("server")
	if got != "https://profile-server.example.com/api" {
		t.Errorf("with CONDUCTOR_PROFILE env, server = %q, want profile value %q", got, "https://profile-server.example.com/api")
	}
}

func TestNoConfigLoadedWhenNoProfileNoEnv(t *testing.T) {
	configDir := t.TempDir() // empty dir, no config file
	defer func() {
		viper.Reset()
		if err := os.Unsetenv("CONDUCTOR_SERVER_URL"); err != nil {
			t.Fatal(err)
		}
		if err := os.Unsetenv("CONDUCTOR_AUTH_TOKEN"); err != nil {
			t.Fatal(err)
		}
	}()

	if err := os.Unsetenv("CONDUCTOR_SERVER_URL"); err != nil {
		t.Fatal(err)
	}
	if err := os.Unsetenv("CONDUCTOR_AUTH_TOKEN"); err != nil {
		t.Fatal(err)
	}

	initConfigForTest(t, configDir, "")

	got := viper.GetString("server")
	if got != "" {
		t.Errorf("server = %q, want empty (no config loaded without profile)", got)
	}

	gotToken := viper.GetString("auth-token")
	if gotToken != "" {
		t.Errorf("auth-token = %q, want empty (no config loaded without profile)", gotToken)
	}
}
