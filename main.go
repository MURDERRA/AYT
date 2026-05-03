package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"AYT/m/internal/config"
	"AYT/m/internal/player"
	"AYT/m/internal/search"
	"AYT/m/internal/thumbnail"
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
			Bold(true).
			Foreground(highlight).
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
			Border(lipgloss.RoundedBorder()).
			BorderForeground(subtle)

	searchBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(highlight).
			Padding(0, 1)

	searchBoxActiveStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.AdaptiveColor{Light: "#888888", Dark: "#888888"}).
				Padding(0, 1)

	spinnerStyle = lipgloss.NewStyle().Foreground(highlight)

	modalBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(highlight).
				Padding(1, 3).
				Background(lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#1a1a1a"})

	modalErrorStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(errorC).
			Align(lipgloss.Center)

	buttonSelectedStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("#FFFFFF")).
				Background(highlight).
				Padding(0, 3)

	buttonNormalStyle = lipgloss.NewStyle().
				Foreground(subtle).
				Padding(0, 3)

	actionKeyStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(highlight)

	actionDescStyle = lipgloss.NewStyle().
			Foreground(lipgloss.AdaptiveColor{Light: "#444444", Dark: "#AAAAAA"})
)

// ── Messages ──────────────────────────────────────────────────────────────────

type (
	searchDoneMsg struct {
		results  []search.Result
		query    string
		fetched  int
		isAppend bool // true = загрузили ещё, false = новый поиск
	}
	searchErrMsg    struct{ err error }
	thumbReadyMsg   struct{ videoID, art string }
	playbackDoneMsg struct{ err error }

	loadStreamDoneMsg struct {
		video  search.Result
		err    error
		errMsg string
	}

	playlistExecMsg struct {
		playlist []search.Result
		startIdx int
	}
)

// ── View modes ────────────────────────────────────────────────────────────────

type viewMode int

const (
	modeSearch   viewMode = iota // поле ввода активно, все клавиши идут в него
	modeResults                  // выбор из результатов поиска
	modeAction                   // оверлей быстрых действий (Esc из modeSearch)
	modeHelp                     // справка по клавишам
	modePlaylist                 // просмотр плейлиста
	modeSettings                 // настройки
	modeLoading                  // ожидание stream URL
	modeError                    // диалог ошибки
)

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

// ── Model ─────────────────────────────────────────────────────────────────────

type model struct {
	cfg            *config.Config
	thumb          *thumbnail.Renderer
	mode           viewMode
	prevMode       viewMode // для возврата из action/help
	input          textinput.Model
	spinner        spinner.Model
	results        []search.Result
	cursor         int
	searching      bool   // идёт поиск
	loadingMore    bool   // идёт подгрузка
	noMoreResults  bool   // yt-dlp вернул столько же, сколько просили — больше нет
	searchQuery    string // текущий запрос
	fetchedCount   int    // сколько результатов запрашивали у yt-dlp
	playlist       []search.Result
	playlistIdx    int
	playlistName   string
	thumbCache     map[string]string
	thumbWidth     int
	thumbHeight    int
	width          int
	height         int
	errMsg         string // ошибка поиска
	settings       []settingItem
	settingsCursor int
	loadState      *loadingState
	errState       *errorState
}

const loadStep = 50 // сколько добавлять при "загрузить ещё"

func newModel(cfg *config.Config) model {
	ti := textinput.New()
	ti.Placeholder = "Введите запрос и нажмите Enter для поиска..."
	ti.Focus()
	ti.CharLimit = 512

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = spinnerStyle

	cacheDir, _ := os.UserCacheDir()
	th := thumbnail.New(cacheDir+"/ayt/thumbs", cfg.KittyGraphics)

	m := model{
		cfg:         cfg,
		thumb:       th,
		input:       ti,
		spinner:     s,
		thumbCache:  make(map[string]string),
		thumbWidth:  36,
		thumbHeight: 18,
		mode:        modeSearch,
	}
	m.initSettings()
	return m
}

