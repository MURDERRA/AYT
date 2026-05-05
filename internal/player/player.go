package player

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"AYT/m/internal/config"
	"AYT/m/internal/search"
)

// NewMPVCmd prepares *exec.Cmd for tea.ExecProcess.
// Stream URLs must already be filled in video.VideoStream/AudioStream.
func NewMPVCmd(video search.Result, cfg *config.Config) *exec.Cmd {
	if video.VideoStream == "" {
		return exec.Command("sh", "-c",
			fmt.Sprintf("echo 'AYT: no stream URL for %q'; sleep 2", video.Title))
	}
	args := buildMPVArgs(video.Title, video.VideoStream, video.AudioStream, cfg)
	return exec.Command("mpv", args...)
}

// PlayPlaylist plays videos sequentially.
// IMPORTANT: called via tea.ExecProcess — NOT in a regular goroutine.
// Therefore each video is played via exec.Command directly,
// stdin/stdout are inherited from the process (bubbletea is already suspended).
func PlayPlaylist(ctx context.Context, videos []search.Result, startIdx int, cfg *config.Config) error {
	for i := startIdx; i < len(videos); i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		video := videos[i]

		// Resolve stream URL for current video
		videoStream, audioStream, err := search.StreamURL(ctx, video.URL, cfg.AudioOnly, "", cfg.Browser)
		if err != nil || videoStream == "" {
			continue // skip and move on
		}

		args := buildMPVArgs(video.Title, videoStream, audioStream, cfg)
		cmd := exec.CommandContext(ctx, "mpv", args...)

		// When called from tea.ExecProcess, terminal is already ours —
		// stdin/stdout/stderr are inherited automatically.
		// But just to be safe, explicitly bind to tty.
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
			// Non-zero exit = user pressed q → move to next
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
		// Separate window — mpv creates its own GUI context, doesn't touch terminal.
		// This is the only reliable mode without TUI hang.
		// --vo=kitty/--vo=tct leave trash in terminal buffer on exit.
		// Nothing to add — mpv will open a window by default.
	} else {
		// Inline mode: use --vo=tct (TrueColor Terminal) instead of kitty.
		// tct is safer than kitty: doesn't leave unclosed escape sessions on exit.
		args = append(args, "--vo=tct")
	}

	if audioURL != "" {
		args = append(args, "--audio-file="+audioURL)
	}
	args = append(args, cfg.MPVArgs...)
	args = append(args, videoURL)
	return args
}
