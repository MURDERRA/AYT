package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ytc/internal/config"
	"ytc/internal/mpvipc"
	"ytc/internal/player"
	"ytc/internal/search"
	"ytc/internal/ytapi"
)

// ── Player state ──────────────────────────────────────────────────────────────

type playerOverlayState struct {
	Title      string
	VideoID    string // для лайков/дизлайков/комментариев
	ThumbArt   string // кешированное ASCII/Sixel превью
	Paused     bool
	Pos        float64 // секунды
	Duration   float64 // секунды
	Speed      float64
	BitRate    float64 // кбит/с
	Width      int
	Height     int
	Ready      bool
	Likes      int64
	Dislikes   int64
	LikeStatus string // "liked", "disliked", ""
	LikeMsg    string // краткое сообщение о результате
}

// ── Messages ──────────────────────────────────────────────────────────────────

type playerReadyMsg struct {
	client *mpvipc.Client
}

type playerTickMsg struct {
	state playerOverlayState
	done  bool // mpv завершился
}

// ── Commands ──────────────────────────────────────────────────────────────────

// cmdWaitForMPVReady ждёт появления IPC-сокета (mpv запускается ~0.5-2с).
func cmdWaitForMPVReady() tea.Cmd {
	return func() tea.Msg {
		sockPath := player.MPVSockPath()
		for i := 0; i < 30; i++ { // до 6 секунд
			time.Sleep(200 * time.Millisecond)
			cl := mpvipc.TryOpen(sockPath)
			if cl != nil {
				if cl.IsAlive() {
					return playerReadyMsg{client: cl}
				}
				cl.Close()
			}
		}
		// Не удалось подключиться — считаем завершением
		return playerTickMsg{done: true}
	}
}

// cmdPlayerTick опрашивает IPC каждые 500мс и возвращает состояние плеера.
// Различает два случая ошибки:
//   - соединение потеряно (mpv вышел) → done: true
//   - свойство недоступно (видео ещё грузится) → возвращаем prev, ждём ещё
func cmdPlayerTick(cl *mpvipc.Client, prev playerOverlayState) tea.Cmd {
	return func() tea.Msg {
		time.Sleep(500 * time.Millisecond)

		if cl == nil {
			return playerTickMsg{done: true}
		}

		// Сначала проверяем жив ли mpv через pid — это надёжнее чем time-pos.
		// Если pid недоступен → mpv вышел.
		if _, err := cl.GetProperty("pid"); err != nil {
			return playerTickMsg{done: true}
		}

		// time-pos может быть недоступен пока видео ещё буферизуется.
		// Это нормально — возвращаем прежнее состояние и ждём следующего тика.
		pos, err := cl.GetFloat64("time-pos")
		if err != nil {
			// mpv жив, но видео ещё не загружено — ждём
			return playerTickMsg{state: prev}
		}

		st := playerOverlayState{
			Title:    prev.Title,
			ThumbArt: prev.ThumbArt,
			Pos:      pos,
			Ready:    true,
		}
		st.Duration, _ = cl.GetFloat64("duration")
		st.Paused, _ = cl.GetBool("pause")
		st.Speed, _ = cl.GetFloat64("speed")
		if st.Speed == 0 {
			st.Speed = 1.0
		}

		// Битрейт: сумма видео + аудио, конвертируем бит/с → кбит/с
		vbr, _ := cl.GetFloat64("video-bitrate")
		abr, _ := cl.GetFloat64("audio-bitrate")
		st.BitRate = (vbr + abr) / 1000

		// Разрешение видео
		if wv, err2 := cl.GetProperty("video-params/w"); err2 == nil {
			if w, ok := wv.(float64); ok {
				st.Width = int(w)
			}
		}
		if hv, err2 := cl.GetProperty("video-params/h"); err2 == nil {
			if h, ok := hv.(float64); ok {
				st.Height = int(h)
			}
		}

		return playerTickMsg{state: st}
	}
}

// ── Update handler ────────────────────────────────────────────────────────────

