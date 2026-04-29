package main

import (
	"context"
	"fmt"
	"os"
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

// Styles

var (
	subtle    = lipgloss.AdaptiveColor{Light: "#9B9B9B", Dark: "#5C5C5C"}
	highlight = lipgloss.AdaptiveColor{Light: "#E53935", Dark: "#FF6B6B"}
	special   = lipgloss.AdaptiveColor{Light: "#FF6600", Dark: "#FF8C42"}
	success   = lipgloss.AdaptiveColor{Light: "#2E7D32", Dark: "#4CAF50"}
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

	dimStyle     = lipgloss.NewStyle().Foreground(subtle)
	infoStyle    = lipgloss.NewStyle().Foreground(special)
	successStyle = lipgloss.NewStyle().Foreground(success)
	errorStyle   = lipgloss.NewStyle().Foreground(errorC)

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

	modalTitleStyle = lipgloss.NewStyle().
		Bold(true).
		Foreground(highlight).
		Align(lipgloss.Center)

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

// Messages

type (
	searchDoneMsg     struct{ results []search.Result }
	searchErrMsg      struct{ err error }
	thumbReadyMsg     struct{ videoID, art string }
	playbackDoneMsg   struct{ err error }
	loadStreamDoneMsg struct {
		video  search.Result
		err    error
		errMsg string
	}
)

// View modes

type viewMode int

const (
	modeSearch viewMode = iota
	modePlaylist
	modeSettings
	modeLoading
	modeError
)

type loadingState struct {
	cancel context.CancelFunc
	video  search.Result
	msg    string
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

// Model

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
	quitting       bool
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
		cfg:        cfg,
		thumb:      th,
		input:      ti,
		spinner:    s,
		thumbCache: make(map[string]string),
		thumbWidth: 36,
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
				return "in terminal"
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
			name:  "Kitty Graphics",
			value: m.getKittyGraphicsValue(),
			toggle: func(cfg *config.Config) string {
				cfg.KittyGraphics = !cfg.KittyGraphics
				_ = config.Save(cfg)
				if cfg.KittyGraphics {
					return "enabled"
				}
				return "disabled"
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
	return "in terminal"
}

func (m *model) getAudioOnlyValue() string {
	if m.cfg.AudioOnly {
		return "yes"
	}
	return "no"
}

func (m *model) getKittyGraphicsValue() string {
	if m.cfg.KittyGraphics {
		return "enabled"
	}
	return "disabled"
}

func (m *model) updateSettingsValues() {
	if len(m.settings) == 0 {
		return
	}
	m.settings[0].value = m.getWindowModeValue()
	m.settings[1].value = m.getAudioOnlyValue()
	m.settings[2].value = m.getKittyGraphicsValue()
	m.settings[3].value = m.cfg.Browser
}

// Init

func (m model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, m.spinner.Tick)
}

// Update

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
			return m, m.cmdPlayWithCmd(msg.video)
		}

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
		m.input.Blur()
		m.quitting = true
		return m, tea.Quit

	case "q":
		if m.input.Value() == "" {
			m.input.Blur()
			m.quitting = true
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
	var cmds []tea.Cmd

	switch msg.String() {
	case "ctrl+c":
		m.input.Blur()
		m.quitting = true
		return m, tea.Quit

	case "esc", "q":
		m.mode = modeSearch
		cmds = append(cmds, m.input.Focus())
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
		if len(m.playlist) > 0 && !m.loading {
			return m.startVideoLoading(m.playlist[m.playlistIdx])
		}

	case "P":
		if len(m.playlist) > 0 && !m.loading {
			return m, m.cmdPlayAll(m.playlistIdx)
		}
	}

	return m, tea.Batch(cmds...)
}

func (m model) updateSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg.String() {
	case "ctrl+c":
		m.input.Blur()
		m.quitting = true
		return m, tea.Quit

	case "esc", "q":
		m.mode = modeSearch
		cmds = append(cmds, m.input.Focus())
		return m, tea.Batch(cmds...)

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
			cacheDir, _ := os.UserCacheDir()
			m.thumb = thumbnail.New(cacheDir+"/ayt/thumbs", m.cfg.KittyGraphics)
		}
	}

	return m, tea.Batch(cmds...)
}

