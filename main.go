package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ytc/internal/config"
	"ytc/internal/mpvipc"
	"ytc/internal/player"
	"ytc/internal/search"
	"ytc/internal/thumbnail"
	"ytc/internal/userdata"
)

// ── Styles ────────────────────────────────────────────────────────────────────

var (
	subtle    = lipgloss.AdaptiveColor{Light: "#9B9B9B", Dark: "#5C5C5C"}
	highlight = lipgloss.AdaptiveColor{Light: "#E53935", Dark: "#FF6B6B"}
	special   = lipgloss.AdaptiveColor{Light: "#FF6600", Dark: "#FF8C42"}
	errorC    = lipgloss.AdaptiveColor{Light: "#C62828", Dark: "#FF5252"}
	okC       = lipgloss.AdaptiveColor{Light: "#2E7D32", Dark: "#4CAF50"}

	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(highlight)

	selectedStyle = lipgloss.NewStyle().
			Bold(true).Foreground(highlight).
			Background(lipgloss.AdaptiveColor{Light: "#FFF8E1", Dark: "#1a1200"}).
			PaddingLeft(1)

	normalStyle = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#333333", Dark: "#CCCCCC"}).
			PaddingLeft(1)

	dimStyle   = lipgloss.NewStyle().Foreground(subtle)
	infoStyle  = lipgloss.NewStyle().Foreground(special)
	errorStyle = lipgloss.NewStyle().Foreground(errorC)
	okStyle    = lipgloss.NewStyle().Foreground(okC)

	borderStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).BorderForeground(subtle)

	searchBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).BorderForeground(highlight).Padding(0, 1)

	searchBoxInactiveStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).BorderForeground(subtle).Padding(0, 1)

	spinnerStyle = lipgloss.NewStyle().Foreground(highlight)

	modalStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).BorderForeground(highlight).
			Padding(1, 3).
			Background(lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#1a1a1a"})

	modalErrorStyle     = lipgloss.NewStyle().Bold(true).Foreground(errorC).Align(lipgloss.Center)
	buttonSelectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(highlight).Padding(0, 3)
	buttonNormalStyle   = lipgloss.NewStyle().Foreground(subtle).Padding(0, 3)

	sidebarStyle   = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, true, false, false).BorderForeground(subtle)
	menuStripStyle = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), false, true, false, false).
			BorderForeground(subtle).
			Foreground(subtle).
			Align(lipgloss.Center)
	sidebarTabActive    = lipgloss.NewStyle().Bold(true).Foreground(highlight).Background(lipgloss.AdaptiveColor{Light: "#FFF8E1", Dark: "#1a1200"}).PaddingLeft(1)
	sidebarTabNormal    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#555555", Dark: "#AAAAAA"}).PaddingLeft(1)
	sidebarItemSelected = lipgloss.NewStyle().Foreground(highlight).Bold(true).PaddingLeft(2)
	sidebarItemNormal   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#333333", Dark: "#CCCCCC"}).PaddingLeft(2)
)

// ── Messages ──────────────────────────────────────────────────────────────────

type (
	searchDoneMsg struct {
		results  []search.Result
		query    string
		fetched  int
		isAppend bool
	}
	searchErrMsg    struct{ err error }
	thumbReadyMsg   struct{ videoID, art, errMsg string }
	playbackDoneMsg struct{ err error }

	loadStreamDoneMsg struct {
		video  search.Result
		err    error
		errMsg string
	}

	playlistExecMsg struct {
		urls    []string
		quality config.Quality
	}

	sidebarDataMsg struct {
		tab     sidebarTab
		results []search.Result
		err     error
	}
	playlistsMsg struct {
		playlists []userdata.Playlist
		err       error
	}
	subscriptionsMsg struct {
		channels []userdata.Channel
		err      error
	}
	playlistContentMsg struct {
		results []search.Result
		err     error
	}

	qualityChangedMsg struct{ err error }
	channelVideosMsg  struct {
		results []search.Result
		name    string
		err     error
	}
)

// ── View modes ────────────────────────────────────────────────────────────────

type viewMode int

const (
	modeSearch viewMode = iota
	modeResults
	modeAction
	modeHelp
	modePlaylist
	modeSettings
	modeLoading
	modeError
	modeQuality
	modeSidebar
	modeSidebarContent // фокус на контенте таба (список видео справа)
	modePlayer         // воспроизведение через mpv overlay
	modeComments       // просмотр комментариев
)

type sidebarTab int

const (
	tabHistory sidebarTab = iota
	tabWatchLater
	tabLiked
	tabPlaylists
	tabSubscriptions
	tabCount
)

var sidebarTabLabels = [tabCount]string{
	"📜 История",
	"⏰ Смотреть позже",
	"👍 Понравившиеся",
	"📋 Плейлисты",
	"📺 Подписки",
}

// ── State structs ─────────────────────────────────────────────────────────────

type loadingState struct {
	cancel   context.CancelFunc
	video    search.Result
	prevMode viewMode
}

type errorState struct {
	err     error
	msg     string
	buttons []string
	cursor  int
}

type settingItem struct {
	name   string
	value  string
	toggle func(*config.Config) string
}

type sidebarState struct {
	visible      bool
	activeTab    sidebarTab
	itemCursor   int
	results      [tabCount][]search.Result
	loading      [tabCount]bool
	errs         [tabCount]string
	playlists    []userdata.Playlist
	subs         []userdata.Channel
	openPlaylist *userdata.Playlist
}

// ── Model ─────────────────────────────────────────────────────────────────────

type model struct {
	cfg            *config.Config
	thumb          *thumbnail.Renderer
	mode           viewMode
	prevMode       viewMode
	input          textinput.Model
	spinner        spinner.Model
	results        []search.Result
	cursor         int
	searching      bool
	loadingMore    bool
	noMoreResults  bool
	searchQuery    string
	fetchedCount   int
	playlist       []search.Result
	playlistIdx    int
	playlistName   string
	thumbCache     map[string]string
	thumbWidth     int
	thumbHeight    int
	width          int
	height         int
	errMsg         string
	settings       []settingItem
	settingsCursor int
	loadState      *loadingState
	errState       *errorState
	sidebar        sidebarState
	qualityCursor  int
	mpvClient      *mpvipc.Client
	playerSt       playerOverlayState
	mpvCmd         *exec.Cmd
	comments       commentsState
	statusMsg      string // временное сообщение о статусе (смена качества и т.п.)
	// currentWatchURL — YouTube watch URL текущего видео. Нужен для реальной
	// смены качества: резолвим новые stream URL через yt-dlp и грузим их в mpv.
	currentWatchURL string
}