func (m model) updatePlayer(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.quitMPV()
		return m, tea.Quit

	case "esc":
		// Закрываем mpv и возвращаемся в TUI
		m.quitMPV()
		m.mode = m.prevMode
		if m.mode == modeSearch {
			return m, m.input.Focus()
		}
		return m, nil

	case " ":
		// Пауза / продолжить
		if m.mpvClient != nil {
			m.mpvClient.TogglePause()
			m.playerSt.Paused = !m.playerSt.Paused
		}

	case "q":
		m.qualityCursor = m.cfg.QualityIdx
		m.prevMode = modePlayer
		m.mode = modeQuality

	case "l", "L":
		if m.playerSt.VideoID != "" {
			m.playerSt.LikeMsg = "👍 отправляем..."
			return m, tea.Batch(
				cmdSendLike(m.playerSt.VideoID, m.cfg.Browser, ytapi.ActionLike),
			)
		}

	case "d", "D":
		if m.playerSt.VideoID != "" {
			m.playerSt.LikeMsg = "👎 отправляем..."
			return m, tea.Batch(
				cmdSendLike(m.playerSt.VideoID, m.cfg.Browser, ytapi.ActionDislike),
			)
		}

	case "c", "C":
		if m.playerSt.VideoID != "" {
			m.mode = modeComments
			if len(m.comments.comments) == 0 || m.comments.videoID != m.playerSt.VideoID {
				m.comments.videoID = m.playerSt.VideoID
				m.comments.loading = true
				m.comments.err = ""
				m.comments.cursor = 0
				return m, cmdFetchComments(m.playerSt.VideoID, m.cfg.Browser)
			}
		}
	}
	return m, nil
}

// quitMPV посылает quit через IPC и убивает процесс как fallback.
func (m *model) quitMPV() {
	if m.mpvClient != nil {
		m.mpvClient.Quit()
		m.mpvClient.Close()
		m.mpvClient = nil
	}
	if m.mpvCmd != nil && m.mpvCmd.Process != nil {
		m.mpvCmd.Process.Kill()
		m.mpvCmd.Wait()
		m.mpvCmd = nil
	}
}

// ── View ──────────────────────────────────────────────────────────────────────

func (m model) viewPlayer() string {
	st := m.playerSt

	var b strings.Builder

	// ── Статус ────────────────────────────────────────────────────────────────
	statusIcon := lipgloss.NewStyle().Foreground(okC).Render("▶")
	if st.Paused {
		statusIcon = dimStyle.Render("⏸")
	}
	if !st.Ready {
		statusIcon = m.spinner.View()
	}

	title := truncateRunes(st.Title, m.width-8)
	b.WriteString(statusIcon + "  " + titleStyle.Render(title) + "\n\n")

	// ── Превью ────────────────────────────────────────────────────────────────
	if st.ThumbArt != "" && !strings.HasPrefix(st.ThumbArt, "ERR:") {
		b.WriteString(st.ThumbArt + "\n")
	}

	// ── Progress bar ──────────────────────────────────────────────────────────
	posStr := formatDur(st.Pos)
	durStr := formatDur(st.Duration)

	barTotalW := m.width - len(posStr) - len(durStr) - 6
	if barTotalW < 10 {
		barTotalW = 10
	}

	var pct float64
	if st.Duration > 0 {
		pct = math.Min(1.0, st.Pos/st.Duration)
	}
	filled := int(pct * float64(barTotalW))

	filledBar := lipgloss.NewStyle().Foreground(highlight).Render(strings.Repeat("█", filled))
	emptyBar := dimStyle.Render(strings.Repeat("░", barTotalW-filled))

	b.WriteString(
		lipgloss.NewStyle().Foreground(okC).Render(posStr) +
			" [" + filledBar + emptyBar + "] " +
			dimStyle.Render(durStr) + "\n\n",
	)

	// ── Лайки/дизлайки ───────────────────────────────────────────────────────
	voteLine := ""
	if st.Likes > 0 || st.Dislikes > 0 {
		likeStr := lipgloss.NewStyle().Foreground(okC).Render("👍 " + ytapi.FormatCount(st.Likes))
		dislikeStr := ""
		if st.Dislikes > 0 {
			dislikeStr = "  " + dimStyle.Render("👎 "+ytapi.FormatCount(st.Dislikes))
		}
		statusStr := ""
		if st.LikeStatus == "liked" {
			statusStr = "  " + lipgloss.NewStyle().Foreground(okC).Bold(true).Render("✓ лайк поставлен")
		} else if st.LikeStatus == "disliked" {
			statusStr = "  " + dimStyle.Render("✓ дизлайк поставлен")
		}
		voteLine = likeStr + dislikeStr + statusStr
		if st.LikeMsg != "" {
			voteLine = dimStyle.Render(st.LikeMsg)
		}
		b.WriteString(voteLine + "\n")
	}

	// ── Инфо: разрешение, битрейт, скорость, качество ────────────────────────
	var info []string
	if st.Width > 0 && st.Height > 0 {
		info = append(info, infoStyle.Render(fmt.Sprintf("%dx%d", st.Width, st.Height)))
	}
	if st.BitRate > 100 {
		if st.BitRate >= 1000 {
			info = append(info, fmt.Sprintf("%.1f MB/s", st.BitRate/1000))
		} else {
			info = append(info, fmt.Sprintf("%.0f KB/s", st.BitRate))
		}
	}
	if st.Speed != 0 && math.Abs(st.Speed-1.0) > 0.01 {
		info = append(info, fmt.Sprintf("×%.2f", st.Speed))
	}
	info = append(info, infoStyle.Render("◈ "+m.cfg.CurrentQuality().Label))
	b.WriteString(strings.Join(info, "  ·  ") + "\n\n")

	// ── Управление ───────────────────────────────────────────────────────────
	b.WriteString(dimStyle.Render("Space пауза  ·  q качество  ·  l лайк  ·  d дизлайк  ·  c комменты  ·  Esc выйти"))

	return lipgloss.Place(m.width, m.height,
		lipgloss.Center, lipgloss.Center,
		borderStyle.Width(m.width-2).Render(b.String()))
}

