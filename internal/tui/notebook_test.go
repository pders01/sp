package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewNotebook(t *testing.T) {
	input := []string{"2024-01-15", "2024-01-16", "2024-01-17"}
	original := append([]string(nil), input...)
	notebook := NewNotebook(input)

	assert.NotNil(t, notebook)
	// Caller's slice must stay in its original order (constructor copies).
	assert.Equal(t, original, input)
	// Internal pages are sorted descending.
	assert.Equal(t, []string{"2024-01-17", "2024-01-16", "2024-01-15"}, notebook.pages)
	assert.Equal(t, 0, notebook.current)
	assert.Equal(t, 80, notebook.width)
	assert.Equal(t, 24, notebook.height)
	assert.False(t, notebook.quitting)
	assert.NotNil(t, notebook.days)
}

func TestNotebook_Init(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})
	defer notebook.Close()
	cmd := notebook.Init()
	// Init now arms the theme-change watcher.
	assert.NotNil(t, cmd)
}

func TestNotebook_Update_WindowSize(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15", "2024-01-16"})

	// Set initial content
	contents := map[string]string{
		"2024-01-15": "# Test Content",
		"2024-01-16": "# Another Test",
	}
	notebook.seedPlaintext(contents)

	// Test window size update
	msg := tea.WindowSizeMsg{Width: 100, Height: 30}
	model, cmd := notebook.Update(msg)

	updatedNotebook, ok := model.(*Notebook)
	require.True(t, ok)
	assert.Equal(t, 100, updatedNotebook.width)
	assert.Equal(t, 30, updatedNotebook.height)
	assert.Equal(t, 30-viewHeight(updatedNotebook.renderHeader())-viewHeight(updatedNotebook.renderFooter()), updatedNotebook.viewport.Height)
	assert.Equal(t, 100, updatedNotebook.viewport.Width)
	assert.Nil(t, cmd)
}

func TestNotebook_Update_Navigation(t *testing.T) {
	pages := []string{"2024-01-15", "2024-01-16", "2024-01-17"}
	notebook := NewNotebook(pages)
	notebook.width = 100
	notebook.height = 30

	// Left goes to the earlier saved day (descending internal index).
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}}
	model, cmd := notebook.Update(msg)

	updatedNotebook, ok := model.(*Notebook)
	require.True(t, ok)
	assert.Equal(t, 1, updatedNotebook.current)
	assert.Nil(t, cmd)

	// Right returns to the later saved day.
	msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Equal(t, 0, updatedNotebook.current)
	assert.Nil(t, cmd)

	// Test arrow keys
	msg = tea.KeyMsg{Type: tea.KeyLeft}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Equal(t, 1, updatedNotebook.current)
	assert.Nil(t, cmd)

	msg = tea.KeyMsg{Type: tea.KeyRight}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Equal(t, 0, updatedNotebook.current)
	assert.Nil(t, cmd)
}

func TestNotebook_Update_NavigationBounds(t *testing.T) {
	pages := []string{"2024-01-15", "2024-01-16"}
	notebook := NewNotebook(pages)
	notebook.width = 100
	notebook.height = 30

	// Test navigation at boundaries
	// Try to go later when at the latest saved page.
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}}
	model, cmd := notebook.Update(msg)

	updatedNotebook, ok := model.(*Notebook)
	require.True(t, ok)
	assert.Equal(t, 0, updatedNotebook.current) // Should stay at 0
	assert.Nil(t, cmd)

	// Go to the earliest page.
	msg = tea.KeyMsg{Type: tea.KeyLeft}
	model, _ = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Equal(t, 1, updatedNotebook.current)

	// Try to go earlier at the earliest saved page.
	msg = tea.KeyMsg{Type: tea.KeyLeft}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Equal(t, 1, updatedNotebook.current) // Should stay at 1
	assert.Nil(t, cmd)
}