func (m *model) initSettings() {
	m.settings = []settingItem{
		{
			name:  "Window Mode",
			value: m.getWindowModeValue(),
			toggle: func(cfg *config.Config) string {
				cfg.WindowMode = !cfg.WindowMode
				_ = config.Save(cfg)
				if cfg.WindowMode {
					return "separate window"
				}
				return "inline (tct)"
			},
		},
		{
			name:  "Audio Only",
			value: m.getAudioOnlyValue(),
			toggle: func(cfg *config.Config) string {
				cfg.AudioOnly = !cfg.AudioOnly
				_ = config.Save(cfg)
				if cfg.AudioOnly {
					return "yes"
				}
				return "no"
			},
		},
		{
			name:  "Preview",
			value: m.getPreviewValue(),
			toggle: func(cfg *config.Config) string {
				cfg.KittyGraphics = !cfg.KittyGraphics
				_ = config.Save(cfg)
				if cfg.KittyGraphics {
					return "sixel"
				}
				return "symbols"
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

func (m *model) getWindowModeValue() string {
	if m.cfg.WindowMode {
		return "separate window"
	}
	return "inline (tct)"
}
func (m *model) getAudioOnlyValue() string {
	if m.cfg.AudioOnly {
		return "yes"
	}
	return "no"
}
func (m *model) getPreviewValue() string {
	if m.cfg.KittyGraphics {
		return "sixel"
	}
	return "symbols"
}

func (m *model) updateSettingsValues() {
	if len(m.settings) < 4 {
		return
	}
	m.settings[0].value = m.getWindowModeValue()
	m.settings[1].value = m.getAudioOnlyValue()
	m.settings[2].value = m.getPreviewValue()
	m.settings[3].value = m.cfg.Browser
}

func (m *model) rebuildThumb() {
	cacheDir, _ := os.UserCacheDir()
	m.thumb = thumbnail.New(cacheDir+"/ayt/thumbs", m.cfg.KittyGraphics)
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
		m.thumbWidth = clampInt(msg.Width/4-4, 20, 60)
		m.thumbHeight = clampInt(msg.Height/3, 10, 30)

	case tea.KeyMsg:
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
		}

	case searchDoneMsg:
		m.searching = false
		m.errMsg = ""
		m.searchQuery = msg.query
		m.fetchedCount = msg.fetched

		if msg.isAppend {
			// Подгрузка: если yt-dlp вернул не больше чем уже было — больше нет
			if len(msg.results) <= len(m.results) {
				m.noMoreResults = true
			} else {
				m.results = msg.results
				m.noMoreResults = false
			}
		} else {
			// Новый поиск
			m.results = msg.results
			m.cursor = 0
			m.noMoreResults = len(msg.results) < msg.fetched
			if len(m.results) > 0 {
				// Автоматически переходим в режим выбора результатов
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
		m.thumbCache[msg.videoID] = msg.art

	case loadStreamDoneMsg:
		if msg.err != nil {
			m.mode = modeError
			m.errState = &errorState{
				err:     msg.err,
				msg:     msg.errMsg,
				buttons: []string{"Copy", "OK"},
				cursor:  1,
			}
		} else {
			if m.loadState != nil {
				m.mode = m.loadState.prevMode
			} else {
				m.mode = modeResults
			}
			m.loadState = nil
			return m, tea.ExecProcess(player.NewMPVCmd(msg.video, m.cfg), func(err error) tea.Msg {
				return playbackDoneMsg{err}
			})
		}

	case playlistExecMsg:
		cfg := m.cfg
		playlist := msg.playlist
		startIdx := msg.startIdx
		return m, tea.ExecProcess(
			playlistRunner(playlist, startIdx, cfg),
			func(err error) tea.Msg { return playbackDoneMsg{err} },
		)

	case playbackDoneMsg:
		// Возвращаем фокус на поле поиска если в modeSearch
		if m.mode == modeSearch {
			cmds = append(cmds, m.input.Focus())
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)
	}

	// Текстовый ввод обновляем только в режиме поиска
	if m.mode == modeSearch {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

// updateSearch — режим ввода поиска.
// ВСЕ клавиши идут в textinput, кроме:
//   - Esc → modeAction
//   - ↓ → modeResults (если есть результаты)
//   - Enter → запустить поиск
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
		// Если поле пустое — ничего не делаем
		return m, nil
	}

	// Все остальные клавиши идут в textinput
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// updateResults — навигация по результатам поиска.
func (m model) updateResults(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit

	case "esc":
		// Назад в поиск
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
			// Подгрузка ещё результатов при достижении конца
			if m.cursor >= len(m.results)-3 && !m.loadingMore && !m.noMoreResults && m.searchQuery != "" {
				m.loadingMore = true
				newCount := m.fetchedCount + loadStep
				m.fetchedCount = newCount
				cmds = append(cmds, m.cmdSearch(m.searchQuery, newCount, true))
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
			m.playlistName = "Search Results"
			m.mode = modePlaylist
		}

	case "/":
		// Вернуться к поиску, очистить поле для нового запроса
		m.mode = modeSearch
		m.input.Focus()
		m.input.SetValue("")
		return m, textinput.Blink

	case "s":
		m.prevMode = modeResults
		m.mode = modeSettings
		m.updateSettingsValues()
	}

	return m, tea.Batch(cmds...)
}

// updateAction — оверлей быстрых действий (после Esc из поиска).
func (m model) updateAction(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q", "Q":
		return m, tea.Quit

	case "esc":
		// Назад в предыдущий режим
		m.mode = m.prevMode
		if m.mode == modeSearch {
			m.input.Focus()
			return m, textinput.Blink
		}
		return m, nil

	case "s", "S":
		m.prevMode = modeAction
		m.mode = modeSettings
		m.updateSettingsValues()
		return m, nil

	case "?", "h", "H":
		m.prevMode = modeAction
		m.mode = modeHelp
		return m, nil

	case "/":
		// Новый поиск
		m.mode = modeSearch
		m.input.Focus()
		m.input.SetValue("")
		return m, textinput.Blink

	case "r":
		// Вернуться к результатам если они есть
		if len(m.results) > 0 {
			m.mode = modeResults
			return m, nil
		}
		m.mode = modeSearch
		m.input.Focus()
		return m, textinput.Blink
	}

	return m, nil
}

// updateHelp — окно справки.
func (m model) updateHelp(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "?", "h":
		m.mode = m.prevMode
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m model) updatePlaylist(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.mode = modeResults
		return m, tea.Batch(cmds...)
	case "up", "k":
		if m.playlistIdx > 0 {
			m.playlistIdx--
			cmds = append(cmds, m.cmdFetchThumbFor(m.playlist[m.playlistIdx]))
		}
	case "down", "j":
		if m.playlistIdx < len(m.playlist)-1 {
			m.playlistIdx++
			cmds = append(cmds, m.cmdFetchThumbFor(m.playlist[m.playlistIdx]))
		}
	case "enter", " ", "p":
		if len(m.playlist) > 0 {
			return m.startVideoLoading(m.playlist[m.playlistIdx])
		}
	case "P":
		if len(m.playlist) > 0 {
			return m, func() tea.Msg {
				return playlistExecMsg{playlist: m.playlist, startIdx: m.playlistIdx}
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
		return m, nil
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
		m.mode = modeResults
		m.errState = nil
		return m, nil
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
			m.mode = modeResults
			m.errState = nil
		}
	}
	return m, nil
}

// ── Commands ──────────────────────────────────────────────────────────────────

// cmdSearch запрашивает `count` результатов для query.
// isAppend=true означает подгрузку ещё к существующим результатам.
func (m model) cmdSearch(query string, count int, isAppend bool) tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		results, err := search.Search(ctx, query, count, "", cfg.Browser)
		if err != nil {
			return searchErrMsg{err}
		}
		return searchDoneMsg{
			results:  results,
			query:    query,
			fetched:  count,
			isAppend: isAppend,
		}
	}
}

func (m model) cmdFetchThumb(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.results) {
		return nil
	}
	return m.cmdFetchThumbFor(m.results[idx])
}

