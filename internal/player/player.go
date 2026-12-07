package player

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"ytc/internal/config"
	"ytc/internal/search"
)

// MPVSockPath возвращает путь к IPC сокету для данного видео.
func MPVSockPath() string {
	return fmt.Sprintf("%s/ytc-mpv.sock", os.TempDir())
}

// MPVArgsOptions — параметры для построения аргументов mpv.
type MPVArgsOptions struct {
	Title         string
	VideoURL      string   // прямой URL видео (для single video)
	AudioURL      string   // прямой URL аудио (для single video)
	URLs          []string // список URL (для плейлиста)
	Format        string   // ytdl-format (для плейлиста)
	UseYTDL       bool     // использовать встроенный ytdl_hook
	AudioOnly     bool
	WindowMode    bool
	Browser       string
	MPVArgs       []string
	IPCServer     string
	LogFile       string
	InputTerminal bool
	Terminal      bool
}

// buildMPVArgs собирает аргументы для mpv на основе опций.
// Единый источник для всех путей: single video (ExecProcess), overlay, playlist.
func buildMPVArgs(opts MPVArgsOptions) []string {
	args := []string{
		fmt.Sprintf("--title=%s", opts.Title),
		"--really-quiet",
		"--input-ipc-server=" + opts.IPCServer,
	}

	if opts.LogFile != "" {
		args = append(args, "--log-file="+opts.LogFile)
	}

	if opts.InputTerminal {
		args = append(args, "--input-terminal=no")
	}
	if opts.Terminal {
		args = append(args, "--terminal=no")
	}

	if opts.AudioOnly {
		args = append(args, "--no-video")
	} else if !opts.WindowMode && !opts.UseYTDL {
		// Для single video без ytdl используем tct
		args = append(args, "--vo=tct")
	}

	if opts.UseYTDL {
		args = append(args, "--ytdl")
		if opts.Format != "" {
			args = append(args, "--ytdl-format="+opts.Format)
		}
		if opts.Browser != "" {
			args = append(args, "--ytdl-raw-options-append=cookies-from-browser="+opts.Browser)
		}
		args = append(args, opts.URLs...)
	} else {
		// Single video with pre-resolved streams
		if opts.AudioURL != "" {
			args = append(args, "--audio-file="+opts.AudioURL)
		}
		args = append(args, opts.VideoURL)
	}

	args = append(args, opts.MPVArgs...)
	return args
}

// NewMPVCmd подготавливает *exec.Cmd для tea.ExecProcess.
// Stream URLs должны быть заполнены в video.VideoStream/AudioStream.
func NewMPVCmd(video search.Result, cfg *config.Config) *exec.Cmd {
	if video.VideoStream == "" {
		return exec.Command("sh", "-c",
			fmt.Sprintf("echo 'ytc: нет stream URL для %q'; sleep 2", video.Title))
	}
	args := buildMPVArgs(MPVArgsOptions{
		Title:      video.Title,
		VideoURL:   video.VideoStream,
		AudioURL:   video.AudioStream,
		AudioOnly:  cfg.AudioOnly,
		WindowMode: cfg.WindowMode,
		MPVArgs:    cfg.MPVArgs,
		IPCServer:  MPVSockPath(),
		LogFile:    filepath.Join("logs", "mpv.log"),
	})
	return exec.Command("mpv", args...)
}

// PlaylistArgs строит аргументы mpv для воспроизведения плейлиста.
// mpv использует встроенный ytdl-хук для резолвинга URL.
func PlaylistArgs(cfg *config.Config, quality config.Quality, urls []string) []string {
	format := quality.Format
	if cfg.AudioOnly {
		format = "bestaudio[ext=m4a]/bestaudio/best"
	}
	args := buildMPVArgs(MPVArgsOptions{
		Title:      "Плейлист",
		URLs:       urls,
		Format:     format,
		UseYTDL:    true,
		AudioOnly:  cfg.AudioOnly,
		WindowMode: cfg.WindowMode,
		Browser:    cfg.Browser,
		MPVArgs:    cfg.MPVArgs,
		IPCServer:  MPVSockPath(),
	})
	return args
}