func TestNotebook_Update_Scrolling(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})
	notebook.width = 100
	notebook.height = 30

	// Test up/down scrolling
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}
	model, cmd := notebook.Update(msg)

	updatedNotebook, ok := model.(*Notebook)
	require.True(t, ok)
	assert.Nil(t, cmd)

	msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Nil(t, cmd)

	// Test page up/down
	msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Nil(t, cmd)

	msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Nil(t, cmd)

	// Test Ctrl+u and Ctrl+d
	msg = tea.KeyMsg{Type: tea.KeyCtrlU}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Nil(t, cmd)

	msg = tea.KeyMsg{Type: tea.KeyCtrlD}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Nil(t, cmd)

	// Test goto top/bottom
	msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}}
	model, cmd = updatedNotebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Nil(t, cmd)

	msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}}
	model, cmd = updatedNotebook.Update(msg)

	_, ok = model.(*Notebook)
	require.True(t, ok)
	assert.Nil(t, cmd)
}

func TestNotebook_Update_Quit(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})

	// Test quit with 'q' — sub-view sets state, router decides whether
	// to actually emit tea.Quit.
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}
	model, _ := notebook.Update(msg)

	updatedNotebook, ok := model.(*Notebook)
	require.True(t, ok)
	assert.True(t, updatedNotebook.quitting)

	// Test quit with Ctrl+C
	notebook.quitting = false
	msg = tea.KeyMsg{Type: tea.KeyCtrlC}
	model, _ = notebook.Update(msg)

	updatedNotebook, ok = model.(*Notebook)
	require.True(t, ok)
	assert.True(t, updatedNotebook.quitting)
}

func TestNotebook_Update_PopOnEsc(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})
	model, cmd := notebook.Update(tea.KeyMsg{Type: tea.KeyEsc})
	notebook = model.(*Notebook)
	assert.True(t, notebook.IsPopping())
	assert.False(t, notebook.IsQuitting())
	assert.Nil(t, cmd)
}

func TestNotebook_View_Empty(t *testing.T) {
	notebook := NewNotebook([]string{})
	view := notebook.View()

	assert.Contains(t, view, "Start today's note")
}

func TestNotebook_View_Quitting(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})
	notebook.quitting = true
	view := notebook.View()

	assert.Equal(t, "", view)
}

func TestNotebook_View_WithContent(t *testing.T) {
	pages := []string{"2024-01-15", "2024-01-16"}
	notebook := NewNotebook(pages)
	notebook.width = 100
	notebook.height = 30

	contents := map[string]string{
		"2024-01-15": "# Test Content\n\nThis is a test.",
		"2024-01-16": "# Another Test\n\nMore content here.",
	}
	notebook.seedPlaintext(contents)

	view := notebook.View()

	// Should contain header with current page (pages are sorted in reverse order)
	assert.Contains(t, view, "Notebook · 2024-01-16")

	// Keep essential actions visible; the full key reference is expandable.
	assert.Contains(t, view, "enter/e: edit • esc: quit • ?/F1: help")

	// Should contain page indicators
	assert.Contains(t, view, "2024-01-15")
	assert.Contains(t, view, "2024-01-16")
}

func TestNotebookReadsPlaintextFromIndex(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})
	notebook.width = 100
	notebook.height = 30

	contents := map[string]string{
		"2024-01-15": "# Test Content",
	}
	notebook.seedPlaintext(contents)

	assert.Equal(t, contents["2024-01-15"], notebook.days.Plaintext("2024-01-15"))
}

func TestNotebook_GetCurrentPage(t *testing.T) {
	pages := []string{"2024-01-15", "2024-01-16"}
	notebook := NewNotebook(pages)

	// Test first page (pages are sorted in reverse order, so 2024-01-16 is first)
	assert.Equal(t, "2024-01-16", notebook.GetCurrentPage())

	// Navigate to second page
	notebook.current = 1
	assert.Equal(t, "2024-01-15", notebook.GetCurrentPage())

	// Test empty pages
	emptyNotebook := NewNotebook([]string{})
	assert.Equal(t, "", emptyNotebook.GetCurrentPage())
}

