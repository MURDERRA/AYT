package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"ytc/internal/search"
)

func makeSidebarModel() model {
	return model{
		mode: modeSidebarContent,
		sidebar: sidebarState{
			visible:    true,
			activeTab:  tabHistory,
			itemCursor: 0,
			results: [tabCount][]search.Result{
				tabHistory: {
					{ID: "v1", URL: "https://youtube.com/watch?v=v1", Title: "Video 1"},
					{ID: "v2", URL: "https://youtube.com/watch?v=v2", Title: "Video 2"},
					{ID: "v3", URL: "https://youtube.com/watch?v=v3", Title: "Video 3"},
				},
			},
		},
	}
}

func TestSidebarContentDownNav(t *testing.T) {
	m := makeSidebarModel()

	// Press down twice: 0 -> 1 -> 2
	for i := 0; i < 2; i++ {
		nm, _ := m.updateSidebarContent(tea.KeyMsg{Type: tea.KeyDown})
		m = nm.(model)
	}

	if m.sidebar.itemCursor != 2 {
		t.Fatalf("expected itemCursor=2 after 2x down, got %d", m.sidebar.itemCursor)
	}
}

func TestSidebarContentJNav(t *testing.T) {
	m := makeSidebarModel()

	nm, _ := m.updateSidebarContent(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = nm.(model)

	if m.sidebar.itemCursor != 1 {
		t.Fatalf("expected itemCursor=1 after j, got %d", m.sidebar.itemCursor)
	}
}

func TestSidebarContentUpNav(t *testing.T) {
	m := makeSidebarModel()
	m.sidebar.itemCursor = 2

	nm, _ := m.updateSidebarContent(tea.KeyMsg{Type: tea.KeyUp})
	m = nm.(model)

	if m.sidebar.itemCursor != 1 {
		t.Fatalf("expected itemCursor=1 after up from 2, got %d", m.sidebar.itemCursor)
	}
}

func TestSidebarContentKNav(t *testing.T) {
	m := makeSidebarModel()
	m.sidebar.itemCursor = 2

	nm, _ := m.updateSidebarContent(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	m = nm.(model)

	if m.sidebar.itemCursor != 1 {
		t.Fatalf("expected itemCursor=1 after k from 2, got %d", m.sidebar.itemCursor)
	}
}

func TestSidebarContentDownAtBottom(t *testing.T) {
	m := makeSidebarModel()
	m.sidebar.itemCursor = 2 // last item

	nm, _ := m.updateSidebarContent(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(model)

	if m.sidebar.itemCursor != 2 {
		t.Fatalf("expected itemCursor stays 2 at bottom, got %d", m.sidebar.itemCursor)
	}
}

func TestSidebarContentUpAtTop(t *testing.T) {
	m := makeSidebarModel()
	m.sidebar.itemCursor = 0 // first item

	nm, _ := m.updateSidebarContent(tea.KeyMsg{Type: tea.KeyUp})
	m = nm.(model)

	if m.sidebar.itemCursor != 0 {
		t.Fatalf("expected itemCursor stays 0 at top, got %d", m.sidebar.itemCursor)
	}
}

func TestSidebarContentEmptyResults(t *testing.T) {
	m := model{
		mode: modeSidebarContent,
		sidebar: sidebarState{
			visible:    true,
			activeTab:  tabHistory,
			itemCursor: 0,
			results:    [tabCount][]search.Result{},
		},
	}

	// Down on empty results should not panic and cursor stays 0
	nm, _ := m.updateSidebarContent(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(model)

	if m.sidebar.itemCursor != 0 {
		t.Fatalf("expected itemCursor stays 0 on empty results, got %d", m.sidebar.itemCursor)
	}
}
