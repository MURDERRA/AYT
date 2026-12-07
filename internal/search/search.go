package search

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// SearchError — типизированная ошибка поиска для лучшего handling.
type SearchError struct {
	Op        string // операция: "search", "stream", "raw"
	Query     string // запрос/URL
	Err       error  // базовая ошибка
	Retriable bool   // можно ли повторить
}

func (e *SearchError) Error() string {
	if e.Query != "" {
		return fmt.Sprintf("search: %s %q: %v", e.Op, e.Query, e.Err)
	}
	return fmt.Sprintf("search: %s: %v", e.Op, e.Err)
}

func (e *SearchError) Unwrap() error {
	return e.Err
}

func (e *SearchError) Is(target error) bool {
	var se *SearchError
	return errors.As(target, &se)
}

// ErrContextCanceled — ошибка отмены контекста.
var ErrContextCanceled = errors.New("context canceled")

// ErrNoResults — нет результатов (не ошибка, но информативный сигнал).
var ErrNoResults = errors.New("no results")

// Result — одно видео из поиска или плейлиста.
type Result struct {
	ID           string
	URL          string
	Title        string
	Channel      string
	Duration     int // секунды; 0 = live
	ViewCount    int64
	LikeCount    int64
	Description  string
	ThumbnailURL string
	IsLive       bool

	// Resolved stream URLs — заполняются после вызова StreamURL
	VideoStream string
	AudioStream string
}

func (r Result) DurationStr() string {
	if r.Duration == 0 {
		return "live"
	}
	h := r.Duration / 3600
	m := (r.Duration % 3600) / 60
	s := r.Duration % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func (r Result) ViewCountStr() string {
	switch {
	case r.ViewCount >= 1_000_000_000:
		return fmt.Sprintf("%.1fB просм.", float64(r.ViewCount)/1_000_000_000)
	case r.ViewCount >= 1_000_000:
		return fmt.Sprintf("%.1fM просм.", float64(r.ViewCount)/1_000_000)
	case r.ViewCount >= 1_000:
		return fmt.Sprintf("%.1fK просм.", float64(r.ViewCount)/1_000)
	default:
		return fmt.Sprintf("%d просм.", r.ViewCount)
	}
}

// Search выполняет поиск или разбирает URL (видео / плейлист).
func Search(ctx context.Context, query string, maxResults int, cookiesFile string, browser string) ([]Result, error) {
	args := []string{
		"--flat-playlist",
		"--print", "%(.{id,title,channel,duration,view_count,like_count,description,thumbnail,is_live})j",
		"--no-warnings",
		"--quiet",
	}
	if cookiesFile != "" {
		args = append(args, "--cookies", cookiesFile)
	}
	if browser != "" {
		args = append(args, "--cookies-from-browser", browser)
	}

	if isURL(query) {
		args = append(args, query)
	} else {
		args = append(args,
			"--default-search", fmt.Sprintf("ytsearch%d", maxResults),
			query,
		)
	}

	results, err := runYtdlp(ctx, args)
	if err != nil {
		var se *SearchError
		if errors.As(err, &se) {
			se.Op = "search"
			se.Query = query
		}
	}
	return results, err
}

// SearchRaw fetches a direct URL (playlist, feed, channel) without ytsearch prefix.
// Used for history, watch later, user playlists and subscriptions.
func SearchRaw(ctx context.Context, url string, maxResults int, cookiesFile string, browser string) ([]Result, error) {
	args := []string{
		"--flat-playlist",
		"--print", "%(.{id,title,channel,duration,view_count,like_count,description,thumbnail,is_live,webpage_url})j",
		"--no-warnings",
		"--quiet",
	}
	if maxResults > 0 {
		args = append(args, "--playlist-end", fmt.Sprintf("%d", maxResults))
	}
	if cookiesFile != "" {
		args = append(args, "--cookies", cookiesFile)
	}
	if browser != "" {
		args = append(args, "--cookies-from-browser", browser)
	}
	args = append(args, url)

	results, err := runYtdlp(ctx, args)
	if err != nil {
		var se *SearchError
		if errors.As(err, &se) {
			se.Op = "raw"
			se.Query = url
		}
	}
	return results, err
}

// StreamURL разрешает прямой URL потока для воспроизведения через mpv.
// Возвращает видео URL и опционально аудио URL (для DASH-форматов).
func StreamURL(ctx context.Context, videoURL string, audioOnly bool, cookiesFile string, browser string) (string, string, error) {
	format := "bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best"
	if audioOnly {
		format = "bestaudio[ext=m4a]/bestaudio/best"
	}
	return StreamURLWithFormat(ctx, videoURL, format, cookiesFile, browser)
}

// StreamURLWithFormat — как StreamURL, но с явным yt-dlp format string.
// Используется для смены качества на лету: резолвим новые stream URL
// с нужным форматом и передаём их в mpv через loadfile.
func StreamURLWithFormat(ctx context.Context, videoURL string, format string, cookiesFile string, browser string) (string, string, error) {
	args := []string{
		"-g",
		"-f", format,
		"--no-warnings",
		"--quiet",
	}
	if cookiesFile != "" {
		args = append(args, "--cookies", cookiesFile)
	}
	if browser != "" {
		args = append(args, "--cookies-from-browser", browser)
	}
	args = append(args, videoURL)

	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	if err := redirectYtdlpStderr(cmd); err != nil {
		return "", "", &SearchError{Op: "stream", Query: videoURL, Err: fmt.Errorf("yt-dlp log redirect: %w", err)}
	}
	out, err := cmd.Output()
	if err != nil {
		return "", "", &SearchError{Op: "stream", Query: videoURL, Err: fmt.Errorf("yt-dlp: %w", err), Retriable: isRetriableError(err)}
	}

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return "", "", &SearchError{Op: "stream", Query: videoURL, Err: ErrNoResults}
	}
	videoStream := lines[0]
	audioStream := ""
	if len(lines) > 1 {
		audioStream = lines[1]
	}
	return videoStream, audioStream, nil
}

