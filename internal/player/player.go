package player

import (
	"context"
	"fmt"
	"os/exec"

	"AYT/m/internal/config"
	"AYT/m/internal/search"
)

// NewMPVCmd подготавливает *exec.Cmd для воспроизведения одного видео.
// Используется с tea.Exec — bubbletea приостанавливает TUI, запускает команду,
// затем восстанавливает TUI.
func NewMPVCmd(video search.Result, cfg *config.Config) *exec.Cmd {
	// Получаем прямой stream URL, используя куки из браузера
	ctx := context.Background()
	videoURL, audioURL, err := search.StreamURL(ctx, video.URL, cfg.AudioOnly, "", cfg.Browser)
	if err != nil || videoURL == "" {
		// Возвращаем заглушку-команду, которая выведет ошибку
		return exec.Command("sh", "-c",
			fmt.Sprintf("echo 'AYT: не удалось получить stream URL: %v'; sleep 2", err))
	}

	args := buildMPVArgs(video.Title, videoURL, audioURL, cfg)
	return exec.Command("mpv", args...)
}

// PlayPlaylist последовательно воспроизводит видео из плейлиста начиная с startIdx.
// Используется как обычная блокирующая функция (не через tea.Exec).
func PlayPlaylist(ctx context.Context, videos []search.Result, startIdx int, cfg *config.Config) error {
	for i := startIdx; i < len(videos); i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// Получаем прямой stream URL, используя куки из браузера
		videoURL, audioURL, err := search.StreamURL(ctx, videos[i].URL, cfg.AudioOnly, "", cfg.Browser)

		if err != nil || videoURL == "" {
			// Пропускаем недоступное видео и идём дальше
			continue
		}

		args := buildMPVArgs(videos[i].Title, videoURL, audioURL, cfg)
		cmd := exec.CommandContext(ctx, "mpv", args...)
		// mpv получает /dev/tty напрямую: он работает поверх нашего suspended TUI
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Ненулевой exit (пользователь нажал q в mpv) — переходим к следующему
		}
	}
	return nil
}



// Если включён режим окна, мы не используем --vo=kitty (который для терминала).
// Если окно отключено и включена графика kitty, то используем --vo=kitty.
func buildMPVArgs(title, videoURL, audioURL string, cfg *config.Config) []string {
	args := []string{
		fmt.Sprintf("--title=%s", title),
		"--really-quiet",
	}

	if cfg.AudioOnly {
		args = append(args, "--no-video")
	} else if !cfg.WindowMode && cfg.KittyGraphics {
		args = append(args, "--vo=kitty")
	}

	// Если есть отдельный аудио-поток (DASH), передаём его через --audio-file
	if audioURL != "" {
		args = append(args, "--audio-file="+audioURL)
	}

	args = append(args, cfg.MPVArgs...)
	args = append(args, videoURL)
	return args
}