const (
	sidebarWidth   = 26
	menuStripWidth = 3 // ширина вертикальной полоски "(m)enu"
	loadStep       = 50
)

func newModel(cfg *config.Config) model {
	ti := textinput.New()
	ti.Placeholder = "Введите запрос и нажмите Enter..."
	ti.Focus()
	ti.CharLimit = 512

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = spinnerStyle

	cacheDir, _ := os.UserCacheDir()
	th := thumbnail.New(cacheDir+"/ytc/thumbs", cfg.KittyGraphics)

	m := model{
		cfg:         cfg,
		thumb:       th,
		input:       ti,
		spinner:     s,
		thumbCache:  make(map[string]string),
		thumbWidth:  36,
		thumbHeight: 14,
		mode:        modeSearch,
	}
	m.initSettings()
	return m
}

func (m *model) initSettings() {
	m.settings = []settingItem{
		{
			name:  "Window Mode",
			value: boolStr(m.cfg.WindowMode, "отдельное окно", "inline"),
			toggle: func(cfg *config.Config) string {
				cfg.WindowMode = !cfg.WindowMode
				_ = config.Save(cfg)
				return boolStr(cfg.WindowMode, "отдельное окно", "inline")
			},
		},
		{
			name:  "Audio Only",
			value: boolStr(m.cfg.AudioOnly, "да", "нет"),
			toggle: func(cfg *config.Config) string {
				cfg.AudioOnly = !cfg.AudioOnly
				// Синхронизируем QualityIdx с AudioOnly
				if cfg.AudioOnly {
					cfg.QualityIdx = len(config.Qualities) - 1 // "Только аудио"
				} else {
					cfg.QualityIdx = 0 // "Авто (лучшее)"
				}
				_ = config.Save(cfg)
				return boolStr(cfg.AudioOnly, "да", "нет")
			},
		},
		{
			name:  "Preview",
			value: boolStr(m.cfg.KittyGraphics, "sixel", "symbols"),
			toggle: func(cfg *config.Config) string {
				cfg.KittyGraphics = !cfg.KittyGraphics
				_ = config.Save(cfg)
				return boolStr(cfg.KittyGraphics, "sixel", "symbols")
			},
		},
		{
			name:  "Browser",
			value: m.cfg.Browser,
			toggle: func(cfg *config.Config) string {
				browsers := []string{"firefox", "chrome", "chromium", "brave", "edge"}
				for i, b := range browsers {
					if b == cfg.Browser {
						cfg.Browser = browsers[(i+1)%len(browsers)]
						_ = config.Save(cfg)
						return cfg.Browser
					}
				}
				cfg.Browser = browsers[0]
				_ = config.Save(cfg)
				return cfg.Browser
			},
		},
	}
}

func boolStr(v bool, t, f string) string {
	if v {
		return t
	}
	return f
}

func (m *model) rebuildThumb() {
	cacheDir, _ := os.UserCacheDir()
	m.thumb = thumbnail.New(cacheDir+"/ytc/thumbs", m.cfg.KittyGraphics)
	m.thumbCache = make(map[string]string)
}

// ── Init ──────────────────────────────────────────────────────────────────────

func (m model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, m.spinner.Tick)
}