// formatDur форматирует секунды в MM:SS или H:MM:SS.
func formatDur(sec float64) string {
	if sec <= 0 {
		return "0:00"
	}
	s := int(sec)
	h := s / 3600
	m := (s % 3600) / 60
	s = s % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// startMPVOverlay запускает mpv неблокирующе и переходит в modePlayer.
func (m model) startMPVOverlay(video search.Result) (tea.Model, tea.Cmd) {
	cmd := player.NewMPVOverlayCmd(video, m.cfg)
	if cmd == nil {
		return m, nil
	}
	if err := cmd.Start(); err != nil {
		m.errMsg = fmt.Sprintf("mpv: %v", err)
		return m, nil
	}
	m.mpvCmd = cmd
	// Запоминаем watch URL — нужен для реальной смены качества через yt-dlp + IPC
	m.currentWatchURL = video.URL
	m.prevMode = m.mode
	if m.prevMode == modeLoading {
		m.prevMode = modeResults
	}
	m.mode = modePlayer
	m.playerSt = playerOverlayState{
		Title:    video.Title,
		VideoID:  video.ID,
		ThumbArt: m.thumbCache[video.ID],
		Likes:    video.LikeCount,
		Speed:    1.0,
	}
	m.comments = commentsState{videoID: video.ID}
	return m, tea.Batch(cmdWaitForMPVReady(), cmdFetchVotes(video.ID))
}

// startPlaylistOverlay запускает mpv с плейлистом URL-ов неблокирующе.
func (m model) startPlaylistOverlay(urls []string, quality config.Quality) (tea.Model, tea.Cmd) {
	cmd := player.PlaylistOverlayCmd(m.cfg, quality, urls)
	if err := cmd.Start(); err != nil {
		m.errMsg = fmt.Sprintf("mpv: %v", err)
		return m, nil
	}
	m.mpvCmd = cmd
	// В режиме плейлиста mpv сам резолвит watch URL через ytdl_hook,
	// currentWatchURL не используется
	m.currentWatchURL = ""
	m.prevMode = m.mode
	m.mode = modePlayer
	title := "Плейлист"
	if len(urls) > 0 {
		title = fmt.Sprintf("Плейлист (%d видео)", len(urls))
	}
	m.playerSt = playerOverlayState{Title: title, Speed: 1.0}
	return m, cmdWaitForMPVReady()
}
