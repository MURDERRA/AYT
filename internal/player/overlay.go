package player

import (
	"fmt"
	"os/exec"
	"path/filepath"

	"ytc/internal/config"
	"ytc/internal/search"
)

// NewMPVOverlayCmd запускает mpv в отдельном окне без захвата терминала.
// В отличие от NewMPVCmd (который идёт через tea.ExecProcess),
// эту команду нужно запускать через cmd.Start() — TUI продолжает работать.
func NewMPVOverlayCmd(video search.Result, cfg *config.Config) *exec.Cmd {
	if video.VideoStream == "" {
		return nil
	}
	args := []string{
		fmt.Sprintf("--title=%s", video.Title),
		"--really-quiet",
		"--input-ipc-server=" + MPVSockPath(),
		// Логи mpv пишем в папку logs/
		"--log-file=" + filepath.Join("logs", "mpv.log"),
		// Явно отключаем terminal input/output — терминал остаётся за TUI
		"--input-terminal=no",
		"--terminal=no",
	}
	if cfg.AudioOnly {
		args = append(args, "--no-video")
	}
	// Не используем --vo=tct/kitty — mpv открывает своё окно (X11/Wayland)
	if video.AudioStream != "" {
		args = append(args, "--audio-file="+video.AudioStream)
	}
	args = append(args, cfg.MPVArgs...)
	args = append(args, video.VideoStream)
	return exec.Command("mpv", args...)
}

// PlaylistOverlayCmd — то же, но для плейлиста URL-ов через ytdl.
func PlaylistOverlayCmd(cfg *config.Config, quality config.Quality, urls []string) *exec.Cmd {
	format := quality.Format
	if cfg.AudioOnly {
		format = "bestaudio[ext=m4a]/bestaudio/best"
	}
	args := []string{
		"--really-quiet",
		"--ytdl",
		"--ytdl-format=" + format,
		"--input-ipc-server=" + MPVSockPath(),
		// Логи mpv пишем в папку logs/
		"--log-file=" + filepath.Join("logs", "mpv.log"),
		"--input-terminal=no",
		"--terminal=no",
	}
	if cfg.AudioOnly {
		args = append(args, "--no-video")
	}
	if cfg.Browser != "" {
		args = append(args, "--ytdl-raw-options-append=cookies-from-browser="+cfg.Browser)
	}
	args = append(args, cfg.MPVArgs...)
	args = append(args, urls...)
	return exec.Command("mpv", args...)
}