// ── Update ────────────────────────────────────────────────────────────────────

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		contentW := msg.Width
		if m.sidebar.visible {
			contentW -= sidebarWidth
		}
		m.thumbWidth = clampInt(contentW/4-4, 16, 50)
		m.thumbHeight = clampInt(msg.Height/3-4, 5, 14)

	case tea.MouseMsg:
		// Клик по вертикальной полоске меню (левые 3 колонки)
		if msg.Type == tea.MouseLeft && !m.sidebar.visible {
			if msg.X < menuStripWidth {
				return m.toggleSidebar()
			}
		}

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if (msg.String() == "m" || msg.String() == "M") && m.mode != modeSearch && m.mode != modeLoading {
			return m.toggleSidebar()
		}
		switch m.mode {
		case modeSearch:
			return m.updateSearch(msg)
		case modeResults:
			return m.updateResults(msg)
		case modeAction:
			return m.updateAction(msg)
		case modeHelp:
			return m.updateHelp(msg)
		case modePlaylist:
			return m.updatePlaylist(msg)
		case modeSettings:
			return m.updateSettings(msg)
		case modeLoading:
			return m.updateLoading(msg)
		case modeError:
			return m.updateError(msg)
		case modeQuality:
			return m.updateQuality(msg)
		case modeSidebar:
			return m.updateSidebar(msg)
		case modeSidebarContent:
			return m.updateSidebarContent(msg)
		case modePlayer:
			return m.updatePlayer(msg)
		case modeComments:
			return m.updateComments(msg)
		}

	case searchDoneMsg:
		m.searching = false
		m.errMsg = ""
		m.searchQuery = msg.query
		m.fetchedCount = msg.fetched
		if msg.isAppend {
			if len(msg.results) <= len(m.results) {
				m.noMoreResults = true
			} else {
				m.results = msg.results
			}
		} else {
			m.results = msg.results
			m.cursor = 0
			m.noMoreResults = len(msg.results) < msg.fetched
			if len(m.results) > 0 {
				m.mode = modeResults
				cmds = append(cmds, m.cmdFetchThumb(0))
			}
		}
		m.loadingMore = false

	case searchErrMsg:
		m.searching = false
		m.loadingMore = false
		m.errMsg = msg.err.Error()

	case thumbReadyMsg:
		if msg.errMsg != "" {
			m.thumbCache[msg.videoID] = "ERR:" + msg.errMsg
		} else {
			m.thumbCache[msg.videoID] = msg.art
		}

	case loadStreamDoneMsg:
		if msg.err != nil {
			m.prevMode = m.mode
			m.mode = modeError
			m.errState = &errorState{err: msg.err, msg: msg.errMsg, buttons: []string{"Копировать", "OK"}, cursor: 1}
		} else {
			m.mode = m.loadState.prevMode
			m.loadState = nil
			return m.startMPVOverlay(msg.video)
		}

	case playlistExecMsg:
		return m.startPlaylistOverlay(msg.urls, msg.quality)

	case playbackDoneMsg:
		// Legacy: не используется с overlay режимом, но оставляем для совместимости
		if m.mode == modeSearch {
			cmds = append(cmds, m.input.Focus())
		}

	case playerReadyMsg:
		m.mpvClient = msg.client
		return m, cmdPlayerTick(m.mpvClient, m.playerSt)

	case playerTickMsg:
		if msg.done {
			// mpv завершился — закрываем клиент и возвращаемся в TUI
			if m.mpvClient != nil {
				m.mpvClient.Close()
				m.mpvClient = nil
			}
			m.mpvCmd = nil
			// Используем goBack для корректного восстановления режима
			nm, cmd := m.goBack()
			m = nm.(model)
			cmds = append(cmds, cmd)
		} else {
			m.playerSt = msg.state
			// следующий тик
			cmds = append(cmds, cmdPlayerTick(m.mpvClient, m.playerSt))
		}

	case commentsDoneMsg:
		m.comments.loading = false
		if msg.err != nil {
			m.comments.err = msg.err.Error()
		} else {
			m.comments.comments = msg.comments
			m.comments.err = ""
		}

	case likeActionMsg:
		if msg.err != nil {
			m.playerSt.LikeMsg = "⚠ " + msg.err.Error()
			m.playerSt.LikeStatus = ""
		} else {
			if msg.action == "like" {
				m.playerSt.LikeMsg = ""
				m.playerSt.LikeStatus = "liked"
			} else if msg.action == "dislike" {
				m.playerSt.LikeMsg = ""
				m.playerSt.LikeStatus = "disliked"
			} else {
				m.playerSt.LikeMsg = ""
				m.playerSt.LikeStatus = ""
			}
		}

	case votesFetchedMsg:
		if msg.err == nil && msg.votes != nil {
			m.playerSt.Dislikes = msg.votes.Dislikes
		}

	case qualityChangedMsg:
		if msg.err != nil {
			m.errMsg = "Ошибка смены качества: " + msg.err.Error()
		} else {
			m.statusMsg = "Качество изменено без перезапуска"
		}

	case channelVideosMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else {
			m.playlist = msg.results
			m.playlistIdx = 0
			m.playlistName = msg.name
		}

	case sidebarDataMsg:
		m.sidebar.loading[msg.tab] = false
		if msg.err != nil {
			m.sidebar.errs[msg.tab] = msg.err.Error()
		} else {
			m.sidebar.results[msg.tab] = msg.results
			m.sidebar.errs[msg.tab] = ""
			if len(msg.results) > 0 {
				cmds = append(cmds, m.cmdFetchThumbFor(msg.results[0]))
			}
		}

	case playlistsMsg:
		m.sidebar.loading[tabPlaylists] = false
		if msg.err != nil {
			m.sidebar.errs[tabPlaylists] = msg.err.Error()
		} else {
			m.sidebar.playlists = msg.playlists
			m.sidebar.errs[tabPlaylists] = ""
		}

	case subscriptionsMsg:
		m.sidebar.loading[tabSubscriptions] = false
		if msg.err != nil {
			m.sidebar.errs[tabSubscriptions] = msg.err.Error()
		} else {
			m.sidebar.subs = msg.channels
			m.sidebar.errs[tabSubscriptions] = ""
		}

	case playlistContentMsg:
		m.sidebar.loading[tabPlaylists] = false
		if msg.err != nil {
			m.sidebar.errs[tabPlaylists] = msg.err.Error()
		} else {
			m.sidebar.results[tabPlaylists] = msg.results
			m.sidebar.errs[tabPlaylists] = ""
			if len(msg.results) > 0 {
				cmds = append(cmds, m.cmdFetchThumbFor(msg.results[0]))
			}
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)
	}

	if m.mode == modeSearch {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// ── Mode handlers ─────────────────────────────────────────────────────────────

// goBack возвращает в предыдущий режим с учётом состояния sidebar и поиска.
// Решает проблему "застревания" когда prevMode=modeSidebar но sidebar закрыт.
func (m model) goBack() (tea.Model, tea.Cmd) {
	switch m.prevMode {
	case modeSidebar, modeSidebarContent:
		// Восстанавливаем sidebar — пользователь пришёл оттуда
		m.sidebar.visible = true
		m.mode = m.prevMode
		return m, nil
	case modeResults:
		m.mode = modeResults
		return m, nil
	default: // modeSearch или что-то неожиданное
		m.mode = modeSearch
		return m, m.input.Focus()
	}
}

func (m model) updateSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.prevMode = modeSearch
		m.mode = modeAction
		m.input.Blur()
		return m, nil
	case "down":
		if len(m.results) > 0 {
			m.mode = modeResults
			m.input.Blur()
			return m, nil
		}
	case "enter":
		q := strings.TrimSpace(m.input.Value())
		if q != "" && !m.searching {
			m.searching = true
			m.errMsg = ""
			m.results = nil
			m.cursor = 0
			m.noMoreResults = false
			m.fetchedCount = loadStep
			return m, m.cmdSearch(q, loadStep, false)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) updateResults(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg.String() {
	case "esc":
		m.mode = modeSearch
		m.input.Focus()
		return m, textinput.Blink
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
			cmds = append(cmds, m.cmdFetchThumb(m.cursor))
		}
	case "down", "j":
		if m.cursor < len(m.results)-1 {
			m.cursor++
			cmds = append(cmds, m.cmdFetchThumb(m.cursor))
			if m.cursor >= len(m.results)-3 && !m.loadingMore && !m.noMoreResults && m.searchQuery != "" {
				m.loadingMore = true
				m.fetchedCount += loadStep
				cmds = append(cmds, m.cmdSearch(m.searchQuery, m.fetchedCount, true))
			}
		}
	case "enter", " ", "p":
		if len(m.results) > 0 {
			return m.startVideoLoading(m.results[m.cursor])
		}
	case "tab":
		if len(m.results) > 0 {
			m.playlist = m.results
			m.playlistIdx = m.cursor
			m.playlistName = m.searchQuery
			m.prevMode = modeResults
			m.mode = modePlaylist
		}
	case "/":
		m.mode = modeSearch
		m.input.Focus()
		m.input.SetValue("")
		return m, textinput.Blink
	case "s":
		m.prevMode = modeResults
		m.mode = modeSettings
	case "q":
		m.prevMode = modeResults
		m.qualityCursor = m.cfg.QualityIdx
		m.mode = modeQuality
	}
	return m, tea.Batch(cmds...)
}

func (m model) updateAction(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "Q":
		return m, tea.Quit
	case "esc":
		m.mode = m.prevMode
		if m.mode == modeSearch {
			m.input.Focus()
			return m, textinput.Blink
		}
	case "s":
		m.prevMode = modeAction
		m.mode = modeSettings
	case "?", "h":
		m.prevMode = modeAction
		m.mode = modeHelp
	case "/":
		m.mode = modeSearch
		m.input.Focus()
		m.input.SetValue("")
		return m, textinput.Blink
	case "r":
		if len(m.results) > 0 {
			m.mode = modeResults
		} else {
			m.mode = modeSearch
			m.input.Focus()
			return m, textinput.Blink
		}
	}
	return m, nil
}

func (m model) updateHelp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q", "?", "h":
		m.mode = m.prevMode
	}
	return m, nil
}