func (m model) updateLoading(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg.String() {
	case "ctrl+c":
		if m.loadState != nil && m.loadState.cancel != nil {
			m.loadState.cancel()
		}
		if m.loadState != nil {
			m.mode = m.loadState.prevMode
		} else {
			m.mode = modeSearch
		}
		m.loadState = nil
		cmds = append(cmds, m.input.Focus())
		return m, tea.Batch(cmds...)

	case "esc", "q":
		if m.loadState != nil && m.loadState.cancel != nil {
			m.loadState.cancel()
		}
		if m.loadState != nil {
			m.mode = m.loadState.prevMode
		} else {
			m.mode = modeSearch
		}
		m.loadState = nil
		cmds = append(cmds, m.input.Focus())
		return m, tea.Batch(cmds...)
	}

	return m, tea.Batch(cmds...)
}

func (m model) updateError(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg.String() {
	case "ctrl+c":
		m.mode = modeSearch
		m.errState = nil
		cmds = append(cmds, m.input.Focus())
		return m, tea.Quit

	case "esc":
		m.mode = modeSearch
		m.errState = nil
		cmds = append(cmds, m.input.Focus())
		return m, tea.Batch(cmds...)

	case "left", "h":
		if m.errState != nil {
			m.errState.cursor = maxInt(0, m.errState.cursor-1)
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
			cmds = append(cmds, m.input.Focus())
			return m, tea.Batch(cmds...)
		}
	}

	return m, tea.Batch(cmds...)
}

// Commands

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
	m.loadState = &loadingState{
		cancel: cancel,
		video:  video,
		msg:    "Loading video...",
		prevMode: prevMode,
	}
	return m, m.cmdLoadStream(ctx, video)
}

func (m model) cmdLoadStream(ctx context.Context, video search.Result) tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		errCh := make(chan error, 1)
		go func() {
			_, _, err := search.StreamURL(ctx, video.URL, cfg.AudioOnly, "", cfg.Browser)
			errCh <- err
		}()

		select {
		case <-ctx.Done():
			return loadStreamDoneMsg{video: video, err: ctx.Err(), errMsg: "Loading cancelled"}
		case err := <-errCh:
			if err != nil {
				return loadStreamDoneMsg{video: video, err: err, errMsg: fmt.Sprintf("Error loading: %v", err)}
			}
			return loadStreamDoneMsg{video: video}
		}
	}
}

func (m model) cmdPlayWithCmd(r search.Result) tea.Cmd {
	cfg := m.cfg
	return tea.ExecProcess(player.NewMPVCmd(r, cfg), func(err error) tea.Msg {
		return playbackDoneMsg{err}
	})
}

func (m model) cmdPlayAll(startIdx int) tea.Cmd {
	playlist := m.playlist
	cfg := m.cfg
	return func() tea.Msg {
		err := player.PlayPlaylist(context.Background(), playlist, startIdx, cfg)
		return playbackDoneMsg{err}
	}
}

// View

func (m model) View() string {
	if m.width == 0 {
		return "Initializing..."
	}

	if m.mode == modeLoading {
		bg := dimStyle.Render(strings.Repeat(" ", m.width*m.height))
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			m.viewLoading(), lipgloss.WithWhitespaceChars(bg))
	}
	if m.mode == modeError {
		bg := dimStyle.Render(strings.Repeat(" ", m.width*m.height))
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			m.viewError(), lipgloss.WithWhitespaceChars(bg))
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
	var content strings.Builder
	content.WriteString(m.spinner.View() + " Loading video...\n\n")
	content.WriteString(dimStyle.Render("Press q to cancel"))

	box := modalBorderStyle.Width(40).Render(content.String())
	return box
}

