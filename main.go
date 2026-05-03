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

	borderStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(subtle)

	searchBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(highlight).
			Padding(0, 1)

	spinnerStyle = lipgloss.NewStyle().Foreground(highlight)

	modalBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(highlight).
				Padding(2, 4).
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
)

// ── Messages ──────────────────────────────────────────────────────────────────

type (
	searchDoneMsg   struct{ results []search.Result }
	searchErrMsg    struct{ err error }
	thumbReadyMsg   struct{ videoID, art string }
	playbackDoneMsg struct{ err error }

	// loadStreamDoneMsg: stream URL разрешён, video содержит VideoStream/AudioStream
	loadStreamDoneMsg struct {
		video  search.Result
		err    error
		errMsg string
	}

	// playlistExecMsg: сигнал запустить плейлист через tea.ExecProcess
	playlistExecMsg struct {
		playlist []search.Result
		startIdx int
	}
)

// ── View modes ────────────────────────────────────────────────────────────────

type viewMode int

const (
	modeSearch viewMode = iota
	modePlaylist
	modeSettings
	modeLoading
	modeError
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
	input          textinput.Model
	spinner        spinner.Model
	results        []search.Result
	cursor         int
	loading        bool
	loadMsg        string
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
}

func newModel(cfg *config.Config) model {
	ti := textinput.New()
	ti.Placeholder = "Search / paste video or playlist URL..."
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
				// cycle: sixel → symbols → sixel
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
	m.thumbCache = make(map[string]string) // сброс кеша при смене протокола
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
		m.loading = false
		m.results = msg.results
		m.cursor = 0
		m.errMsg = ""
		if len(m.results) > 0 {
			cmds = append(cmds, m.cmdFetchThumb(0))
		}

	case searchErrMsg:
		m.loading = false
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
				m.mode = modeSearch
			}
			m.loadState = nil
			// ── КЛЮЧЕВОЕ: stream URL уже в msg.video.VideoStream ──
			// tea.ExecProcess приостанавливает TUI, запускает mpv, затем восстанавливает.
			// mpv НЕ вызывает yt-dlp — зависания нет.
			return m, tea.ExecProcess(player.NewMPVCmd(msg.video, m.cfg), func(err error) tea.Msg {
				return playbackDoneMsg{err}
			})
		}

	// playlistExecMsg: запускаем плейлист через tea.ExecProcess
	// ── КЛЮЧЕВОЕ для плейлиста ──────────────────────────────────────────────
	// PlayPlaylist должен идти через tea.ExecProcess, а НЕ через обычную горутину.
	// В горутине mpv не получает терминал → видео не воспроизводится.
	// tea.ExecProcess приостанавливает bubbletea и передаёт терминал процессу.
	case playlistExecMsg:
		cfg := m.cfg
		playlist := msg.playlist
		startIdx := msg.startIdx
		return m, tea.ExecProcess(
			playlistRunner(playlist, startIdx, cfg),
			func(err error) tea.Msg { return playbackDoneMsg{err} },
		)

	case playbackDoneMsg:
		cmds = append(cmds, m.input.Focus())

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

func (m model) updateSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "q":
		if m.input.Value() == "" {
			return m, tea.Quit
		}
	case "enter":
		if len(m.results) > 0 && !m.loading {
			return m.startVideoLoading(m.results[m.cursor])
		}
		q := strings.TrimSpace(m.input.Value())
		if q != "" && !m.loading {
			m.loading = true
			m.loadMsg = "Searching..."
			m.results = nil
			m.cursor = 0
			return m, m.cmdSearch(q)
		}
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
			cmds = append(cmds, m.cmdFetchThumb(m.cursor))
		}
	case "down", "j":
		if m.cursor < len(m.results)-1 {
			m.cursor++
			cmds = append(cmds, m.cmdFetchThumb(m.cursor))
		}
	case " ", "p":
		if len(m.results) > 0 && !m.loading {
			return m.startVideoLoading(m.results[m.cursor])
		}
	case "tab":
		if len(m.results) > 0 {
			m.playlist = m.results
			m.playlistIdx = m.cursor
			m.playlistName = "Search Results"
			m.mode = modePlaylist
		}
	case "s":
		m.mode = modeSettings
		m.updateSettingsValues()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	cmds = append(cmds, cmd)
	return m, tea.Batch(cmds...)
}

func (m model) updatePlaylist(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.mode = modeSearch
		return m, m.input.Focus()
	case "up", "k":
		if m.playlistIdx > 0 {
			m.playlistIdx--
			return m, m.cmdFetchThumbFor(m.playlist[m.playlistIdx])
		}
	case "down", "j":
		if m.playlistIdx < len(m.playlist)-1 {
			m.playlistIdx++
			return m, m.cmdFetchThumbFor(m.playlist[m.playlistIdx])
		}
	case "enter", " ", "p":
		if len(m.playlist) > 0 && !m.loading {
			return m.startVideoLoading(m.playlist[m.playlistIdx])
		}
	case "P":
		// Запустить весь плейлист с текущей позиции через tea.ExecProcess
		if len(m.playlist) > 0 {
			return m, func() tea.Msg {
				return playlistExecMsg{
					playlist: m.playlist,
					startIdx: m.playlistIdx,
				}
			}
		}
	}
	return m, nil
}