func (m model) cmdFetchThumbFor(r search.Result) tea.Cmd {
	if _, ok := m.thumbCache[r.ID]; ok {
		return nil
	}
	th := m.thumb
	tw, thr := m.thumbWidth, m.thumbHeight
	return func() tea.Msg {
		art, _ := th.Render(r.ThumbnailURL, tw, thr)
		return thumbReadyMsg{videoID: r.ID, art: art}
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
		type res struct{ vs, as string; err error }
		ch := make(chan res, 1)
		go func() {
			vs, as, err := search.StreamURL(ctx, video.URL, cfg.AudioOnly, "", cfg.Browser)
			ch <- res{vs, as, err}
		}()
		select {
		case <-ctx.Done():
			return loadStreamDoneMsg{video: video, err: ctx.Err(), errMsg: "Cancelled"}
		case r := <-ch:
			if r.err != nil {
				return loadStreamDoneMsg{
					video:  video,
					err:    r.err,
					errMsg: fmt.Sprintf("yt-dlp error: %v", r.err),
				}
			}
			video.VideoStream = r.vs
			video.AudioStream = r.as
			return loadStreamDoneMsg{video: video}
		}
	}
}

// ── View ──────────────────────────────────────────────────────────────────────

func (m model) View() string {
	if m.width == 0 {
		return "Initializing..."
	}

	// Модальные оверлеи поверх базового view
	switch m.mode {
	case modeLoading:
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.viewLoading())
	case modeError:
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.viewError())
	case modeAction:
		base := m.viewBase()
		overlay := m.viewAction()
		return overlayCenter(base, overlay, m.width, m.height)
	case modeHelp:
		base := m.viewBase()
		overlay := m.viewHelp()
		return overlayCenter(base, overlay, m.width, m.height)
	}

	return m.viewBase()
}

