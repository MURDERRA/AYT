package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"ytc/internal/search"
)

func (m model) viewSidebarContent(w int) string {
	tab := m.sidebar.activeTab
	var b strings.Builder

	focusHint := dimStyle.Render("  Enter/→ для навигации")
	if m.mode == modeSidebarContent {
		focusHint = dimStyle.Render("  ←/h меню · Enter воспроизвести · P всё")
	}
	b.WriteString(titleStyle.Render(sidebarTabLabels[tab]) + focusHint + "\n")

	if m.sidebar.errs[tab] != "" {
		b.WriteString(errorStyle.Render("⚠ "+wordWrap(m.sidebar.errs[tab], w-4)) + "\n")
		return b.String()
	}

	switch tab {
	case tabPlaylists:
		b.WriteString(m.viewSidebarPlaylists(w))
	case tabSubscriptions:
		b.WriteString(m.viewSidebarSubscriptions(w))
	default:
		results := m.sidebar.results[tab]
		if m.sidebar.loading[tab] && len(results) == 0 {
			b.WriteString(" " + m.spinner.View() + " Загружаем...\n")
			return b.String()
		}
		if len(results) == 0 {
			b.WriteString(dimStyle.Render(" (нет данных — нужна авторизация в браузере)") + "\n")
			return b.String()
		}
		listW := w * 2 / 3
		prevW := w - listW - 3
		cur := minInt(m.sidebar.itemCursor, len(results)-1)
		b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
			m.renderSidebarList(results, cur, listW),
			" ",
			m.renderPreview(results[cur], prevW),
		))
	}
	return b.String()
}

func (m model) viewSidebarPlaylists(w int) string {
	var b strings.Builder
	focused := m.mode == modeSidebarContent

	if m.sidebar.openPlaylist != nil {
		results := m.sidebar.results[tabPlaylists]
		b.WriteString(infoStyle.Render(" 📋 "+m.sidebar.openPlaylist.Title) +
			dimStyle.Render("  Backspace назад") + "\n")
		if m.sidebar.loading[tabPlaylists] && len(results) == 0 {
			b.WriteString(" " + m.spinner.View() + " Загружаем...\n")
			return b.String()
		}
		if len(results) == 0 {
			b.WriteString(dimStyle.Render(" (плейлист пуст)") + "\n")
			return b.String()
		}
		listW := w * 2 / 3
		prevW := w - listW - 3
		cur := minInt(m.sidebar.itemCursor, len(results)-1)
		b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
			m.renderSidebarList(results, cur, listW),
			" ",
			m.renderPreview(results[cur], prevW),
		))
		return b.String()
	}

	if m.sidebar.loading[tabPlaylists] && len(m.sidebar.playlists) == 0 {
		b.WriteString(" " + m.spinner.View() + " Загружаем плейлисты...\n")
		return b.String()
	}
	if len(m.sidebar.playlists) == 0 {
		b.WriteString(dimStyle.Render(" (нет плейлистов)") + "\n")
		return b.String()
	}

	cursor := m.sidebar.itemCursor
	maxVisible := maxInt(1, m.height-4)
	start := maxInt(0, cursor-maxVisible/2)
	end := minInt(len(m.sidebar.playlists), start+maxVisible)
	for i := start; i < end; i++ {
		pl := m.sidebar.playlists[i]
		label := pl.Title
		if pl.Count > 0 {
			label += fmt.Sprintf(" (%d)", pl.Count)
		}
		label = truncateRunes(label, w-6)
		if i == cursor && focused {
			b.WriteString(selectedStyle.Width(w - 2).Render("▶ " + label) + "\n")
		} else {
			b.WriteString(normalStyle.Width(w - 2).Render("  " + label) + "\n")
		}
	}
	return b.String()
}

func (m model) viewSidebarSubscriptions(w int) string {
	var b strings.Builder
	focused := m.mode == modeSidebarContent

	if m.sidebar.loading[tabSubscriptions] && len(m.sidebar.subs) == 0 {
		b.WriteString(" " + m.spinner.View() + " Загружаем подписки...\n")
		return b.String()
	}
	if len(m.sidebar.subs) == 0 {
		b.WriteString(dimStyle.Render(" (нет подписок)") + "\n")
		return b.String()
	}

	cursor := m.sidebar.itemCursor
	maxVisible := maxInt(1, m.height-4)
	start := maxInt(0, cursor-maxVisible/2)
	end := minInt(len(m.sidebar.subs), start+maxVisible)
	for i := start; i < end; i++ {
		label := truncateRunes(m.sidebar.subs[i].Name, w-6)
		if i == cursor && focused {
			b.WriteString(selectedStyle.Width(w - 2).Render("▶ " + label) + "\n")
		} else {
			b.WriteString(normalStyle.Width(w - 2).Render("  " + label) + "\n")
		}
	}
	b.WriteString("\n" + dimStyle.Render("Enter — открыть канал"))
	return b.String()
}

func (m model) renderSidebarList(results []search.Result, cursor, w int) string {
	maxVisible := maxInt(1, m.height-5)
	start := maxInt(0, cursor-maxVisible/2)
	end := minInt(len(results), start+maxVisible)
	focused := m.mode == modeSidebarContent
	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		r := results[i]
		label := truncateRunes(r.Title, w-14) + dimStyle.Render(" ["+r.DurationStr()+"]")
		if i == cursor && focused {
			lines = append(lines, selectedStyle.Width(w).Render("▶ "+label))
		} else {
			lines = append(lines, normalStyle.Width(w).Render("  "+label))
		}
	}
	return borderStyle.Width(w).Render(strings.Join(lines, "\n"))
}