func (m model) updatePlaylist(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg.String() {
	case "esc", "q":
		return m.goBack()
	case "up", "k":
		if m.playlistIdx > 0 {
			m.playlistIdx--
			if m.playlistIdx < len(m.playlist) {
				cmds = append(cmds, m.cmdFetchThumbFor(m.playlist[m.playlistIdx]))
			}
		}
	case "down", "j":
		if m.playlistIdx < len(m.playlist)-1 {
			m.playlistIdx++
			if m.playlistIdx < len(m.playlist) {
				cmds = append(cmds, m.cmdFetchThumbFor(m.playlist[m.playlistIdx]))
			}
		}
	case "enter", " ", "p":
		if m.playlistIdx < len(m.playlist) {
			return m.startVideoLoading(m.playlist[m.playlistIdx])
		}
	case "P":
		if len(m.playlist) > 0 {
			urls := make([]string, 0, len(m.playlist)-m.playlistIdx)
			for i := m.playlistIdx; i < len(m.playlist); i++ {
				urls = append(urls, m.playlist[i].URL)
			}
			return m, func() tea.Msg {
				return playlistExecMsg{urls: urls, quality: m.cfg.CurrentQuality()}
			}
		}
	}
	return m, tea.Batch(cmds...)
}

func (m model) updateSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.mode = m.prevMode
		if m.mode == modeSearch {
			m.input.Focus()
			return m, textinput.Blink
		}
	case "up", "k":
		if m.settingsCursor > 0 {
			m.settingsCursor--
		}
	case "down", "j":
		if m.settingsCursor < len(m.settings)-1 {
			m.settingsCursor++
		}
	case "enter", " ":
		if m.settingsCursor < len(m.settings) {
			newVal := m.settings[m.settingsCursor].toggle(m.cfg)
			m.settings[m.settingsCursor].value = newVal
			m.rebuildThumb()
		}
	}
	return m, nil
}

func (m model) updateLoading(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "esc", "q":
		if m.loadState != nil && m.loadState.cancel != nil {
			m.loadState.cancel()
		}
		prevMode := modeResults
		if m.loadState != nil {
			prevMode = m.loadState.prevMode
		}
		m.mode = prevMode
		m.loadState = nil
	}
	return m, nil
}

func (m model) updateError(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.mode = m.prevMode
		m.errState = nil
	case "left", "h":
		if m.errState != nil && m.errState.cursor > 0 {
			m.errState.cursor--
		}
	case "right", "l":
		if m.errState != nil {
			m.errState.cursor = minInt(len(m.errState.buttons)-1, m.errState.cursor+1)
		}
	case "enter", " ":
		if m.errState != nil {
			if m.errState.cursor == 0 {
				errText := m.errState.msg
				if m.errState.err != nil {
					errText = m.errState.err.Error()
				}
				_ = clipboard.WriteAll(errText)
			}
			m.mode = m.prevMode
			m.errState = nil
		}
	}
	return m, nil
}

func (m model) updateQuality(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	qualities := config.Qualities
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.mode = m.prevMode
	case "up", "k":
		if m.qualityCursor > 0 {
			m.qualityCursor--
		}
	case "down", "j":
		if m.qualityCursor < len(qualities)-1 {
			m.qualityCursor++
		}
	case "enter", " ":
		m.cfg.QualityIdx = m.qualityCursor
		// Синхронизируем AudioOnly с качеством "Только аудио" (индекс 7)
		if m.qualityCursor == len(config.Qualities)-1 { // "Только аудио" — последний
			m.cfg.AudioOnly = true
		} else {
			m.cfg.AudioOnly = false
		}
		_ = config.Save(m.cfg)
		m.mode = m.prevMode

		// Реальная смена качества на лету: mpv играет прямые googlevideo URL,
		// поэтому просто поменять ytdl-format недостаточно — резолвим новые
		// stream URL через yt-dlp с нужным форматом и loadfile их в mpv.
		if m.mpvClient == nil {
			m.mpvClient = mpvipc.TryOpen(player.MPVSockPath())
		}
		if m.mpvClient != nil && m.mpvClient.IsAlive() && m.currentWatchURL != "" {
			q := qualities[m.qualityCursor]
			cl := m.mpvClient
			watchURL := m.currentWatchURL
			browser := m.cfg.Browser
			return m, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				vs, as, err := search.StreamURLWithFormat(ctx, watchURL, q.Format, "", browser)
				if err != nil {
					fmt.Fprintf(os.Stderr, "ytc: quality change failed (yt-dlp resolve): %v\n", err)
					return qualityChangedMsg{err: err}
				}
				fmt.Fprintf(os.Stderr, "ytc: resolved new streams: video=%s audio=%s\n", vs, as)
				err = cl.ReloadWithStreams(vs, as)
				if err != nil {
					fmt.Fprintf(os.Stderr, "ytc: quality change failed (ipc): %v\n", err)
				} else {
					fmt.Fprintf(os.Stderr, "ytc: quality changed to %s (~%d Кб/с), new stream loaded, position preserved\n", q.Label, q.Bitrate)
				}
				return qualityChangedMsg{err: err}
			}
		} else {
			fmt.Fprintf(os.Stderr, "ytc: mpv IPC not available — quality change will apply on next playback start\n")
		}
	}
	return m, nil
}

// ── Sidebar ───────────────────────────────────────────────────────────────────

