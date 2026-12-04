package search

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"ytc/internal/deps"
)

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

	return runYtdlp(ctx, args)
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
	return runYtdlp(ctx, args)
}

// StreamURL разрешает прямой URL потока для воспроизведения через mpv.
// Возвращает видео URL и опционально аудио URL (для DASH-форматов).
//
// При ошибке выполняет fallback: перебирает альтернативные format strings,
// затем — fallback player_client'ы (без требования GVS PO token).
// При bot-check возвращает понятную подсказку про обновление yt-dlp.
func StreamURL(ctx context.Context, videoURL string, audioOnly bool, cookiesFile string, browser string) (string, string, error) {
	var lastErr error
	var lastStderr string

	for _, client := range streamFallbackClients {
		for _, format := range streamFormats(audioOnly) {
			args := buildStreamArgs(videoURL, format, cookiesFile, browser, client)
			out, stderrText, err := runYtdlpG(ctx, args)
			if err == nil {
				lines := strings.Split(strings.TrimSpace(string(out)), "\n")
				videoStream := lines[0]
				audioStream := ""
				if len(lines) > 1 {
					audioStream = lines[1]
				}
				return videoStream, audioStream, nil
			}
			lastErr, lastStderr = err, stderrText
			// Bot-check не лечится сменой формата/клиента — выходим сразу
			// с понятным сообщением.
			if IsBotCheckError(stderrText) {
				return "", "", fmt.Errorf(
					"yt-dlp не смог получить stream URL (YouTube bot-check). "+
						"Скорее всего, yt-dlp устарел — обновите: yt-dlp -U (требуется версия ≥ %s). "+
						"Детали: %s",
					deps.MinYTDLPVersion, firstLine(stderrText))
			}
		}
	}

	return "", "", fmt.Errorf("yt-dlp: %w (stderr: %s)", lastErr, firstLine(lastStderr))
}

// streamFormats возвращает format strings в порядке предпочтения.
func streamFormats(audioOnly bool) []string {
	if audioOnly {
		return []string{
			"bestaudio[ext=m4a]/bestaudio/best",
			"bestaudio/best",
			"best",
		}
	}
	return []string{
		"bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best",
		"bestvideo+bestaudio/best",
		"best[ext=mp4]/best",
	}
}

// streamFallbackClients — player_client'ы для fallback. Пустая строка — дефолтный
// клиент (без --extractor-args). tv/android_vr/web_embedded не требуют GVS PO token.
var streamFallbackClients = []string{"", "tv,android_vr,web_embedded"}

// buildStreamArgs собирает аргументы `yt-dlp -g` для одного захода.
func buildStreamArgs(videoURL, format, cookiesFile, browser, client string) []string {
	args := []string{
		"-g",
		"-f", format,
		"--no-warnings",
		"--quiet",
	}
	if client != "" {
		args = append(args, "--extractor-args", "youtube:player_client="+client)
	}
	if cookiesFile != "" {
		args = append(args, "--cookies", cookiesFile)
	}
	if browser != "" {
		args = append(args, "--cookies-from-browser", browser)
	}
	args = append(args, videoURL)
	return args
}

// runYtdlpG выполняет `yt-dlp -g ...` и возвращает stdout, stderr и ошибку.
func runYtdlpG(ctx context.Context, args []string) ([]byte, string, error) {
	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	return out, stderr.String(), err
}

// firstLine возвращает первую непустую строку текста (для краткого сообщения об ошибке).
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			if len(t) > 200 {
				return t[:200] + "…"
			}
			return t
		}
	}
	return ""
}

// IsBotCheckError определяет, что stderr yt-dlp содержит YouTube bot-check
// ("The page needs to be reloaded" / "Sign in to confirm you're not a bot").
// Такая ошибка обычно означает устаревший yt-dlp.
func IsBotCheckError(stderr string) bool {
	return strings.Contains(stderr, "page needs to be reloaded") ||
		strings.Contains(stderr, "Sign in to confirm") ||
		strings.Contains(stderr, "not a bot")
}

// ── internal ──────────────────────────────────────────────────────────────────

type ytdlpEntry struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Channel     string      `json:"channel"`
	Duration    interface{} `json:"duration"`
	ViewCount   interface{} `json:"view_count"`
	LikeCount   interface{} `json:"like_count"`
	Description string      `json:"description"`
	Thumbnail   string      `json:"thumbnail"`
	IsLive      interface{} `json:"is_live"`
	WebpageURL  string      `json:"webpage_url"` // URL страницы (плейлист, канал, видео)
}

func runYtdlp(ctx context.Context, args []string) ([]Result, error) {
	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("yt-dlp start: %w", err)
	}

	var results []Result
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 256*1024), 256*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || line == "NA" || line == "null" {
			continue
		}
		var e ytdlpEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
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
		}
		r.Duration = anyToInt(e.Duration)
		r.ViewCount = int64(anyToInt(e.ViewCount))
		r.LikeCount = int64(anyToInt(e.LikeCount))
		if b, ok := e.IsLive.(bool); ok {
			r.IsLive = b
		}
		results = append(results, r)
	}

	_ = cmd.Wait()

	if len(results) == 0 && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return results, nil
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") ||
		strings.HasPrefix(s, "https://") ||
		strings.HasPrefix(s, "youtu.be/")
}

func anyToInt(v interface{}) int {
	switch val := v.(type) {
	case float64:
		return int(val)
	case string:
		n, _ := strconv.Atoi(val)
		return n
	}
	return 0
}
