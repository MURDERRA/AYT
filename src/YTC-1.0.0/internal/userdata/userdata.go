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

// FetchHistory возвращает историю просмотра (требует авторизации).
func FetchHistory(ctx context.Context, browser string) ([]search.Result, error) {
	return fetchPlaylistURL(ctx, "https://www.youtube.com/feed/history", browser)
}

// FetchWatchLater возвращает плейлист "Смотреть позже".
func FetchWatchLater(ctx context.Context, browser string) ([]search.Result, error) {
	return fetchPlaylistURL(ctx, "https://www.youtube.com/playlist?list=WL", browser)
}

// FetchLikedVideos возвращает плейлист понравившихся видео.
func FetchLikedVideos(ctx context.Context, browser string) ([]search.Result, error) {
	return fetchPlaylistURL(ctx, "https://www.youtube.com/playlist?list=LL", browser)
}

// FetchPlaylistContent возвращает видео из плейлиста по URL.
func FetchPlaylistContent(ctx context.Context, playlistURL, browser string) ([]search.Result, error) {
	return fetchPlaylistURL(ctx, playlistURL, browser)
}

// FetchUserPlaylists возвращает список плейлистов пользователя.
// yt-dlp получает их через https://www.youtube.com/@me/playlists.
func FetchUserPlaylists(ctx context.Context, browser string) ([]Playlist, error) {
	// yt-dlp --flat-playlist на странице плейлистов возвращает сами плейлисты
	// с полем webpage_url и playlist_count.
	results, err := search.SearchRaw(ctx, "https://www.youtube.com/feed/playlists", 100, "", browser)
	if err != nil {
		return nil, fmt.Errorf("fetch playlists: %w", err)
	}

	playlists := make([]Playlist, 0, len(results))
	for _, r := range results {
		if r.ID == "" || r.Title == "" {
			continue
		}
		// webpage_url теперь содержит правильный URL плейлиста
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
	// yt-dlp может получить список каналов со страницы подписок
	results, err := search.SearchRaw(ctx, "https://www.youtube.com/feed/channels", 200, "", browser)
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
		// webpage_url теперь содержит правильный URL канала (@handle или /channel/ID)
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

// fetchPlaylistURL — общая функция для получения видео из URL.
func fetchPlaylistURL(ctx context.Context, url, browser string) ([]search.Result, error) {
	// Таймаут побольше для истории (может быть много видео)
	ctx2, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	return search.SearchRaw(ctx2, url, 200, "", browser)
}