func (m model) toggleSidebar() (tea.Model, tea.Cmd) {
	m.sidebar.visible = !m.sidebar.visible
	if m.sidebar.visible {
		m.prevMode = m.mode
		m.mode = modeSidebar
		m.input.Blur()
		return m, m.cmdLoadSidebarTab(m.sidebar.activeTab)
	}
	m.mode = m.prevMode
	if m.mode == modeSearch {
		m.input.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

func (m model) updateSidebar(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "m":
		m.sidebar.visible = false
		// После закрытия sidebar — восстанавливаем нормальный режим
		switch m.prevMode {
		case modeSearch:
			m.mode = modeSearch
			return m, m.input.Focus()
		case modeResults:
			m.mode = modeResults
			return m, nil
		default:
			// Если prevMode был сам sidebar или что-то нестандартное — идём в поиск
			if len(m.results) > 0 {
				m.mode = modeResults
			} else {
				m.mode = modeSearch
				return m, m.input.Focus()
			}
			return m, nil
		}
	case "tab":
		m.sidebar.activeTab = sidebarTab((int(m.sidebar.activeTab) + 1) % int(tabCount))
		m.sidebar.itemCursor = 0
		m.sidebar.openPlaylist = nil
		cmds = append(cmds, m.cmdLoadSidebarTab(m.sidebar.activeTab))
	case "shift+tab":
		m.sidebar.activeTab = sidebarTab((int(m.sidebar.activeTab) - 1 + int(tabCount)) % int(tabCount))
		m.sidebar.itemCursor = 0
		m.sidebar.openPlaylist = nil
		cmds = append(cmds, m.cmdLoadSidebarTab(m.sidebar.activeTab))
	// ↑↓ переключают ТАБЫ (не элементы в контенте)
	case "up", "k":
		if int(m.sidebar.activeTab) > 0 {
			m.sidebar.activeTab--
			m.sidebar.itemCursor = 0
			m.sidebar.openPlaylist = nil
			cmds = append(cmds, m.cmdLoadSidebarTab(m.sidebar.activeTab))
		}
	case "down", "j":
		if int(m.sidebar.activeTab) < int(tabCount)-1 {
			m.sidebar.activeTab++
			m.sidebar.itemCursor = 0
			m.sidebar.openPlaylist = nil
			cmds = append(cmds, m.cmdLoadSidebarTab(m.sidebar.activeTab))
		}
	// Enter / → / l — перейти в контент справа
	case "enter", "right", "l", " ":
		m.mode = modeSidebarContent
		m.sidebar.itemCursor = 0
		cmds = append(cmds, m.cmdLoadSidebarTab(m.sidebar.activeTab))
	}
	return m, tea.Batch(cmds...)
}

func (m model) sidebarActivate() (tea.Model, tea.Cmd) {
	tab := m.sidebar.activeTab
	idx := m.sidebar.itemCursor

	switch tab {
	case tabPlaylists:
		if m.sidebar.openPlaylist == nil {
			if idx < len(m.sidebar.playlists) {
				pl := m.sidebar.playlists[idx]
				m.sidebar.openPlaylist = &pl
				m.sidebar.itemCursor = 0
				m.sidebar.loading[tabPlaylists] = true
				return m, m.cmdLoadPlaylistContent(pl.URL)
			}
		} else {
			results := m.sidebar.results[tab]
			if idx < len(results) {
				m.sidebar.visible = false
				m.mode = m.prevMode
				return m.startVideoLoading(results[idx])
			}
		}

	case tabSubscriptions:
		if idx < len(m.sidebar.subs) {
			ch := m.sidebar.subs[idx]
			m.playlist = nil
			m.playlistName = ch.Name
			m.playlistIdx = 0
			// Показываем пустой плейлист и сразу грузим видео канала
			m.prevMode = modeSidebar
			m.mode = modePlaylist
			m.sidebar.visible = false
			return m, m.cmdLoadChannelVideos(ch.URL, ch.Name)
		}

	default:
		results := m.sidebar.results[tab]
		if idx < len(results) {
			m.sidebar.visible = false
			m.mode = m.prevMode
			return m.startVideoLoading(results[idx])
		}
	}
	return m, nil
}

func (m model) updateSidebarContent(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	tab := m.sidebar.activeTab

	// Определяем источник данных для навигации в зависимости от вкладки и состояния
	var dataLen int
	var getResult func(int) search.Result
	switch tab {
	case tabPlaylists:
		if m.sidebar.openPlaylist != nil {
			// Внутри открытого плейлиста
			dataLen = len(m.sidebar.results[tab])
			getResult = func(i int) search.Result {
				if i >= 0 && i < len(m.sidebar.results[tab]) {
					return m.sidebar.results[tab][i]
				}
				return search.Result{}
			}
		} else {
			// Список плейлистов
			dataLen = len(m.sidebar.playlists)
			getResult = func(i int) search.Result {
				// Плейлисты не имеют thumbnail, возвращаем пустой Result
				return search.Result{}
			}
		}
	case tabSubscriptions:
		dataLen = len(m.sidebar.subs)
		getResult = func(i int) search.Result { return search.Result{} }
	default:
		dataLen = len(m.sidebar.results[tab])
		getResult = func(i int) search.Result {
			if i >= 0 && i < len(m.sidebar.results[tab]) {
				return m.sidebar.results[tab][i]
			}
			return search.Result{}
		}
	}

	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "h", "left":
		// Фокус назад в sidebar (левая панель)
		m.sidebar.visible = true
		m.mode = modeSidebar
		return m, nil
	case "m":
		m.sidebar.visible = false
		m.mode = m.prevMode
		if m.mode == modeSearch {
			m.input.Focus()
			return m, textinput.Blink
		}
		return m, nil
	case "up", "k":
		if m.sidebar.itemCursor > 0 {
			m.sidebar.itemCursor--
			if r := getResult(m.sidebar.itemCursor); r.ID != "" {
				cmds = append(cmds, m.cmdFetchThumbFor(r))
			}
		}
	case "down", "j":
		maxIdx := dataLen - 1
		if m.sidebar.itemCursor < maxIdx {
			m.sidebar.itemCursor++
			if r := getResult(m.sidebar.itemCursor); r.ID != "" {
				cmds = append(cmds, m.cmdFetchThumbFor(r))
			}
		}
	case "enter", " ", "p":
		return m.sidebarActivate()
	case "P":
		if tab == tabPlaylists && m.sidebar.openPlaylist != nil {
			results := m.sidebar.results[tab]
			if len(results) > m.sidebar.itemCursor {
				urls := make([]string, 0, len(results)-m.sidebar.itemCursor)
				for i := m.sidebar.itemCursor; i < len(results); i++ {
					urls = append(urls, results[i].URL)
				}
				m.sidebar.visible = false
				m.mode = m.prevMode
				return m, func() tea.Msg {
					return playlistExecMsg{urls: urls, quality: m.cfg.CurrentQuality()}
				}
			}
		}
	case "backspace":
		if tab == tabPlaylists && m.sidebar.openPlaylist != nil {
			m.sidebar.openPlaylist = nil
			m.sidebar.itemCursor = 0
			m.mode = modeSidebar
		}
	}
	return m, tea.Batch(cmds...)
}

// ── Commands ──────────────────────────────────────────────────────────────────

func (m model) cmdSearch(query string, count int, isAppend bool) tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		results, err := search.Search(ctx, query, count, "", cfg.Browser)
		if err != nil {
			return searchErrMsg{err}
		}
		return searchDoneMsg{results: results, query: query, fetched: count, isAppend: isAppend}
	}
}

func (m model) cmdFetchThumb(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.results) {
		return nil
	}
	return m.cmdFetchThumbFor(m.results[idx])
}

func (m model) cmdFetchThumbFor(r search.Result) tea.Cmd {
	if r.ID == "" {
		return nil
	}
	if _, ok := m.thumbCache[r.ID]; ok {
		return nil
	}
	th := m.thumb
	tw, thr := m.thumbWidth, m.thumbHeight
	return func() tea.Msg {
		art, err := th.Render(r.ThumbnailURL, tw, thr)
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		return thumbReadyMsg{videoID: r.ID, art: art, errMsg: errMsg}
	}
}