// viewBase рисует основной экран в зависимости от режима.
func (m model) viewBase() string {
	switch m.mode {
	case modePlaylist:
		return m.viewPlaylist()
	case modeSettings:
		return m.viewSettings()
	default:
		return m.viewSearchResults()
	}
}

// viewSearchResults — единый экран поиска + результатов.
func (m model) viewSearchResults() string {
	var b strings.Builder

	// Строка поиска — рамка подсвечивается когда активна
	inputView := m.input.View()
	var searchBox string
	if m.mode == modeSearch {
		searchBox = searchBoxStyle.Width(m.width - 4).Render(inputView)
	} else {
		searchBox = searchBoxActiveStyle.Width(m.width - 4).Render(inputView)
	}
	b.WriteString(searchBox + "\n")

	// Подсказка под строкой поиска
	if m.mode == modeSearch {
		if m.searching {
			b.WriteString(" " + m.spinner.View() + " Поиск...\n")
		} else if m.errMsg != "" {
			b.WriteString(" " + errorStyle.Render("✗ "+m.errMsg) + "\n")
		} else if len(m.results) == 0 {
			b.WriteString(" " + dimStyle.Render("Enter — поиск  ·  ↓ — к результатам  ·  Esc — меню действий") + "\n")
		} else {
			b.WriteString(" " + dimStyle.Render(fmt.Sprintf("%d результатов  ·  ↓ — к результатам  ·  Esc — меню", len(m.results))) + "\n")
		}
	} else {
		// modeResults: показываем статус справа
		statusParts := []string{}
		if m.loadingMore {
			statusParts = append(statusParts, m.spinner.View()+" загружаем ещё...")
		} else if m.noMoreResults {
			statusParts = append(statusParts, okStyle.Render("✓ все результаты загружены"))
		}
		status := ""
		if len(statusParts) > 0 {
			status = " · " + strings.Join(statusParts, " ")
		}
		b.WriteString(" " + dimStyle.Render(fmt.Sprintf(
			"%d результатов%s  ·  ↑/↓ навигация  ·  Enter воспроизвести  ·  / новый поиск  ·  Esc меню",
			len(m.results), status)) + "\n")
	}

	if len(m.results) == 0 {
		return b.String()
	}

	// Список + превью
	listW := m.width * 2 / 3
	prevW := m.width - listW - 3
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
		m.renderList(m.results, m.cursor, listW),
		" ",
		m.renderPreview(m.results[m.cursor], prevW),
	))
	return b.String()
}

