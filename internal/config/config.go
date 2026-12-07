// Package config reads settings from env vars and the user's config file.
//
// Each value is looked up in the environment first, then in
// <user config dir>/linkedin-mcp/config.json. On Linux that is
// ~/.config/linkedin-mcp/config.json.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

const (
	// EnvClientID and EnvClientSecret name the environment variables that
	// override the config file.
	EnvClientID     = "LINKEDIN_CLIENT_ID"
	EnvClientSecret = "LINKEDIN_CLIENT_SECRET"

	// EnvRedirectPort overrides the port login listens on for LinkedIn's
	// redirect. Change it when something else already uses the default.
	EnvRedirectPort = "LINKEDIN_REDIRECT_PORT"

	// DefaultRedirectPort is used when no port is configured.
	DefaultRedirectPort = 8765

	appDir   = "linkedin-mcp"
	fileName = "config.json"
)

// Config holds the credentials of the user's own LinkedIn developer app.
type Config struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`

	// RedirectPort is optional. Zero means DefaultRedirectPort. Read it
	// through Port.
	RedirectPort int `json:"redirect_port,omitempty"`
}

// Port returns the port login listens on for LinkedIn's redirect. The
// LinkedIn app must list http://localhost:<port>/callback as an authorized
// redirect URL.
func (c Config) Port() int {
	if c.RedirectPort == 0 {
		return DefaultRedirectPort
	}
	return c.RedirectPort
}

// Dir returns the folder that holds config.json and other local state.
// It uses os.UserConfigDir so it works on Linux, macOS, and Windows.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find user config dir: %w", err)
	}
	return filepath.Join(base, appDir), nil
}

// Path returns the full path of the config file.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, fileName), nil
}

// Load reads the config from the environment and the config file.
// It returns an error naming the first value that is missing from both.
func Load() (Config, error) {
	path, err := Path()
	if err != nil {
		return Config{}, err
	}
	return load(os.Getenv, path)
}

// load is Load with its inputs passed in, so tests can supply their own.
func load(getenv func(string) string, path string) (Config, error) {
	cfg, err := readFile(path)
	if err != nil {
		return Config{}, err
	}

	if v := getenv(EnvClientID); v != "" {
		cfg.ClientID = v
	}
	if v := getenv(EnvClientSecret); v != "" {
		cfg.ClientSecret = v
	}

	if v := getenv(EnvRedirectPort); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil {
			return Config{}, fmt.Errorf("%s is %q, which is not a number", EnvRedirectPort, v)
		}
		cfg.RedirectPort = port
	}
	// Ports below 1024 need admin rights, so they are not allowed.
	if cfg.RedirectPort != 0 && (cfg.RedirectPort < 1024 || cfg.RedirectPort > 65535) {
		return Config{}, fmt.Errorf("redirect port %d is out of range: use a number from 1024 to 65535", cfg.RedirectPort)
	}

	if cfg.ClientID == "" {
		return Config{}, missing(EnvClientID, "client_id", path)
	}
	if cfg.ClientSecret == "" {
		return Config{}, missing(EnvClientSecret, "client_secret", path)
	}
	return cfg, nil
}

// readFile parses the config file. A file that does not exist is not an
// error: the values may all come from the environment.
func readFile(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("read config file: %w", err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parse config file %s: %w", path, err)
	}
	return cfg, nil
}

func missing(env, key, path string) error {
	return fmt.Errorf("%s is not set: export it or add %q to %s", env, key, path)
}
