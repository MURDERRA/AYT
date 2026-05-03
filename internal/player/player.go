package player

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"AYT/m/internal/config"
	"AYT/m/internal/search"
)

// NewMPVCmd подготавливает *exec.Cmd для tea.ExecProcess.
// Stream URLs должны быть уже заполнены в video.VideoStream/AudioStream.
func NewMPVCmd(video search.Result, cfg *config.Config) *exec.Cmd {
	if video.VideoStream == "" {
		return exec.Command("sh", "-c",
			fmt.Sprintf("echo 'AYT: нет stream URL для %q'; sleep 2", video.Title))
	}
	args := buildMPVArgs(video.Title, video.VideoStream, video.AudioStream, cfg)
	return exec.Command("mpv", args...)
}

// PlayPlaylist последовательно воспроизводит видео.
// ВАЖНО: вызывается через tea.ExecProcess — НЕ в обычной горутине.
// Поэтому каждое видео воспроизводится с помощью exec.Command напрямую,
// stdin/stdout унаследованы от процесса (bubbletea уже приостановлен).
func PlayPlaylist(ctx context.Context, videos []search.Result, startIdx int, cfg *config.Config) error {
	for i := startIdx; i < len(videos); i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		video := videos[i]

		// Разрешаем stream URL для текущего видео
		videoStream, audioStream, err := search.StreamURL(ctx, video.URL, cfg.AudioOnly, "", cfg.Browser)
		if err != nil || videoStream == "" {
			continue // пропускаем и идём дальше
		}

		args := buildMPVArgs(video.Title, videoStream, audioStream, cfg)
		cmd := exec.CommandContext(ctx, "mpv", args...)

		// При вызове из tea.ExecProcess терминал уже наш —
		// stdin/stdout/stderr наследуются автоматически.
		// Но на всякий случай явно привязываем к tty.
		if tty, err := os.Open("/dev/tty"); err == nil {
			cmd.Stdin = tty
			defer tty.Close()
		}
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr

		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Ненулевой exit = пользователь нажал q → переходим к следующему
		}
	}
	return nil
}

func buildMPVArgs(title, videoURL, audioURL string, cfg *config.Config) []string {
	args := []string{
		fmt.Sprintf("--title=%s", title),
		"--really-quiet",
	}

	if cfg.AudioOnly {
		args = append(args, "--no-video")
	} else if cfg.WindowMode {
		// Отдельное окно — mpv создаёт свой GUI-контекст, не трогает терминал.
		// Это единственный надёжный режим без зависания TUI.
		// --vo=kitty/--vo=tct оставляют мусор в буфере терминала при выходе.
		// Nothing to add — mpv по умолчанию откроет окно.
	} else {
		// Инлайн-режим: используем --vo=tct (TrueColor Terminal) вместо kitty.
		// tct безопаснее kitty: при выходе не оставляет незакрытых escape-сессий.
		args = append(args, "--vo=tct")
	}

	if audioURL != "" {
		args = append(args, "--audio-file="+audioURL)
	}
	args = append(args, cfg.MPVArgs...)
	args = append(args, videoURL)
	return args
}