func (m model) startVideoLoading(video search.Result) (tea.Model, tea.Cmd) {
	prevMode := m.mode
	m.mode = modeLoading
	ctx, cancel := context.WithCancel(context.Background())
	m.loadState = &loadingState{cancel: cancel, video: video, prevMode: prevMode}
	return m, m.cmdLoadStream(ctx, video)
}

func (m model) cmdLoadStream(ctx context.Context, video search.Result) tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		type res struct {
			vs, as string
			err    error
		}
		ch := make(chan res, 1)
		go func() {
			vs, as, err := search.StreamURL(ctx, video.URL, cfg.AudioOnly, "", cfg.Browser)
			ch <- res{vs, as, err}
		}()
		select {
		case <-ctx.Done():
			return loadStreamDoneMsg{video: video, err: ctx.Err(), errMsg: "Отменено"}
		case r := <-ch:
			if r.err != nil {
				return loadStreamDoneMsg{video: video, err: r.err, errMsg: r.err.Error()}
			}
			video.VideoStream = r.vs
			video.AudioStream = r.as
			return loadStreamDoneMsg{video: video}
		}
	}
}

func (m model) cmdLoadSidebarTab(tab sidebarTab) tea.Cmd {
	// Не перезагружаем уже загруженное
	switch tab {
	case tabPlaylists:
		if len(m.sidebar.playlists) > 0 || m.sidebar.loading[tab] {
			return nil
		}
	case tabSubscriptions:
		if len(m.sidebar.subs) > 0 || m.sidebar.loading[tab] {
			return nil
		}
	default:
		if len(m.sidebar.results[tab]) > 0 || m.sidebar.loading[tab] {
			return nil
		}
	}

	m.sidebar.loading[tab] = true
	cfg := m.cfg

	switch tab {
	case tabHistory:
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			results, err := userdata.FetchHistory(ctx, cfg.Browser)
			return sidebarDataMsg{tab: tabHistory, results: results, err: err}
		}
	case tabWatchLater:
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			results, err := userdata.FetchWatchLater(ctx, cfg.Browser)
			return sidebarDataMsg{tab: tabWatchLater, results: results, err: err}
		}
	case tabLiked:
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			results, err := userdata.FetchLikedVideos(ctx, cfg.Browser)
			return sidebarDataMsg{tab: tabLiked, results: results, err: err}
		}
	case tabPlaylists:
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			playlists, err := userdata.FetchUserPlaylists(ctx, cfg.Browser)
			return playlistsMsg{playlists: playlists, err: err}
		}
	case tabSubscriptions:
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			channels, err := userdata.FetchSubscriptions(ctx, cfg.Browser)
			return subscriptionsMsg{channels: channels, err: err}
		}
	}
	return nil
}

func (m model) cmdLoadPlaylistContent(url string) tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		results, err := userdata.FetchPlaylistContent(ctx, url, cfg.Browser)
		return playlistContentMsg{results: results, err: err}
	}
}

func (m model) cmdLoadChannelVideos(channelURL, name string) tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		// Пробуем /videos, затем /streams, затем сам URL канала
		for _, suffix := range []string{"/videos", "/streams", ""} {
			url := channelURL + suffix
			if suffix == "" {
				url = channelURL
			}
			results, err := userdata.FetchPlaylistContent(ctx, url, cfg.Browser)
			if err == nil && len(results) > 0 {
				return channelVideosMsg{results: results, name: name}
			}
		}
		return channelVideosMsg{
			err:  fmt.Errorf("не удалось загрузить видео канала %s", name),
			name: name,
		}
	}
}

// ── View ──────────────────────────────────────────────────────────────────────

func (m model) View() string {
	if m.width == 0 {
		return "Загрузка..."
	}

	switch m.mode {
	case modeLoading:
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.viewLoading())
	case modeError:
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.viewError())
	case modeAction:
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.viewAction())
	case modeHelp:
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.viewHelp())
	case modeQuality:
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.viewQuality())
	case modePlayer:
		return m.viewPlayer()
	case modeComments:
		return m.viewComments()
	}

	if m.sidebar.visible {
		contentW := m.width - sidebarWidth - 1
		return lipgloss.JoinHorizontal(lipgloss.Top,
			m.viewSidebar(),
			m.viewSidebarContent(contentW),
		)
	}
	// Показываем узкую полоску меню слева когда sidebar закрыт
	strip := m.viewMenuStrip()
	content := m.viewContent(m.width - menuStripWidth)
	return lipgloss.JoinHorizontal(lipgloss.Top, strip, content)
}

// viewMenuStrip рисует вертикальную полоску слева с подсказкой "(m)enu".
// Кликабельна мышкой (MouseLeft при X < menuStripWidth).
func (m model) viewMenuStrip() string {
	// Вертикальный текст: каждая буква на отдельной строке
	lines := []string{"", "(", "m", ")", "e", "n", "u", ""}
	// Заполняем до высоты экрана
	for len(lines) < m.height {
		lines = append(lines, "")
	}
	text := strings.Join(lines[:m.height], "\n")
	return menuStripStyle.Width(menuStripWidth - 1).Height(m.height).Render(text)
}

func (m model) viewContent(w int) string {
	switch m.mode {
	case modePlaylist:
		return m.viewPlaylist(w)
	case modeSettings:
		return m.viewSettings(w)
	default:
		return m.viewSearchResults(w)
	}
}

// viewSidebar — узкая левая панель только с названиями табов.
// Контент (список видео) отображается справа через viewSidebarContent.
func (m model) viewSidebar() string {
	w := sidebarWidth
	h := m.height
	var b strings.Builder

	b.WriteString(titleStyle.Width(w-2).Render(" ytc") + "\n")
	b.WriteString(dimStyle.Render(strings.Repeat("─", w-2)) + "\n")

	for i := sidebarTab(0); i < tabCount; i++ {
		label := truncateRunes(sidebarTabLabels[i], w-5)

		// Индикатор загрузки
		prefix := "  "
		if m.sidebar.loading[i] {
			prefix = m.spinner.View() + " "
		} else if i == m.sidebar.activeTab {
			prefix = "▶ "
		}
		label = prefix + label

		if i == m.sidebar.activeTab {
			b.WriteString(sidebarTabActive.Width(w-2).Render(label) + "\n")
		} else {
			b.WriteString(sidebarTabNormal.Width(w-2).Render(label) + "\n")
		}
	}

	b.WriteString(dimStyle.Render(strings.Repeat("─", w-2)) + "\n")

	// Подсказка по клавишам
	if m.mode == modeSidebar {
		b.WriteString("\n" + dimStyle.Width(w-2).Render("↑↓ таб · Enter контент") + "\n")
		b.WriteString(dimStyle.Width(w - 2).Render("Tab след. · m закрыть"))
	} else {
		b.WriteString("\n" + dimStyle.Width(w-2).Render("← фокус сюда · m закрыть"))
	}

	return sidebarStyle.Width(w).Height(h).Render(b.String())
}