func (m model) viewLoading() string {
	var b strings.Builder
	b.WriteString(m.spinner.View() + " Получаем stream URL...\n\n")
	if m.loadState != nil && m.loadState.video.Title != "" {
		b.WriteString(dimStyle.Render(truncateRunes(m.loadState.video.Title, 44)) + "\n\n")
	}
	b.WriteString(dimStyle.Render("Esc для отмены"))
	return modalBorderStyle.Width(52).Render(b.String())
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
	b.WriteString(dimStyle.Render("\nEnter/Space выбрать  ·  ←/→ переключить"))
	return modalBorderStyle.Width(60).Render(b.String())
}

// viewAction — оверлей меню быстрых действий.
func (m model) viewAction() string {
	type kv struct{ key, desc string }
	actions := []kv{
		{"/", "новый поиск"},
		{"s", "настройки"},
		{"?  h", "справка по клавишам"},
		{"q", "выход"},
		{"Esc", "назад"},
	}
	if len(m.results) > 0 {
		actions = append([]kv{{"r", "к результатам"}}, actions...)
	}

	var b strings.Builder
	b.WriteString(titleStyle.Render("Действия") + "\n\n")
	for _, a := range actions {
		b.WriteString(
			actionKeyStyle.Render(fmt.Sprintf("%-8s", a.key)) +
				"  " + actionDescStyle.Render(a.desc) + "\n",
		)
	}
	return modalBorderStyle.Width(36).Render(b.String())
}

// viewHelp — справка по всем клавишам.
func (m model) viewHelp() string {
	type section struct {
		title string
		items []struct{ key, desc string }
	}
	sections := []section{
		{
			title: "Поиск",
			items: []struct{ key, desc string }{
				{"Enter", "запустить поиск"},
				{"↓", "перейти к результатам"},
				{"Esc", "открыть меню действий"},
			},
		},
		{
			title: "Результаты",
			items: []struct{ key, desc string }{
				{"↑  ↓  j  k", "навигация"},
				{"Enter  p  Space", "воспроизвести"},
				{"Tab", "открыть как плейлист"},
				{"/", "новый поиск"},
				{"s", "настройки"},
				{"Esc", "меню действий"},
			},
		},
		{
			title: "Плейлист",
			items: []struct{ key, desc string }{
				{"↑  ↓  j  k", "навигация"},
				{"Enter  p", "воспроизвести"},
				{"P", "воспроизвести всё с текущего"},
				{"Esc  q", "назад"},
			},
		},
		{
			title: "Общие",
			items: []struct{ key, desc string }{
				{"?  h", "эта справка"},
				{"Ctrl+C", "выход"},
			},
		},
	}

	var b strings.Builder
	b.WriteString(titleStyle.Render("Справка по клавишам") + "\n\n")
	for _, sec := range sections {
		b.WriteString(infoStyle.Render(sec.title) + "\n")
		for _, item := range sec.items {
			b.WriteString(
				"  " + actionKeyStyle.Render(fmt.Sprintf("%-18s", item.key)) +
					actionDescStyle.Render(item.desc) + "\n",
			)
		}
		b.WriteString("\n")
	}
	b.WriteString(dimStyle.Render("Esc / q / ? — закрыть"))
	return modalBorderStyle.Width(52).Render(b.String())
}

