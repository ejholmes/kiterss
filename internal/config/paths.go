package config

import (
	"os"
	"path/filepath"
)

// ConfigPath returns the path to the config file (~/.config/kiterss/urls).
func ConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "kiterss", "urls"), nil
}

// DBPath returns the path to the database file (~/.local/share/kiterss/kite.db).
func DBPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "kiterss", "kite.db"), nil
}

// EnsureDirs creates the necessary directories for config and data files.
func EnsureDirs() error {
	configPath, err := ConfigPath()
	if err != nil {
		return err
	}
	dbPath, err := DBPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return err
	}
	return os.MkdirAll(filepath.Dir(dbPath), 0755)
}
