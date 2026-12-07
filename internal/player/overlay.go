package player

import (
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
	args := buildMPVArgs(MPVArgsOptions{
		Title:         video.Title,
		VideoURL:      video.VideoStream,
		AudioURL:      video.AudioStream,
		AudioOnly:     cfg.AudioOnly,
		WindowMode:    cfg.WindowMode,
		MPVArgs:       cfg.MPVArgs,
		IPCServer:     MPVSockPath(),
		LogFile:       filepath.Join("logs", "mpv.log"),
		InputTerminal: true,
		Terminal:      true,
	})
	return exec.Command("mpv", args...)
}

// PlaylistOverlayCmd — то же, но для плейлиста URL-ов через ytdl.
func PlaylistOverlayCmd(cfg *config.Config, quality config.Quality, urls []string) *exec.Cmd {
	format := quality.Format
	if cfg.AudioOnly {
		format = "bestaudio[ext=m4a]/bestaudio/best"
	}
	args := buildMPVArgs(MPVArgsOptions{
		Title:         "Плейлист",
		URLs:          urls,
		Format:        format,
		UseYTDL:       true,
		AudioOnly:     cfg.AudioOnly,
		WindowMode:    cfg.WindowMode,
		Browser:       cfg.Browser,
		MPVArgs:       cfg.MPVArgs,
		IPCServer:     MPVSockPath(),
		LogFile:       filepath.Join("logs", "mpv.log"),
		InputTerminal: true,
		Terminal:      true,
	})
	return exec.Command("mpv", args...)
}