func (m model) viewError() string {
	if m.errState == nil {
		return ""
	}

	var content strings.Builder
	content.WriteString(modalErrorStyle.Render("Error") + "\n\n")

	errText := m.errState.msg
	if m.errState.err != nil && errText == "" {
		errText = m.errState.err.Error()
	}
	wrapped := wordWrap(errText, 50)
	content.WriteString(wrapped + "\n\n")

	var buttons []string
	for i, btn := range m.errState.buttons {
		if i == m.errState.cursor {
			buttons = append(buttons, buttonSelectedStyle.Render("["+btn+"]"))
		} else {
			buttons = append(buttons, buttonNormalStyle.Render(btn))
		}
	}
	content.WriteString(lipgloss.JoinHorizontal(lipgloss.Center, buttons...) + "\n")
	content.WriteString(dimStyle.Render("\nEnter/Space to select"))

	box := modalBorderStyle.Width(60).Render(content.String())
	return box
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
		b.WriteString("\n " + dimStyle.Render("Error: "+m.errMsg) + "\n")
		return b.String()
	}
	if len(m.results) == 0 {
		b.WriteString(dimStyle.Render("\n Type query and press Enter - or paste video/playlist URL\n"))
		b.WriteString(dimStyle.Render(" up/down navigate, p/Enter play, Tab playlist, s settings, q quit\n"))
		return b.String()
	}

	listW := m.width * 2 / 3
	prevW := m.width - listW - 3

	list := m.renderList(m.results, m.cursor, listW)
	prev := m.renderPreview(m.results[m.cursor], prevW)
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, list, " ", prev))
	return b.String()
}

func (m model) viewPlaylist() string {
	var b strings.Builder

	hdr := titleStyle.Render("Playlist: "+m.playlistName) + " " +
		dimStyle.Render(fmt.Sprintf("%d videos", len(m.playlist)))
	b.WriteString(hdr + "\n\n")

	listW := m.width * 2 / 3
	prevW := m.width - listW - 3

	maxVisible := maxInt(1, m.height-6)
	start := maxInt(0, m.playlistIdx-maxVisible/2)
	end := minInt(len(m.playlist), start+maxVisible)

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := m.playlist[i]
		num := fmt.Sprintf("%3d.", i+1)
		title := truncateRunes(r.Title, listW-16)
		dur := dimStyle.Render(" [" + r.DurationStr() + "]")
		label := num + " " + title + dur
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
	b.WriteString("\n" + dimStyle.Render(" Enter/p play, P play all, Esc back"))
	return b.String()
}

func (m model) viewSettings() string {
	var b strings.Builder

	hdr := titleStyle.Render("Settings")
	b.WriteString(hdr + "\n\n")

	for i, s := range m.settings {
		name := s.name
		value := infoStyle.Render(s.value)
		line := fmt.Sprintf("%-20s %s", name, value)

		if i == m.settingsCursor {
			b.WriteString(selectedStyle.Width(m.width - 4).Render("> " + line))
		} else {
			b.WriteString(normalStyle.Width(m.width - 4).Render(" "+line))
		}
		b.WriteByte('\n')
	}

	b.WriteString("\n" + dimStyle.Render(" up/down select, Enter/Space toggle, Esc back"))
	return b.String()
}

func (m model) renderList(results []search.Result, cursor, width int) string {
	maxVisible := maxInt(1, m.height-5)
	start := maxInt(0, cursor-maxVisible/2)
	end := minInt(len(results), start+maxVisible)

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := results[i]
		title := truncateRunes(r.Title, width-12)
		dur := dimStyle.Render(" [" + r.DurationStr() + "]")
		label := title + dur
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
			parts = append(parts, art)
		} else {
			parts = append(parts, dimStyle.Render("[failed to load preview]"))
		}
	} else {
		parts = append(parts, dimStyle.Render("[loading preview...]"))
	}

	parts = append(parts, titleStyle.Width(width).Render(truncateRunes(r.Title, width-2)))

	if r.Channel != "" {
		parts = append(parts, infoStyle.Render(" Channel: "+r.Channel))
	}
	if r.ViewCount > 0 {
		parts = append(parts, dimStyle.Render(" Views: "+r.ViewCountStr()))
	}
	if r.Duration > 0 {
		parts = append(parts, dimStyle.Render(" Duration: "+r.DurationStr()))
	}
	if r.Description != "" {
		desc := truncateRunes(r.Description, width*4)
		parts = append(parts, "\n"+dimStyle.Render(wordWrap(desc, width-2)))
	}

	parts = append(parts, "\n"+dimStyle.Render("p/Enter play, Tab playlist, s settings"))
	return borderStyle.Width(width).Render(strings.Join(parts, "\n"))
}

// Helpers

func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "..."
}

func wordWrap(s string, width int) string {
	if width <= 0 {
		return s
	}
	var sb strings.Builder
	words := strings.Fields(s)
	col := 0
	for i, w := range words {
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

// Entry point

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "AYT: config error: %v\n", err)
		os.Exit(1)
	}

	m := newModel(cfg)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "AYT: %v\n", err)
		os.Exit(1)
	}
}