// ── internal ──────────────────────────────────────────────────────────────────

// ytdlpEntry — raw JSON from yt-dlp --print format.
// Uses proper types where possible; duration/view_count/like_count can be int or float from JSON.
type ytdlpEntry struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Channel     string  `json:"channel"`
	Duration    float64 `json:"duration"`
	ViewCount   float64 `json:"view_count"`
	LikeCount   float64 `json:"like_count"`
	Description string  `json:"description"`
	Thumbnail   string  `json:"thumbnail"`
	IsLive      bool    `json:"is_live"`
	WebpageURL  string  `json:"webpage_url"` // URL страницы (плейлист, канал, видео)
}

func runYtdlp(ctx context.Context, args []string) ([]Result, error) {
	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	if err := redirectYtdlpStderr(cmd); err != nil {
		return nil, &SearchError{Op: "run", Err: fmt.Errorf("yt-dlp log redirect: %w", err)}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, &SearchError{Op: "run", Err: err}
	}
	if err := cmd.Start(); err != nil {
		return nil, &SearchError{Op: "run", Err: fmt.Errorf("yt-dlp start: %w", err)}
	}

	var results []Result
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 256*1024), 256*1024)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			_ = cmd.Wait()
			return nil, &SearchError{Op: "run", Err: ErrContextCanceled, Retriable: false}
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" || line == "NA" || line == "null" {
			continue
		}
		var e ytdlpEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			// Log parse error but continue - some entries may be malformed
			fmt.Fprintf(os.Stderr, "ytc: yt-dlp JSON parse error: %v (line: %s)\n", err, line)
			continue
		}
		if e.ID == "" {
			continue
		}

		thumb := e.Thumbnail
		// Используем webpage_url если есть (плейлисты, каналы).
		// Для обычных видео из поиска строим URL по ID.
		url := e.WebpageURL
		if url == "" {
			url = "https://www.youtube.com/watch?v=" + e.ID
		}
		// Thumbnail: для видео строим по ID; для каналов/плейлистов оставляем как есть
		if thumb == "" || (!strings.HasPrefix(e.ID, "PL") && !strings.HasPrefix(e.ID, "UC") && !strings.HasPrefix(e.ID, "@")) {
			if thumb == "" {
				thumb = "https://i.ytimg.com/vi/" + e.ID + "/hqdefault.jpg"
			}
		}
		r := Result{
			ID:           e.ID,
			URL:          url,
			Title:        e.Title,
			Channel:      e.Channel,
			Description:  e.Description,
			ThumbnailURL: thumb,
			Duration:     int(e.Duration),
			ViewCount:    int64(e.ViewCount),
			LikeCount:    int64(e.LikeCount),
			IsLive:       e.IsLive,
		}
		results = append(results, r)
	}

	if err := scanner.Err(); err != nil {
		_ = cmd.Wait()
		return nil, &SearchError{Op: "run", Err: fmt.Errorf("scanner error: %w", err)}
	}

	if err := cmd.Wait(); err != nil {
		// yt-dlp returns non-zero on some errors (geo-block, private, etc.)
		// but may still have produced valid results
		if len(results) == 0 {
			return nil, &SearchError{Op: "run", Err: fmt.Errorf("yt-dlp exited: %w", err), Retriable: isRetriableError(err)}
		}
		// Log but don't fail if we got results
		fmt.Fprintf(os.Stderr, "ytc: yt-dlp exited with error but got %d results: %v\n", len(results), err)
	}

	if len(results) == 0 {
		if ctx.Err() != nil {
			return nil, &SearchError{Op: "run", Err: ErrContextCanceled, Retriable: false}
		}
		return nil, &SearchError{Op: "run", Err: ErrNoResults}
	}
	return results, nil
}

// isRetriableError checks if an error is likely transient (network, rate limit).
func isRetriableError(err error) bool {
	if err == nil {
		return false
	}
	errStr := strings.ToLower(err.Error())
	return strings.Contains(errStr, "timeout") ||
		strings.Contains(errStr, "connection") ||
		strings.Contains(errStr, "network") ||
		strings.Contains(errStr, "rate limit") ||
		strings.Contains(errStr, "429") ||
		strings.Contains(errStr, "503") ||
		strings.Contains(errStr, "502") ||
		strings.Contains(errStr, "504")
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") ||
		strings.HasPrefix(s, "https://") ||
		strings.HasPrefix(s, "youtu.be/")
}

// redirectYtdlpStderr перенаправляет stderr yt-dlp в файл logs/yt-dlp.log
// для отладки проблем с воспроизведением.
func redirectYtdlpStderr(cmd *exec.Cmd) error {
	if err := os.MkdirAll("logs", 0o755); err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join("logs", "yt-dlp.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	cmd.Stderr = logFile
	return nil
}
