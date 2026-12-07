// Package ytapi implements YouTube actions: like/dislike, comment fetching, vote counts.
package ytapi

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// retryWithBackoff executes fn up to maxAttempts times with exponential backoff.
// If all attempts fail, returns the last error.
func retryWithBackoff(ctx context.Context, maxAttempts int, baseDelay time.Duration, fn func() error) error {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		lastErr = fn()
		if lastErr == nil {
			return nil
		}
		// Don't retry on context cancellation or non-retriable errors
		if errors.Is(lastErr, context.Canceled) || errors.Is(lastErr, context.DeadlineExceeded) {
			return lastErr
		}
		if attempt < maxAttempts {
			delay := baseDelay * time.Duration(1<<(attempt-1)) // exponential: 1x, 2x, 4x...
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
	}
	return fmt.Errorf("after %d attempts: %w", maxAttempts, lastErr)
}

// ── Comments ──────────────────────────────────────────────────────────────────

// Comment represents a YouTube comment.
type Comment struct {
	ID         string
	Author     string
	Text       string
	LikeCount  int64
	IsPinned   bool
	ReplyCount int
	Timestamp  string
}

type ytComment struct {
	ID         string      `json:"id"`
	Text       string      `json:"text"`
	Author     string      `json:"author"`
	LikeCount  interface{} `json:"like_count"`
	IsPinned   bool        `json:"is_pinned"`
	Timestamp  int64       `json:"timestamp"`
	ReplyCount int         `json:"reply_count"`
}

type ytInfo struct {
	Comments []ytComment `json:"comments"`
}

