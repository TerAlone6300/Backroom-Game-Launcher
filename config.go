package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Config struct {
	Language   string   `json:"language"`
	MemoryMB   int      `json:"memoryMB"`
	JvmArgs    []string `json:"jvmArgs"`
	JavaPath   string   `json:"javaPath"`
	JarPath    string   `json:"jarPath"`
	JarTag     string   `json:"jarTag"`
	ServerPort int      `json:"serverPort"`
	Repo       string   `json:"repo"`
	Host       string   `json:"host"`
}

func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".backrooms-game-launcher")
	legacyDir := filepath.Join(home, ".backrooms-launcher")
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		if _, legacyErr := os.Stat(legacyDir); legacyErr == nil {
			if err := os.Rename(legacyDir, dir); err != nil {
				return "", fmt.Errorf("migrate launcher data: %w", err)
			}
		}
	}
	for _, sub := range []string{"", "logs", "runtime", "game"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func configPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func defaultConfig() Config {
	return Config{
		Language:   "vi",
		MemoryMB:   2048,
		JvmArgs:    []string{"-XX:+UseG1GC"},
		ServerPort: 7777,
		Repo:       "TerAlone6300/Backroom",
	}
}

func loadConfig() (Config, error) {
	cfg := defaultConfig()
	p, err := configPath()
	if err != nil {
		return cfg, err
	}
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return cfg, saveConfig(cfg)
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	return sanitize(cfg), nil
}

func saveConfig(cfg Config) error {
	cfg = sanitize(cfg)
	p, err := configPath()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func sanitize(cfg Config) Config {
	d := defaultConfig()
	if cfg.Language != "en" && cfg.Language != "vi" {
		cfg.Language = d.Language
	}
	if cfg.MemoryMB < 512 {
		cfg.MemoryMB = 512
	}
	if cfg.MemoryMB > 16384 {
		cfg.MemoryMB = 16384
	}
	if cfg.ServerPort < 1 || cfg.ServerPort > 65535 {
		cfg.ServerPort = d.ServerPort
	}
	if cfg.Repo == "" {
		cfg.Repo = d.Repo
	}
	if cfg.JvmArgs == nil {
		cfg.JvmArgs = d.JvmArgs
	}
	return cfg
}
