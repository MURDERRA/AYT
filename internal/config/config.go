package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Quality — пресеты качества видео.
type Quality struct {
	Label   string // отображается в UI: "1080p HD", "720p", etc.
	Format  string // yt-dlp format string
	Bitrate int    // примерный битрейт в Кб/с для визуального различия (0 = неизвестно)
}

// Qualities — список доступных пресетов.
var Qualities = []Quality{
	{"Авто (лучшее)", "bestvideo+bestaudio/best", 0},
	{"4K  (2160p)", "bestvideo[height<=2160]+bestaudio/best", 25000},
	{"2K  (1440p)", "bestvideo[height<=1440]+bestaudio/best", 12000},
	{"HD  (1080p)", "bestvideo[height<=1080][ext=mp4]+bestaudio[ext=m4a]/bestvideo[height<=1080]+bestaudio/best", 6000},
	{"HD  (720p)", "bestvideo[height<=720][ext=mp4]+bestaudio[ext=m4a]/bestvideo[height<=720]+bestaudio/best", 3000},
	{"SD  (480p)", "bestvideo[height<=480]+bestaudio/best", 1500},
	{"SD  (360p)", "bestvideo[height<=360]+bestaudio/best", 800},
	{"Только аудио", "bestaudio[ext=m4a]/bestaudio/best", 160},
}

type Config struct {
	Browser       string   `yaml:"browser"`
	Player        string   `yaml:"player"`
	AudioOnly     bool     `yaml:"audio_only"`
	KittyGraphics bool     `yaml:"kitty_graphics"`
	WindowMode    bool     `yaml:"window_mode"`
	CookiesDir    string   `yaml:"cookies_dir"`
	MaxResults    int      `yaml:"max_results"`
	MPVArgs       []string `yaml:"mpv_args"`
	QualityIdx    int      `yaml:"quality_idx"` // индекс в Qualities
}

func Default() *Config {
	return &Config{
		Browser:       "firefox",
		Player:        "mpv",
		AudioOnly:     false,
		KittyGraphics: false,
		WindowMode:    true,
		MaxResults:    50,
		MPVArgs:       []string{},
		QualityIdx:    0, // Авто по умолчанию
	}
}

func (c *Config) CurrentQuality() Quality {
	if c.QualityIdx < 0 || c.QualityIdx >= len(Qualities) {
		return Qualities[0]
	}
	if c.AudioOnly {
		return Qualities[len(Qualities)-1]
	}
	return Qualities[c.QualityIdx]
}

func Load() (*Config, error) {
	cfg := Default()
	dir, err := os.UserConfigDir()
	if err != nil {
		return cfg, nil
	}
	path := filepath.Join(dir, "ytc", "config.yaml")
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
		cfg.CookiesDir = filepath.Join(cacheDir, "ytc", "cookies")
	}
	return cfg, nil
}

func Save(cfg *Config) error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	cfgDir := filepath.Join(dir, "ytc")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		return err
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(cfgDir, "config.yaml"), data, 0o644)
}
