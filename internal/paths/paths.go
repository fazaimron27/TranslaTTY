// Package paths resolves the XDG-aware locations TranslaTTY keeps its config
// file and SQLite database in.
//
// Every function reads the environment on each call, so callers that change
// $XDG_CONFIG_HOME at runtime (tests, mostly) see the new value immediately.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
)

// appName is the directory name used beneath the XDG config root.
const appName = "TranslaTTY"

// File names inside the config directory.
const (
	configFileName = "config.env"
	dbFileName     = "translattey.db"
)

// dirPerm is the mode used when creating the config directory.
const dirPerm = os.FileMode(0o755)

// ConfigDir returns the directory TranslaTTY keeps its files in.
//
// It honours $XDG_CONFIG_HOME when that variable is set to an absolute path,
// and falls back to ~/.config/TranslaTTY otherwise. An error is returned only
// when the fallback cannot resolve the home directory.
func ConfigDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(xdg) {
		return filepath.Join(xdg, appName), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for config path: %w", err)
	}
	return filepath.Join(home, ".config", appName), nil
}

// ConfigFile returns the path of the env-style config file, which lives in
// the config directory.
func ConfigFile() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFileName), nil
}

// DBFile returns the path of the SQLite database, which lives in the config
// directory.
func DBFile() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, dbFileName), nil
}

// EnsureConfigDir creates the config directory if it does not already exist,
// including any missing parent directories. It is safe to call repeatedly.
func EnsureConfigDir() error {
	dir, err := ConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}
	return nil
}
