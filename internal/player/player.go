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

// NewMPVCmd подготавливает *exec.Cmd для tea.ExecProcess.
// Stream URLs должны быть заполнены в video.VideoStream/AudioStream.
func NewMPVCmd(video search.Result, cfg *config.Config) *exec.Cmd {
	if video.VideoStream == "" {
		return exec.Command("sh", "-c",
			fmt.Sprintf("echo 'ytc: нет stream URL для %q'; sleep 2", video.Title))
	}
	args := buildMPVArgs(video.Title, video.VideoStream, video.AudioStream, cfg)
	return exec.Command("mpv", args...)
}

// buildMPVArgs собирает аргументы для mpv, включая IPC сокет.
func buildMPVArgs(title, videoURL, audioURL string, cfg *config.Config) []string {
	args := []string{
		fmt.Sprintf("--title=%s", title),
		"--really-quiet",
		// IPC сокет для смены качества на лету
		"--input-ipc-server=" + MPVSockPath(),
		// Логи mpv пишем в папку logs/
		"--log-file=" + filepath.Join("logs", "mpv.log"),
	}

	if cfg.AudioOnly {
		args = append(args, "--no-video")
	} else if !cfg.WindowMode {
		args = append(args, "--vo=tct")
	}

	if audioURL != "" {
		args = append(args, "--audio-file="+audioURL)
	}

	args = append(args, cfg.MPVArgs...)
	args = append(args, videoURL)
	return args
}

// PlaylistArgs строит аргументы mpv для воспроизведения плейлиста.
// mpv использует встроенный ytdl-хук для резолвинга URL.
func PlaylistArgs(cfg *config.Config, quality config.Quality, urls []string) []string {
	format := quality.Format
	if cfg.AudioOnly {
		format = "bestaudio[ext=m4a]/bestaudio/best"
	}

	args := []string{
		"--really-quiet",
		"--ytdl",
		"--ytdl-format=" + format,
		"--input-ipc-server=" + MPVSockPath(),
	}

	if cfg.AudioOnly {
		args = append(args, "--no-video")
	} else if !cfg.WindowMode {
		args = append(args, "--vo=tct")
	}

	if cfg.Browser != "" {
		args = append(args, "--ytdl-raw-options-append=cookies-from-browser="+cfg.Browser)
	}

	args = append(args, cfg.MPVArgs...)
	args = append(args, urls...)
	return args
}