func (m model) viewPlaylist() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Плейлист: "+m.playlistName) + " " +
		dimStyle.Render(fmt.Sprintf("%d видео", len(m.playlist))) + "\n\n")

	listW := m.width * 2 / 3
	prevW := m.width - listW - 3
	maxVisible := maxInt(1, m.height-6)
	start := maxInt(0, m.playlistIdx-maxVisible/2)
	end := minInt(len(m.playlist), start+maxVisible)

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := m.playlist[i]
		label := fmt.Sprintf("%3d. %s %s", i+1,
			truncateRunes(r.Title, listW-16),
			dimStyle.Render("["+r.DurationStr()+"]"))
		if i == m.playlistIdx {
			lines = append(lines, selectedStyle.Width(listW).Render("> "+label))
		} else {
			lines = append(lines, normalStyle.Width(listW).Render(" "+label))
		}
	}
	list := borderStyle.Width(listW).Render(strings.Join(lines, "\n"))
	var prev string
	if m.playlistIdx < len(m.playlist) {
		prev = m.renderPreview(m.playlist[m.playlistIdx], prevW)
	}
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, list, " ", prev))
	b.WriteString("\n" + dimStyle.Render(" Enter/p воспроизвести  ·  P воспроизвести всё  ·  Esc назад"))
	return b.String()
}

func (m model) viewSettings() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Настройки") + "\n\n")
	for i, s := range m.settings {
		line := fmt.Sprintf("%-20s %s", s.name, infoStyle.Render(s.value))
		if i == m.settingsCursor {
			b.WriteString(selectedStyle.Width(m.width - 4).Render("> " + line))
		} else {
			b.WriteString(normalStyle.Width(m.width - 4).Render(" "+line))
		}
		b.WriteByte('\n')
	}
	b.WriteString("\n" + dimStyle.Render(" ↑/↓ выбор  ·  Enter/Space переключить  ·  Esc назад"))
	return b.String()
}

func (m model) renderList(results []search.Result, cursor, width int) string {
	maxVisible := maxInt(1, m.height-5)
	start := maxInt(0, cursor-maxVisible/2)
	end := minInt(len(results), start+maxVisible)
	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := results[i]
		marker := "  "
		if i == cursor && m.mode == modeResults {
			marker = "> "
		}
		label := truncateRunes(r.Title, width-14) + dimStyle.Render(" ["+r.DurationStr()+"]")
		if i == cursor && m.mode == modeResults {
			lines = append(lines, selectedStyle.Width(width).Render(marker+label))
		} else {
			lines = append(lines, normalStyle.Width(width).Render(marker+label))
		}
	}
	// Индикатор подгрузки в конце списка
	if m.loadingMore {
		lines = append(lines, dimStyle.Render(" "+m.spinner.View()+" загружаем ещё..."))
	} else if m.noMoreResults && cursor == len(results)-1 {
		lines = append(lines, dimStyle.Render(" ✓ больше результатов нет"))
	}
	return borderStyle.Width(width).Render(strings.Join(lines, "\n"))
}

func (m model) renderPreview(r search.Result, width int) string {
	var parts []string
	if art, ok := m.thumbCache[r.ID]; ok {
		if art != "" {
			parts = append(parts, art)
		} else {
			parts = append(parts, dimStyle.Render("[превью недоступно]"))
		}
	} else {
		parts = append(parts, dimStyle.Render("[загрузка превью…]"))
	}
	parts = append(parts, titleStyle.Width(width).Render(truncateRunes(r.Title, width-2)))
	if r.Channel != "" {
		parts = append(parts, infoStyle.Render(" "+r.Channel))
	}
	if r.ViewCount > 0 {
		parts = append(parts, dimStyle.Render(" "+r.ViewCountStr()))
	}
	if r.Duration > 0 {
		parts = append(parts, dimStyle.Render(" "+r.DurationStr()))
	}
	if r.Description != "" {
		desc := truncateRunes(r.Description, width*4)
		parts = append(parts, "\n"+dimStyle.Render(wordWrap(desc, width-2)))
	}
	parts = append(parts, "\n"+dimStyle.Render("Enter воспроизвести  ·  Tab плейлист"))
	return borderStyle.Width(width).Render(strings.Join(parts, "\n"))
}

