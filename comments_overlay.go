package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ytc/internal/ytapi"
)

var (
	commentAuthorStyle = lipgloss.NewStyle().Bold(true).Foreground(highlight)
	commentMetaStyle   = lipgloss.NewStyle().Foreground(subtle)
	commentPinnedStyle = lipgloss.NewStyle().Foreground(okC).Bold(true)
	commentTextStyle   = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#222222", Dark: "#DDDDDD"})
)

type commentsState struct {
	comments []ytapi.Comment
	cursor   int
	loading  bool
	err      string
	videoID  string
}

type commentsDoneMsg struct {
	comments []ytapi.Comment
	err      error
}
type likeActionMsg struct {
	action ytapi.LikeAction
	err    error
}
type votesFetchedMsg struct {
	votes *ytapi.Votes
	err   error
}

func cmdFetchComments(videoID, browser string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		comments, err := ytapi.FetchComments(ctx, videoID, browser, 50)
		return commentsDoneMsg{comments: comments, err: err}
	}
}

func cmdFetchVotes(videoID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		votes, err := ytapi.FetchDislikes(ctx, videoID)
		return votesFetchedMsg{votes: votes, err: err}
	}
}

func cmdSendLike(videoID, browser string, action ytapi.LikeAction) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := ytapi.SendLike(ctx, videoID, browser, action)
		return likeActionMsg{action: action, err: err}
	}
}

func (m model) updateComments(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q", "c":
		m.mode = modePlayer
		return m, nil
	case "up", "k":
		if m.comments.cursor > 0 {
			m.comments.cursor--
		}
	case "down", "j":
		if m.comments.cursor < len(m.comments.comments)-1 {
			m.comments.cursor++
		}
	case "g":
		m.comments.cursor = 0
	case "G":
		if len(m.comments.comments) > 0 {
			m.comments.cursor = len(m.comments.comments) - 1
		}
	}
	return m, nil
}

func (m model) viewComments() string {
	var b strings.Builder

	b.WriteString(titleStyle.Render("💬 Комментарии") + "  ")
	if m.comments.loading {
		b.WriteString(m.spinner.View() + " загружаем...")
	} else if m.comments.err != "" {
		b.WriteString(errorStyle.Render("⚠ " + m.comments.err))
	} else {
		b.WriteString(dimStyle.Render(fmt.Sprintf("%d комментариев", len(m.comments.comments))))
	}
	b.WriteString("\n" + dimStyle.Render(strings.Repeat("─", m.width-4)) + "\n")

	if !m.comments.loading && len(m.comments.comments) == 0 && m.comments.err == "" {
		b.WriteString(dimStyle.Render("\n  (нет комментариев)"))
	} else if len(m.comments.comments) > 0 {
		maxVisible := maxInt(1, m.height-6)
		start := maxInt(0, m.comments.cursor-maxVisible/3)
		end := minInt(len(m.comments.comments), start+maxVisible)
		for i := start; i < end; i++ {
			b.WriteString(renderComment(m.comments.comments[i], i == m.comments.cursor, m.width-6))
		}
	}

	b.WriteString("\n" + dimStyle.Render("↑↓/jk листать  ·  g начало  ·  G конец  ·  Esc/q/c закрыть"))
	return borderStyle.Width(m.width - 2).Render(b.String())
}

func renderComment(c ytapi.Comment, selected bool, width int) string {
	var b strings.Builder
	prefix := "  "
	if selected {
		prefix = "▶ "
	}

	header := prefix
	if c.IsPinned {
		header += commentPinnedStyle.Render("📌 ")
	}
	header += commentAuthorStyle.Render(c.Author)
	if c.Timestamp != "" {
		header += "  " + commentMetaStyle.Render(c.Timestamp)
	}
	if c.LikeCount > 0 {
		header += "  " + commentMetaStyle.Render("👍 "+ytapi.FormatCount(c.LikeCount))
	}
	if c.ReplyCount > 0 {
		header += "  " + commentMetaStyle.Render(fmt.Sprintf("💬 %d", c.ReplyCount))
	}
	b.WriteString(header + "\n")

	text := wordWrap(c.Text, width-4)
	lines := strings.Split(text, "\n")
	truncated := len(lines) > 4
	if truncated {
		lines = lines[:4]
	}
	for _, line := range lines {
		if selected {
			b.WriteString(commentTextStyle.Render("  "+line) + "\n")
		} else {
			b.WriteString(dimStyle.Render("  "+line) + "\n")
		}
	}
	if truncated {
		b.WriteString(dimStyle.Render("  …") + "\n")
	}
	return b.String()
}
