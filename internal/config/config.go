package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Browser       string   `yaml:"browser"`
	Player        string   `yaml:"player"`
	AudioOnly     bool     `yaml:"audio_only"`
	KittyGraphics bool     `yaml:"kitty_graphics"`
	SixelGraphics bool     `yaml:"sixel_graphics"`
	WindowMode    bool     `yaml:"window_mode"`
	CookiesDir    string   `yaml:"cookies_dir"`
	MaxResults    int      `yaml:"max_results"`
	MPVArgs       []string `yaml:"mpv_args"`
}

func Default() *Config {
	return &Config{
		Browser:       "firefox",
		Player:        "mpv",
		AudioOnly:     false,
		KittyGraphics: false,
		SixelGraphics: true,
		WindowMode:    true,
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