// overlayCenter рисует overlay поверх base по центру (простое наложение через Place).
func overlayCenter(base, overlay string, w, h int) string {
	// lipgloss.Place помещает overlay по центру поверх пустого фона.
	// Для реального оверлея нужна отдельная библиотека, но для нашего TUI
	// достаточно просто показать оверлей — base будет видна как "размытый" фон.
	_ = base
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, overlay)
}

// ── Playlist runner ───────────────────────────────────────────────────────────

func playlistRunner(playlist []search.Result, startIdx int, cfg *config.Config) *exec.Cmd {
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\n")
	for i := startIdx; i < len(playlist); i++ {
		video := playlist[i]
		format := "bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best"
		if cfg.AudioOnly {
			format = "bestaudio[ext=m4a]/bestaudio/best"
		}
		ytArgs := fmt.Sprintf("yt-dlp -g -f %s --no-warnings --quiet", shellQ(format))
		if cfg.Browser != "" {
			ytArgs += " --cookies-from-browser " + shellQ(cfg.Browser)
		}
		ytArgs += " " + shellQ(video.URL)
		mpvArgs := buildMPVArgsShell(video.Title, cfg)
		sb.WriteString(fmt.Sprintf(
			"printf '\\033[1mPlaying: %%s\\033[0m\\n' %s\n"+
				"_U=$(%s) || { printf 'Skip: %%s\\n' %s; continue 2>/dev/null || true; }\n"+
				"_V=$(printf '%%s' \"$_U\" | head -1)\n"+
				"_A=$(printf '%%s' \"$_U\" | sed -n '2p')\n"+
				"if [ -n \"$_A\" ] && [ \"$_A\" != \"$_V\" ]; then\n"+
				"  mpv %s --audio-file=\"$_A\" \"$_V\"\n"+
				"else\n"+
				"  mpv %s \"$_V\"\n"+
				"fi\n",
			shellQ(video.Title), ytArgs, shellQ(video.Title), mpvArgs, mpvArgs,
		))
	}
	tmp, err := os.CreateTemp("", "ayt-playlist-*.sh")
	if err != nil {
		return exec.Command("sh", "-c", "echo 'AYT: cannot create playlist script'; sleep 2")
	}
	tmp.WriteString(sb.String())
	tmp.Close()
	os.Chmod(tmp.Name(), 0o700)
	return exec.Command("sh", tmp.Name())
}

func buildMPVArgsShell(title string, cfg *config.Config) string {
	args := fmt.Sprintf("--title=%s --really-quiet", shellQ(title))
	if cfg.AudioOnly {
		args += " --no-video"
	} else if !cfg.WindowMode {
		args += " --vo=tct"
	}
	for _, a := range cfg.MPVArgs {
		args += " " + shellQ(a)
	}
	return args
}

func shellQ(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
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

// ── Entry point ───────────────────────────────────────────────────────────────

func main() {
	cleanupOldPlaylists()
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "AYT: config error: %v\n", err)
		os.Exit(1)
	}
	p := tea.NewProgram(newModel(cfg), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "AYT: %v\n", err)
		os.Exit(1)
	}
}

func cleanupOldPlaylists() {
	tmpDir := os.TempDir()
	entries, _ := os.ReadDir(tmpDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "ayt-playlist-") && strings.HasSuffix(e.Name(), ".sh") {
			os.Remove(tmpDir + "/" + e.Name())
		}
	}
}
