// Package config stores the server and sign-in between runs.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Config struct {
	ServerURL string `json:"server_url"`
	Token     string `json:"token"`
	Username  string `json:"username,omitempty"`
	// ClientDeviceID lets RomM recognise this handheld when it pairs again,
	// so a re-pair updates its device entry instead of adding another.
	ClientDeviceID string `json:"client_device_id,omitempty"`
	// DeviceID is RomM's id for this handheld, from pairing. Save sync names
	// it, so a sign-in made with a pairing code (no device) cannot sync.
	DeviceID string `json:"device_id,omitempty"`
	// PlatformDirs maps a RomM platform slug to a folder name under the roms
	// path, for systems the built-in table does not cover.
	PlatformDirs map[string]string `json:"platform_dirs,omitempty"`
	// BoxArt saves each downloaded game's cover where Bloom's lists show it.
	BoxArt bool `json:"box_art,omitempty"`
}

func (c Config) SignedIn() bool {
	return c.ServerURL != "" && c.Token != ""
}

// Load returns an empty config when none has been saved yet.
func Load(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal(data, &cfg)
	return cfg, err
}

// Save writes through a temporary file, so a power cut mid-write leaves the
// old sign-in rather than an empty file.
func Save(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	file, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