func (m model) updateSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.mode = modeSearch
		return m, m.input.Focus()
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
		prevMode := modeSearch
		if m.loadState != nil {
			prevMode = m.loadState.prevMode
		}
		m.mode = prevMode
		m.loadState = nil
		return m, m.input.Focus()
	}
	return m, nil
}

func (m model) updateError(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.mode = modeSearch
		m.errState = nil
		return m, m.input.Focus()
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
			m.mode = modeSearch
			m.errState = nil
			return m, m.input.Focus()
		}
	}
	return m, nil
}

// ── Commands ──────────────────────────────────────────────────────────────────

func (m model) cmdSearch(query string) tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		results, err := search.Search(ctx, query, cfg.MaxResults, "", cfg.Browser)
		if err != nil {
			return searchErrMsg{err}
		}
		return searchDoneMsg{results}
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

// cmdLoadStream разрешает stream URL в фоновой горутине.
// Результат сохраняется в video.VideoStream и video.AudioStream.
// После этого main.go вызывает tea.ExecProcess(player.NewMPVCmd(video)) —
// mpv стартует мгновенно без повторного вызова yt-dlp.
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

// playlistRunner возвращает *exec.Cmd-обёртку для tea.ExecProcess.
// tea.ExecProcess ожидает *exec.Cmd, поэтому мы оборачиваем PlayPlaylist
// в скрипт через os.StartProcess или используем helper-команду.
//
// Проблема: tea.ExecProcess принимает *exec.Cmd и запускает ровно одну команду.
// Для плейлиста нам нужно запустить несколько mpv последовательно.
// Решение: запускаем сам бинарь ayt с флагом --playlist-mode как отдельный процесс,
// или — проще — используем sh -c с командами через ; .
// Но URLs нам нужны динамически (yt-dlp). Поэтому используем другой подход:
// запускаем специальный playlist-wrapper скрипт в /tmp.
func playlistRunner(playlist []search.Result, startIdx int, cfg *config.Config) *exec.Cmd {
	// Генерируем shell-скрипт для последовательного воспроизведения
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\nset -e\n")

	for i := startIdx; i < len(playlist); i++ {
		video := playlist[i]
		// Каждое видео: сначала yt-dlp для получения URL, потом mpv
		format := "bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best"
		if cfg.AudioOnly {
			format = "bestaudio[ext=m4a]/bestaudio/best"
		}

		ytdlpArgs := fmt.Sprintf("yt-dlp -g -f %q --no-warnings --quiet", format)
		if cfg.Browser != "" {
			ytdlpArgs += fmt.Sprintf(" --cookies-from-browser %q", cfg.Browser)
		}
		ytdlpArgs += fmt.Sprintf(" %q", video.URL)

		mpvArgs := buildMPVArgsShell(video.Title, cfg)

		sb.WriteString(fmt.Sprintf(
			"echo 'Playing: %s'\n"+
				"_URLS=$(%s) || { echo 'Skip: %s'; continue 2>/dev/null || true; }\n"+
				"_VID=$(echo \"$_URLS\" | head -1)\n"+
				"_AUD=$(echo \"$_URLS\" | tail -n +2 | head -1)\n"+
				"if [ -n \"$_AUD\" ] && [ \"$_AUD\" != \"$_VID\" ]; then\n"+
				"  mpv %s --audio-file=\"$_AUD\" \"$_VID\"\n"+
				"else\n"+
				"  mpv %s \"$_VID\"\n"+
				"fi\n",
			shellEscape(video.Title),
			ytdlpArgs,
			shellEscape(video.Title),
			mpvArgs,
			mpvArgs,
		))
	}

	// Записываем скрипт во временный файл
	tmpFile, err := os.CreateTemp("", "ayt-playlist-*.sh")
	if err != nil {
		return exec.Command("sh", "-c", "echo 'AYT: cannot create playlist script'; sleep 2")
	}
	tmpFile.WriteString(sb.String())
	tmpFile.Close()
	os.Chmod(tmpFile.Name(), 0o700)

	// Удалим файл после выхода через trap внутри скрипта — нет, проще через wrapper
	cmd := exec.Command("sh", tmpFile.Name())
	// Cleanup скрипта после завершения — через отдельную горутину не получится
	// (tea.ExecProcess уже блокирует), поэтому просто оставим в /tmp до следующего запуска
	// и удалим в начале следующего Init или при старте программы.
	_ = tmpFile.Name() // TODO: cleanup on next run
	return cmd
}

