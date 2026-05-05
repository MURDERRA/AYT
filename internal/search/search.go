package search

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Result — a single video from search or playlist.
type Result struct {
	ID           string
	URL          string
	Title        string
	Channel      string
	Duration     int // seconds; 0 = live
	ViewCount    int64
	LikeCount    int64
	Description  string
	ThumbnailURL string
	IsLive       bool

	// Resolved stream URLs — populated after calling StreamURL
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
		return fmt.Sprintf("%.1fB views", float64(r.ViewCount)/1_000_000_000)
	case r.ViewCount >= 1_000_000:
		return fmt.Sprintf("%.1fM views", float64(r.ViewCount)/1_000_000)
	case r.ViewCount >= 1_000:
		return fmt.Sprintf("%.1fK views", float64(r.ViewCount)/1_000)
	default:
		return fmt.Sprintf("%d views", r.ViewCount)
	}
}

// Search performs a search or parses a URL (video / playlist).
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

// StreamURL resolves direct stream URL for playback via mpv.
// Returns video URL and optionally audio URL (for DASH formats).
func StreamURL(ctx context.Context, videoURL string, audioOnly bool, cookiesFile string, browser string) (string, string, error) {
	format := "bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best"
	if audioOnly {
		format = "bestaudio[ext=m4a]/bestaudio/best"
	}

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
	out, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("yt-dlp: %w", err)
	}

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	videoStream := lines[0]
	audioStream := ""
	if len(lines) > 1 {
		audioStream = lines[1]
	}
	return videoStream, audioStream, nil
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
		if thumb == "" {
			// --flat-playlist doesn't return thumbnail, building from ID.
			// YouTube always returns hqdefault.jpg at this URL.
			thumb = "https://i.ytimg.com/vi/" + e.ID + "/hqdefault.jpg"
		}
		r := Result{
			ID:           e.ID,
			URL:          "https://www.youtube.com/watch?v=" + e.ID,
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
