// Package userdata fetches authenticated YouTube user data via yt-dlp.
// Requires cookies (--cookies-from-browser) to access private playlists,
// watch history and subscriptions.
package userdata

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ytc/internal/search"
)

// Playlist — плейлист пользователя.
type Playlist struct {
	ID    string
	Title string
	URL   string
	Count int
}

// Channel — канал на который подписан пользователь.
type Channel struct {
	ID           string
	Name         string
	URL          string
	ThumbnailURL string
}

// FetchOptions — опции для выборки пользовательских данных.
type FetchOptions struct {
	Browser    string        // браузер для cookies
	MaxResults int           // макс. кол-во результатов (0 = дефолт 200)
	Timeout    time.Duration // таймаут запроса (0 = дефолт 90s)
}

// FetchHistory возвращает историю просмотра (требует авторизации).
func FetchHistory(ctx context.Context, browser string) ([]search.Result, error) {
	return FetchHistoryWithOptions(ctx, FetchOptions{Browser: browser})
}

// FetchHistoryWithOptions возвращает историю просмотра с опциями.
func FetchHistoryWithOptions(ctx context.Context, opts FetchOptions) ([]search.Result, error) {
	return fetchPlaylistURL(ctx, "https://www.youtube.com/feed/history", opts)
}

// FetchWatchLater возвращает плейлист "Смотреть позже".
func FetchWatchLater(ctx context.Context, browser string) ([]search.Result, error) {
	return FetchWatchLaterWithOptions(ctx, FetchOptions{Browser: browser})
}

// FetchWatchLaterWithOptions возвращает плейлист "Смотреть позже" с опциями.
func FetchWatchLaterWithOptions(ctx context.Context, opts FetchOptions) ([]search.Result, error) {
	return fetchPlaylistURL(ctx, "https://www.youtube.com/playlist?list=WL", opts)
}

// FetchLikedVideos возвращает плейлист понравившихся видео.
func FetchLikedVideos(ctx context.Context, browser string) ([]search.Result, error) {
	return FetchLikedVideosWithOptions(ctx, FetchOptions{Browser: browser})
}

// FetchLikedVideosWithOptions возвращает плейлист понравившихся видео с опциями.
func FetchLikedVideosWithOptions(ctx context.Context, opts FetchOptions) ([]search.Result, error) {
	return fetchPlaylistURL(ctx, "https://www.youtube.com/playlist?list=LL", opts)
}

// FetchPlaylistContent возвращает видео из плейлиста по URL.
func FetchPlaylistContent(ctx context.Context, playlistURL, browser string) ([]search.Result, error) {
	return FetchPlaylistContentWithOptions(ctx, FetchOptions{Browser: browser}, playlistURL)
}

// FetchPlaylistContentWithOptions возвращает видео из плейлиста по URL с опциями.
func FetchPlaylistContentWithOptions(ctx context.Context, opts FetchOptions, playlistURL string) ([]search.Result, error) {
	return fetchPlaylistURL(ctx, playlistURL, opts)
}

// FetchUserPlaylists возвращает список плейлистов пользователя.
// yt-dlp получает их через https://www.youtube.com/@me/playlists.
func FetchUserPlaylists(ctx context.Context, browser string) ([]Playlist, error) {
	return FetchUserPlaylistsWithOptions(ctx, FetchOptions{Browser: browser})
}

// FetchUserPlaylistsWithOptions возвращает список плейлистов пользователя с опциями.
func FetchUserPlaylistsWithOptions(ctx context.Context, opts FetchOptions) ([]Playlist, error) {
	results, err := search.SearchRaw(ctx, "https://www.youtube.com/feed/playlists", opts.maxResultsOrDefault(100), "", opts.Browser)
	if err != nil {
		return nil, fmt.Errorf("fetch playlists: %w", err)
	}

	playlists := make([]Playlist, 0, len(results))
	for _, r := range results {
		if r.ID == "" || r.Title == "" {
			continue
		}
		url := r.URL
		if !strings.Contains(url, "playlist?list=") {
			url = "https://www.youtube.com/playlist?list=" + r.ID
		}
		playlists = append(playlists, Playlist{
			ID:    r.ID,
			Title: r.Title,
			URL:   url,
		})
	}
	return playlists, nil
}

// FetchSubscriptions возвращает каналы на которые подписан пользователь.
func FetchSubscriptions(ctx context.Context, browser string) ([]Channel, error) {
	return FetchSubscriptionsWithOptions(ctx, FetchOptions{Browser: browser})
}

// FetchSubscriptionsWithOptions возвращает каналы на которые подписан пользователь с опциями.
func FetchSubscriptionsWithOptions(ctx context.Context, opts FetchOptions) ([]Channel, error) {
	results, err := search.SearchRaw(ctx, "https://www.youtube.com/feed/channels", opts.maxResultsOrDefault(200), "", opts.Browser)
	if err != nil {
		return nil, fmt.Errorf("fetch subscriptions: %w", err)
	}

	channels := make([]Channel, 0, len(results))
	for _, r := range results {
		name := r.Channel
		if name == "" {
			name = r.Title
		}
		if name == "" {
			continue
		}
		url := r.URL
		if !strings.Contains(url, "youtube.com") {
			url = "https://www.youtube.com/channel/" + r.ID
		}
		channels = append(channels, Channel{
			ID:           r.ID,
			Name:         name,
			URL:          url,
			ThumbnailURL: r.ThumbnailURL,
		})
	}
	return channels, nil
}

// maxResultsOrDefault возвращает MaxResults или дефолтное значение.
func (o FetchOptions) maxResultsOrDefault(def int) int {
	if o.MaxResults > 0 {
		return o.MaxResults
	}
	return def
}

// timeoutOrDefault возвращает Timeout или дефолтное значение.
func (o FetchOptions) timeoutOrDefault(def time.Duration) time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return def
}

// fetchPlaylistURL — общая функция для получения видео из URL с поддержкой пагинации.
// Использует yt-dlp --playlist-start/--playlist-end для пагинации.
func fetchPlaylistURL(ctx context.Context, url string, opts FetchOptions) ([]search.Result, error) {
	ctx2, cancel := context.WithTimeout(ctx, opts.timeoutOrDefault(90*time.Second))
	defer cancel()

	maxResults := opts.maxResultsOrDefault(200)
	return search.SearchRaw(ctx2, url, maxResults, "", opts.Browser)
}