func buildMPVArgsShell(title string, cfg *config.Config) string {
	args := fmt.Sprintf("--title=%q --really-quiet", title)
	if cfg.AudioOnly {
		args += " --no-video"
	} else if !cfg.WindowMode {
		args += " --vo=tct"
	}
	for _, a := range cfg.MPVArgs {
		args += " " + shellEscape(a)
	}
	return args
}

func shellEscape(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// ── View ──────────────────────────────────────────────────────────────────────

func (m model) View() string {
	if m.width == 0 {
		return "Initializing..."
	}
	if m.mode == modeLoading {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			m.viewLoading())
	}
	if m.mode == modeError {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			m.viewError())
	}
	switch m.mode {
	case modePlaylist:
		return m.viewPlaylist()
	case modeSettings:
		return m.viewSettings()
	default:
		return m.viewSearch()
	}
}

func (m model) viewLoading() string {
	var b strings.Builder
	b.WriteString(m.spinner.View() + " Resolving stream URL...\n\n")
	if m.loadState != nil && m.loadState.video.Title != "" {
		b.WriteString(dimStyle.Render(truncateRunes(m.loadState.video.Title, 44)) + "\n\n")
	}
	b.WriteString(dimStyle.Render("Esc/q to cancel"))
	return modalBorderStyle.Width(52).Render(b.String())
}

func (m model) viewError() string {
	if m.errState == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(modalErrorStyle.Render("Error") + "\n\n")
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
	b.WriteString(dimStyle.Render("\nEnter/Space to select"))
	return modalBorderStyle.Width(60).Render(b.String())
}

func (m model) viewSearch() string {
	var b strings.Builder
	b.WriteString(searchBoxStyle.Width(m.width - 4).Render(m.input.View()))
	b.WriteByte('\n')

	if m.loading {
		b.WriteString("\n " + m.spinner.View() + " " + m.loadMsg + "\n")
		return b.String()
	}
	if m.errMsg != "" {
		b.WriteString("\n " + errorStyle.Render("Error: "+m.errMsg) + "\n")
		return b.String()
	}
	if len(m.results) == 0 {
		b.WriteString(dimStyle.Render("\n Type query and press Enter — or paste video/playlist URL\n"))
		b.WriteString(dimStyle.Render(" ↑/↓ navigate  ·  p/Enter play  ·  Tab playlist  ·  s settings  ·  q quit\n"))
		return b.String()
	}

	listW := m.width * 2 / 3
	prevW := m.width - listW - 3
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
		m.renderList(m.results, m.cursor, listW),
		" ",
		m.renderPreview(m.results[m.cursor], prevW),
	))
	return b.String()
}

func (m model) viewPlaylist() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Playlist: "+m.playlistName) + " " +
		dimStyle.Render(fmt.Sprintf("%d videos", len(m.playlist))) + "\n\n")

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
	b.WriteString("\n" + dimStyle.Render(" Enter/p play  ·  P play all from here  ·  Esc back"))
	return b.String()
}

func (m model) viewSettings() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Settings") + "\n\n")
	for i, s := range m.settings {
		line := fmt.Sprintf("%-20s %s", s.name, infoStyle.Render(s.value))
		if i == m.settingsCursor {
			b.WriteString(selectedStyle.Width(m.width - 4).Render("> " + line))
		} else {
			b.WriteString(normalStyle.Width(m.width - 4).Render(" " + line))
		}
		b.WriteByte('\n')
	}
	b.WriteString("\n" + dimStyle.Render(" ↑/↓ select  ·  Enter/Space toggle  ·  Esc back"))
	return b.String()
}

func (m model) renderList(results []search.Result, cursor, width int) string {
	maxVisible := maxInt(1, m.height-5)
	start := maxInt(0, cursor-maxVisible/2)
	end := minInt(len(results), start+maxVisible)
	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := results[i]
		label := truncateRunes(r.Title, width-12) + dimStyle.Render(" ["+r.DurationStr()+"]")
		if i == cursor {
			lines = append(lines, selectedStyle.Width(width).Render("> "+label))
		} else {
			lines = append(lines, normalStyle.Width(width).Render(" "+label))
		}
	}
	return borderStyle.Width(width).Render(strings.Join(lines, "\n"))
}

func (m model) renderPreview(r search.Result, width int) string {
	var parts []string

	if art, ok := m.thumbCache[r.ID]; ok {
		if art != "" {
			// Sixel/ANSI выводим как есть — bubbletea пропускает escape-коды
			parts = append(parts, art)
		} else {
			parts = append(parts, dimStyle.Render("[preview unavailable]"))
		}
	} else {
		parts = append(parts, dimStyle.Render("[loading preview…]"))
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
	parts = append(parts, "\n"+dimStyle.Render("p/Enter play  ·  Tab playlist  ·  s settings"))
	return borderStyle.Width(width).Render(strings.Join(parts, "\n"))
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
	// Чистим старые playlist-скрипты из /tmp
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
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "ayt-playlist-") && strings.HasSuffix(e.Name(), ".sh") {
			os.Remove(tmpDir + "/" + e.Name())
		}
	}
}