func (m model) viewSearchResults(w int) string {
	var b strings.Builder

	if m.mode == modeSearch {
		b.WriteString(searchBoxStyle.Width(w-4).Render(m.input.View()) + "\n")
	} else {
		b.WriteString(searchBoxInactiveStyle.Width(w-4).Render(m.input.View()) + "\n")
	}

	if m.mode == modeSearch {
		if m.searching {
			b.WriteString(" " + m.spinner.View() + " Поиск...\n")
		} else if m.errMsg != "" {
			b.WriteString(" " + errorStyle.Render("✗ "+m.errMsg) + "\n")
		} else if len(m.results) == 0 {
			b.WriteString(" " + dimStyle.Render("Enter поиск · ↓ результаты · Esc меню · m боковая панель") + "\n")
		} else {
			b.WriteString(" " + dimStyle.Render(fmt.Sprintf("%d результатов · ↓ к результатам", len(m.results))) + "\n")
		}
	} else {
		parts := []string{fmt.Sprintf("%d видео", len(m.results))}
		if m.loadingMore {
			parts = append(parts, m.spinner.View()+" загружаем")
		} else if m.noMoreResults {
			parts = append(parts, okStyle.Render("✓ все"))
		}
		parts = append(parts, infoStyle.Render("◈ "+m.cfg.CurrentQuality().Label))
		if q := m.cfg.CurrentQuality(); q.Bitrate > 0 {
			parts = append(parts, dimStyle.Render(fmt.Sprintf("~%d Кб/с", q.Bitrate)))
		}
		b.WriteString(" " + strings.Join(parts, "  ·  ") + "\n")
		b.WriteString(" " + dimStyle.Render("↑↓ навигация · Enter воспроизвести · q качество · / поиск · m панель") + "\n")
	}

	if len(m.results) == 0 {
		return b.String()
	}

	listW := w * 2 / 3
	prevW := w - listW - 3
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
		m.renderList(m.results, m.cursor, listW),
		" ",
		m.renderPreview(m.results[m.cursor], prevW),
	))
	return b.String()
}

func (m model) viewPlaylist(w int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Плейлист: "+m.playlistName) + " " +
		dimStyle.Render(fmt.Sprintf("%d видео", len(m.playlist))) + "\n\n")

	listW := w * 2 / 3
	prevW := w - listW - 3
	maxVisible := maxInt(1, m.height-6)
	start := maxInt(0, m.playlistIdx-maxVisible/2)
	end := minInt(len(m.playlist), start+maxVisible)

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := m.playlist[i]
		label := fmt.Sprintf("%3d. %s %s", i+1, truncateRunes(r.Title, listW-16), dimStyle.Render("["+r.DurationStr()+"]"))
		if i == m.playlistIdx {
			lines = append(lines, selectedStyle.Width(listW).Render("> "+label))
		} else {
			lines = append(lines, normalStyle.Width(listW).Render(" "+label))
		}
	}

	var prev string
	if m.playlistIdx < len(m.playlist) {
		prev = m.renderPreview(m.playlist[m.playlistIdx], prevW)
	}
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
		borderStyle.Width(listW).Render(strings.Join(lines, "\n")),
		" ", prev))
	b.WriteString("\n" + dimStyle.Render(" Enter/p воспроизвести · P воспроизвести всё · Esc назад"))
	return b.String()
}

func (m model) viewSettings(w int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Настройки") + "\n\n")
	b.WriteString(dimStyle.Render(fmt.Sprintf("  Качество: %s  (q для смены)\n\n", m.cfg.CurrentQuality().Label)))
	for i, s := range m.settings {
		line := fmt.Sprintf("%-20s %s", s.name, infoStyle.Render(s.value))
		if i == m.settingsCursor {
			b.WriteString(selectedStyle.Width(w - 4).Render("> " + line))
		} else {
			b.WriteString(normalStyle.Width(w - 4).Render(" " + line))
		}
		b.WriteByte('\n')
	}
	b.WriteString("\n" + dimStyle.Render(" ↑/↓ · Enter переключить · Esc назад"))
	return b.String()
}

func (m model) viewLoading() string {
	var b strings.Builder
	b.WriteString(m.spinner.View() + " Получаем stream URL...\n\n")
	if m.loadState != nil && m.loadState.video.Title != "" {
		b.WriteString(dimStyle.Render(truncateRunes(m.loadState.video.Title, 44)) + "\n\n")
	}
	b.WriteString(dimStyle.Render("Esc для отмены"))
	return modalStyle.Width(52).Render(b.String())
}

func (m model) viewError() string {
	if m.errState == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(modalErrorStyle.Render("Ошибка") + "\n\n")
	errText := m.errState.msg
	if m.errState.err != nil && errText == "" {
		errText = m.errState.err.Error()
	}
	b.WriteString(wordWrap(errText, 50) + "\n\n")
	var btns []string
	for i, btn := range m.errState.buttons {
		if i == m.errState.cursor {
			btns = append(btns, buttonSelectedStyle.Render("["+btn+"]"))
		} else {
			btns = append(btns, buttonNormalStyle.Render(btn))
		}
	}
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Center, btns...) + "\n")
	b.WriteString(dimStyle.Render("\nEnter · ←/→ переключить"))
	return modalStyle.Width(60).Render(b.String())
}

func (m model) viewAction() string {
	type kv struct{ key, desc string }
	actions := []kv{
		{"/", "новый поиск"},
		{"s", "настройки"},
		{"q", "качество видео"},
		{"m", "боковая панель"},
		{"? h", "справка"},
		{"Q", "выход"},
		{"Esc", "назад"},
	}
	if len(m.results) > 0 {
		actions = append([]kv{{"r", "к результатам"}}, actions...)
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("Меню") + "\n\n")
	for _, a := range actions {
		b.WriteString(
			lipgloss.NewStyle().Bold(true).Foreground(highlight).Render(fmt.Sprintf("%-10s", a.key)) +
				"  " + dimStyle.Render(a.desc) + "\n")
	}
	return modalStyle.Width(44).Render(b.String())
}

