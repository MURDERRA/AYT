package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Browser      string   `yaml:"browser"`       // "firefox", "chrome", "firefox-beta", "chrome-dev", etc.
	Player       string   `yaml:"player"`        // "mpv"
	AudioOnly    bool     `yaml:"audio_only"`
	KittyGraphics bool    `yaml:"kitty_graphics"` // use kitty protocol for thumbnails
	WindowMode   bool     `yaml:"window_mode"`   // true = separate window, false = inline in terminal
	CookiesDir   string   `yaml:"cookies_dir"`   // dir to store temp cookie files
	MaxResults   int      `yaml:"max_results"`
	MPVArgs      []string `yaml:"mpv_args"`
}

func Default() *Config {
	return &Config{
		Browser:       "firefox",
		Player:        "mpv",
		AudioOnly:     false,
		KittyGraphics: true,
		WindowMode:    true, // default to separate window
		MaxResults:    20,
		MPVArgs:       []string{},
	}
}

func Load() (*Config, error) {
	cfg := Default()

	dir, err := os.UserConfigDir()
	if err != nil {
		return cfg, nil
	}

	path := filepath.Join(dir, "ayt", "config.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, fmt.Errorf("reading config: %w", err)
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}

	if cfg.CookiesDir == "" {
		cacheDir, _ := os.UserCacheDir()
		cfg.CookiesDir = filepath.Join(cacheDir, "ayt", "cookies")
	}

	return cfg, nil
}

func Save(cfg *Config) error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	cfgDir := filepath.Join(dir, "ayt")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(cfgDir, "config.yaml"), data, 0o644)
}