// FetchComments fetches YouTube comments via yt-dlp with retry logic (3 attempts, exponential backoff).
func FetchComments(ctx context.Context, videoID, browser string, maxCount int) ([]Comment, error) {
	if maxCount <= 0 {
		maxCount = 30
	}
	args := []string{
		"--skip-download",
		"--write-comments",
		"--no-warnings",
		"--quiet",
		"--dump-json",
		"--extractor-args", fmt.Sprintf("youtube:max_comments=%d,%d,0,0", maxCount, maxCount),
	}
	if browser != "" {
		args = append(args, "--cookies-from-browser", browser)
	}
	args = append(args, "https://www.youtube.com/watch?v="+videoID)

	var comments []Comment
	err := retryWithBackoff(ctx, 3, 1*time.Second, func() error {
		cmd := exec.CommandContext(ctx, "yt-dlp", args...)
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("yt-dlp comments: %w", err)
		}

		var info ytInfo
		if err := json.Unmarshal(out, &info); err != nil {
			return fmt.Errorf("parse comments: %w", err)
		}

		comments = make([]Comment, 0, len(info.Comments))
		for _, c := range info.Comments {
			var lc int64
			if v, ok := c.LikeCount.(float64); ok {
				lc = int64(v)
			}
			ts := ""
			if c.Timestamp > 0 {
				ts = time.Unix(c.Timestamp, 0).Format("02.01.2006")
			}
			comments = append(comments, Comment{
				ID:         c.ID,
				Author:     c.Author,
				Text:       c.Text,
				LikeCount:  lc,
				IsPinned:   c.IsPinned,
				ReplyCount: c.ReplyCount,
				Timestamp:  ts,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return comments, nil
}

// ── Votes ─────────────────────────────────────────────────────────────────────

// Votes holds like/dislike counts from returnyoutubedislike.com
type Votes struct {
	Likes    int64   `json:"likes"`
	Dislikes int64   `json:"dislikes"`
	Rating   float64 `json:"rating"`
}

// FetchDislikes fetches dislike count from returnyoutubedislike.com.
func FetchDislikes(ctx context.Context, videoID string) (*Votes, error) {
	req, err := http.NewRequestWithContext(ctx, "GET",
		"https://returnyoutubedislike.com/api/votes?videoId="+videoID, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ytc/1.0")

	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("ryd api: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("ryd api: status %d", resp.StatusCode)
	}

	var v Votes
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return nil, fmt.Errorf("ryd decode: %w", err)
	}
	return &v, nil
}

// ── Like / Dislike actions ────────────────────────────────────────────────────

// LikeAction represents a YouTube like action.
type LikeAction string

const (
	ActionLike       LikeAction = "like"
	ActionDislike    LikeAction = "dislike"
	ActionRemoveLike LikeAction = "removelike"
)

// SendLike sends a like/dislike/removelike to YouTube using browser cookies.
func SendLike(ctx context.Context, videoID, browser string, action LikeAction) error {
	cookiesFile, err := extractCookies(ctx, browser)
	if err != nil {
		return fmt.Errorf("extract cookies: %w", err)
	}
	defer os.Remove(cookiesFile)

	cookies, err := parseCookies(cookiesFile)
	if err != nil {
		return fmt.Errorf("parse cookies: %w", err)
	}

	sapisid, ok := cookies["SAPISID"]
	if !ok {
		sapisid, ok = cookies["__Secure-3PAPISID"]
		if !ok {
			return fmt.Errorf("SAPISID not found — войдите в YouTube в браузере %s", browser)
		}
	}

	authHeader := buildSAPISIDHASH(sapisid)

	var cookieParts []string
	wantKeys := map[string]bool{
		"SAPISID": true, "__Secure-3PAPISID": true,
		"SID": true, "HSID": true, "SSID": true,
		"LOGIN_INFO": true, "VISITOR_INFO1_LIVE": true,
		"__Secure-1PSID": true, "__Secure-3PSID": true,
	}
	for name, val := range cookies {
		if wantKeys[name] {
			cookieParts = append(cookieParts, name+"="+val)
		}
	}

	endpoint := fmt.Sprintf("https://www.youtube.com/youtubei/v1/like/%s?prettyPrint=false", action)
	body, _ := json.Marshal(map[string]interface{}{
		"context": map[string]interface{}{
			"client": map[string]interface{}{
				"clientName":    "WEB",
				"clientVersion": "2.20240101.00.00",
				"hl":            "en",
				"gl":            "US",
			},
		},
		"target": map[string]interface{}{"videoId": videoID},
	})

	req, err := http.NewRequestWithContext(ctx, "POST", endpoint,
		strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("X-Origin", "https://www.youtube.com")
	req.Header.Set("Origin", "https://www.youtube.com")
	req.Header.Set("Referer", "https://www.youtube.com/watch?v="+videoID)
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36")
	if len(cookieParts) > 0 {
		req.Header.Set("Cookie", strings.Join(cookieParts, "; "))
	}

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("like request: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case 200, 204:
		return nil
	case 401, 403:
		return fmt.Errorf("ошибка авторизации (HTTP %d): cookies устарели или недействительны. Войдите в YouTube в браузере %s и попробуйте снова",
			resp.StatusCode, browser)
	case 429:
		return fmt.Errorf("слишком много запросов (rate limit, HTTP 429) — попробуйте позже")
	default:
		return fmt.Errorf("YouTube вернул код %d", resp.StatusCode)
	}
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func buildSAPISIDHASH(sapisid string) string {
	ts := time.Now().Unix()
	h := sha1.New()
	fmt.Fprintf(h, "%d %s https://www.youtube.com", ts, sapisid)
	return fmt.Sprintf("SAPISIDHASH %d_%x", ts, h.Sum(nil))
}

func extractCookies(ctx context.Context, browser string) (string, error) {
	tmpFile := filepath.Join(os.TempDir(),
		fmt.Sprintf("ytc-cookies-%d.txt", time.Now().UnixNano()))

	err := retryWithBackoff(ctx, 3, 1*time.Second, func() error {
		cmd := exec.CommandContext(ctx, "yt-dlp",
			"--cookies-from-browser", browser,
			"--cookies", tmpFile,
			"--skip-download", "--quiet",
			"https://www.youtube.com",
		)
		if err := cmd.Run(); err != nil {
			if _, statErr := os.Stat(tmpFile); statErr != nil {
				return fmt.Errorf("не удалось извлечь cookies из браузера %s: %w. Убедитесь, что вы вошли в YouTube в этом браузере", browser, err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return tmpFile, nil
}

func parseCookies(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	cookies := make(map[string]string)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 7 {
			continue
		}
		domain := parts[0]
		if !strings.Contains(domain, "youtube.com") && !strings.Contains(domain, "google.com") {
			continue
		}
		cookies[parts[5]] = parts[6]
	}
	return cookies, scanner.Err()
}

// FormatCount formats large numbers: 1.2M, 45K, etc.
func FormatCount(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1_000_000_000)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