func (m model) viewHelp() string {
	type section struct {
		title string
		items []struct{ key, desc string }
	}
	sections := []section{
		{"Поиск", []struct{ key, desc string }{
			{"Enter", "поиск"}, {"↓", "к результатам"}, {"Esc", "меню"},
		}},
		{"Результаты", []struct{ key, desc string }{
			{"↑↓ j k", "навигация"}, {"Enter p", "воспроизвести"},
			{"Tab", "открыть как плейлист"}, {"q", "качество"}, {"/", "новый поиск"},
		}},
		{"Плейлист", []struct{ key, desc string }{
			{"↑↓ j k", "навигация"}, {"Enter p", "воспроизвести"},
			{"P", "воспроизвести всё с текущего"}, {"Esc q", "назад"},
		}},
		{"Боковая панель  m", []struct{ key, desc string }{
			{"Tab", "следующий таб"}, {"↑↓ j k", "навигация"},
			{"Enter", "открыть/воспроизвести"}, {"P", "воспроизвести всё"},
			{"Backspace", "назад из плейлиста"}, {"m Esc", "закрыть"},
		}},
		{"Качество  q", []struct{ key, desc string }{
			{"↑↓", "выбор"}, {"Enter", "применить (на лету если mpv активен)"},
		}},
	}
	var b strings.Builder
	b.WriteString(titleStyle.Render("Справка  ytc") + "\n\n")
	for _, sec := range sections {
		b.WriteString(infoStyle.Render(sec.title) + "\n")
		for _, item := range sec.items {
			b.WriteString("  " + lipgloss.NewStyle().Bold(true).Foreground(highlight).Render(fmt.Sprintf("%-18s", item.key)) + dimStyle.Render(item.desc) + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString(dimStyle.Render("Esc / q — закрыть"))
	return modalStyle.Width(56).Render(b.String())
}

func (m model) viewQuality() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Качество видео") + "\n\n")

	// Проверяем жив ли mpv
	mpvAlive := false
	if m.mpvClient == nil {
		cl := mpvipc.TryOpen(player.MPVSockPath())
		if cl != nil {
			mpvAlive = cl.IsAlive()
			cl.Close()
		}
	} else {
		mpvAlive = m.mpvClient.IsAlive()
	}

	if mpvAlive {
		b.WriteString(okStyle.Render("● mpv активен — качество изменится без перезапуска") + "\n\n")
	} else {
		b.WriteString(dimStyle.Render("○ mpv не запущен — применится при следующем запуске") + "\n\n")
	}

	for i, q := range config.Qualities {
		check := "  "
		if i == m.cfg.QualityIdx {
			check = "✓ "
		}
		label := check + q.Label
		if q.Bitrate > 0 {
			label += fmt.Sprintf("  ~%d Кб/с", q.Bitrate)
		}
		if i == m.qualityCursor {
			b.WriteString(selectedStyle.Width(44).Render("> "+label) + "\n")
		} else {
			b.WriteString(normalStyle.Width(44).Render("  "+label) + "\n")
		}
	}
	if m.statusMsg != "" {
		b.WriteString("\n" + okStyle.Render(m.statusMsg) + "\n")
		m.statusMsg = ""
	} else {
		b.WriteString("\n" + dimStyle.Render("↑/↓ выбор · Enter применить · Esc отмена"))
	}
	return modalStyle.Width(50).Render(b.String())
}

func (m model) renderList(results []search.Result, cursor, w int) string {
	maxVisible := maxInt(1, m.height-6)
	start := maxInt(0, cursor-maxVisible/2)
	end := minInt(len(results), start+maxVisible)
	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := results[i]
		label := truncateRunes(r.Title, w-14) + dimStyle.Render(" ["+r.DurationStr()+"]")
		if i == cursor && m.mode == modeResults {
			lines = append(lines, selectedStyle.Width(w).Render("> "+label))
		} else {
			lines = append(lines, normalStyle.Width(w).Render("  "+label))
		}
	}
	if m.loadingMore {
		lines = append(lines, dimStyle.Render(" "+m.spinner.View()+" загружаем..."))
	} else if m.noMoreResults && cursor == len(results)-1 {
		lines = append(lines, dimStyle.Render(" ✓ все результаты загружены"))
	}
	return borderStyle.Width(w).Render(strings.Join(lines, "\n"))
}

func (m model) renderPreview(r search.Result, w int) string {
	var b strings.Builder
	if art, ok := m.thumbCache[r.ID]; ok {
		if strings.HasPrefix(art, "ERR:") {
			b.WriteString(wordWrap(errorStyle.Render("⚠ "+art[4:]), w-2))
		} else if art != "" {
			b.WriteString(art)
		} else {
			b.WriteString(dimStyle.Render("[превью недоступно]"))
		}
	} else {
		b.WriteString(dimStyle.Render("[загрузка превью…]"))
	}
	b.WriteString("\n")
	b.WriteString(titleStyle.Width(w - 2).Render(truncateRunes(r.Title, w-3)))
	if r.Channel != "" {
		b.WriteString("\n" + infoStyle.Render(" "+r.Channel))
	}
	var meta []string
	if r.ViewCount > 0 {
		meta = append(meta, r.ViewCountStr())
	}
	if r.Duration > 0 {
		meta = append(meta, r.DurationStr())
	}
	if len(meta) > 0 {
		b.WriteString("\n" + dimStyle.Render(" "+strings.Join(meta, "  ·  ")))
	}
	if r.Description != "" {
		b.WriteString("\n" + dimStyle.Render(wordWrap(truncateRunes(r.Description, (w-2)*3), w-3)))
	}
	b.WriteString("\n" + dimStyle.Render("Enter воспроизвести · Tab плейлист · q качество"))
	return borderStyle.Width(w).Render(b.String())
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func wordWrap(s string, width int) string {
	if width <= 0 {
		return s
	}
	var sb strings.Builder
	col := 0
	for i, w := range strings.Fields(s) {
		wl := len([]rune(w))
		if col > 0 && col+1+wl > width {
			sb.WriteByte('\n')
			col = 0
		}
		if i > 0 && col > 0 {
			sb.WriteByte(' ')
			col++
		}
		sb.WriteString(w)
		col += wl
	}
	return sb.String()
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func main() {
	// Перенаправляем все stderr-логи (ytc, зависимости) в папку logs/
	if err := os.MkdirAll("logs", 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "ytc: cannot create logs dir: %v\n", err)
		os.Exit(1)
	}
	logFile, err := os.OpenFile(filepath.Join("logs", "ytc.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ytc: cannot open log file: %v\n", err)
		os.Exit(1)
	}
	defer logFile.Close()
	os.Stderr = logFile

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ytc: config error: %v\n", err)
		os.Exit(1)
	}
	p := tea.NewProgram(newModel(cfg), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "ytc: %v\n", err)
		os.Exit(1)
	}
}