func TestNotebook_EnterSelectsCurrentPage(t *testing.T) {
	pages := []string{"2024-01-15", "2024-01-16", "2024-01-17"}
	nb := NewNotebook(pages)
	defer nb.Close()
	// Pages sort descending; current=0 -> 2024-01-17.
	want := nb.pages[nb.current]

	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyEnter},
		{Type: tea.KeyRunes, Runes: []rune{'e'}},
		{Type: tea.KeyRunes, Runes: []rune{'i'}},
	} {
		fresh := NewNotebook(pages)
		// Without an editor wired the notebook falls back to setting
		// state and letting the router decide what to do.
		model, _ := fresh.Update(key)
		fresh = model.(*Notebook)
		if fresh.GetSelectedDate() != want {
			t.Errorf("key %v: selected = %q, want %q", key, fresh.GetSelectedDate(), want)
		}
		if !fresh.IsQuitting() {
			t.Errorf("key %v: expected quitting=true", key)
		}
		fresh.Close()
	}
}

func TestNotebook_SetCurrentDatePositions(t *testing.T) {
	pages := []string{"2024-01-15", "2024-01-16", "2024-01-17"}
	nb := NewNotebook(pages)
	defer nb.Close()
	nb.SetCurrentDate("2024-01-15")
	if got := nb.GetCurrentPage(); got != "2024-01-15" {
		t.Errorf("after SetCurrentDate, current = %q, want %q", got, "2024-01-15")
	}
}

func TestNotebook_SetCurrentDateUnknownIsNoop(t *testing.T) {
	nb := NewNotebook([]string{"2024-01-15"})
	defer nb.Close()
	before := nb.GetCurrentPage()
	nb.SetCurrentDate("2099-12-31")
	if got := nb.GetCurrentPage(); got != before {
		t.Errorf("unknown date moved cursor: was %q, now %q", before, got)
	}
}

func TestNotebook_SetIcons(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})
	notebook.SetIcons(nerdIcons)
	assert.Equal(t, nerdIcons, notebook.icons)
}

func TestNotebook_IsQuitting(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})

	// Initially not quitting
	assert.False(t, notebook.IsQuitting())

	// Set quitting
	notebook.quitting = true
	assert.True(t, notebook.IsQuitting())
}

func TestNotebook_UpdateViewportContent(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})
	notebook.width = 100
	notebook.height = 30

	contents := map[string]string{
		"2024-01-15": "# Test Content\n\nThis is a test.",
	}
	notebook.seedPlaintext(contents)

	// The viewport content should be updated with rendered markdown
	// We can't easily test the exact content due to glamour rendering,
	// but we can verify the method doesn't panic
	assert.NotPanics(t, func() {
		notebook.updateViewportContent()
	})
}

func TestNotebook_UpdateViewportContent_Empty(t *testing.T) {
	notebook := NewNotebook([]string{})
	notebook.width = 100
	notebook.height = 30

	// Should handle empty pages gracefully
	assert.NotPanics(t, func() {
		notebook.updateViewportContent()
	})
}

func TestNotebook_UpdateViewportContent_NoContent(t *testing.T) {
	notebook := NewNotebook([]string{"2024-01-15"})
	notebook.width = 100
	notebook.height = 30

	// Should handle missing content gracefully
	assert.NotPanics(t, func() {
		notebook.updateViewportContent()
	})
}

func TestNotebook_FooterScrolling(t *testing.T) {
	// Create many pages to test scrolling behavior
	pages := []string{
		"2024-01-10", "2024-01-11", "2024-01-12", "2024-01-13", "2024-01-14",
		"2024-01-15", "2024-01-16", "2024-01-17", "2024-01-18", "2024-01-19",
	}
	notebook := NewNotebook(pages)
	notebook.width = 100
	notebook.height = 30

	contents := make(map[string]string)
	for _, page := range pages {
		contents[page] = "# Content for " + page
	}
	notebook.seedPlaintext(contents)

	// Test navigation through pages
	for i := 0; i < len(pages); i++ {
		notebook.current = i
		view := notebook.View()

		// Should always show current page
		assert.Contains(t, view, notebook.pages[i])

		// Essential controls remain visible as the date strip moves.
		assert.Contains(t, view, "enter/e: edit • esc: quit • ?/F1: help")
	}
}
