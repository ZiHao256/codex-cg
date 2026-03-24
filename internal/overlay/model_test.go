package overlay

import (
	"strings"
	"testing"

	"github.com/ZiHao256/codex-cg/internal/session"
	tea "github.com/charmbracelet/bubbletea"
)

func TestModelSlashEntersSearchModeAndFiltersByNormalizedText(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 1, TextNorm: "alpha beta gamma"},
		{Seq: 2, TextNorm: "alpha zeta"},
		{Seq: 3, TextNorm: "beta alpha"},
	})

	if m.SearchMode() {
		t.Fatal("expected search mode to be off initially")
	}

	m = m.ApplyRune('/')
	if !m.SearchMode() {
		t.Fatal("expected / to enter search mode")
	}

	for _, r := range []rune("alpha   beta") {
		m = m.ApplyRune(r)
	}

	got := m.VisibleMessages()
	if len(got) != 1 {
		t.Fatalf("got %d visible messages, want 1", len(got))
	}
	if got[0].Seq != 1 {
		t.Fatalf("got seq %d, want 1", got[0].Seq)
	}
}

func TestModelSearchModeTreatsJKAsQueryText(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 1, TextNorm: "contains jk"},
		{Seq: 2, TextNorm: "prefix jk suffix"},
		{Seq: 3, TextNorm: "no match"},
	})

	m = m.ApplyRune('/')
	m = m.ApplyRune('j')
	m = m.ApplyRune('k')

	got := m.VisibleMessages()
	if len(got) != 2 {
		t.Fatalf("got %d visible messages, want 2", len(got))
	}
	if got[0].Seq != 1 || got[1].Seq != 2 {
		t.Fatalf("got seqs %d, %d want 1, 2", got[0].Seq, got[1].Seq)
	}
}

func TestModelJKMovesSelectionWithinVisibleMessages(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 1, TextNorm: "first"},
		{Seq: 2, TextNorm: "second"},
		{Seq: 3, TextNorm: "third"},
	})

	var ok bool
	var got session.MessageAnchor

	got, ok = m.CurrentSelection()
	if !ok || got.Seq != 1 {
		t.Fatalf("got selection %+v ok=%v, want seq 1", got, ok)
	}

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	got, ok = m.CurrentSelection()
	if !ok || got.Seq != 2 {
		t.Fatalf("got selection %+v ok=%v, want seq 2", got, ok)
	}

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	got, ok = m.CurrentSelection()
	if !ok || got.Seq != 3 {
		t.Fatalf("got selection %+v ok=%v, want seq 3", got, ok)
	}

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	got, ok = m.CurrentSelection()
	if !ok || got.Seq != 2 {
		t.Fatalf("got selection %+v ok=%v, want seq 2", got, ok)
	}
}

func TestModelEnterReturnsSelectedAnchor(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 11, TextNorm: "first"},
		{Seq: 22, TextNorm: "second"},
	})

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	result, ok := m.Result()
	if !ok {
		t.Fatal("expected result to be available")
	}
	if result.Cancelled {
		t.Fatal("expected enter to select, not cancel")
	}
	if !result.Selected {
		t.Fatal("expected enter to mark the result as selected")
	}
	if result.Anchor.Seq != 22 {
		t.Fatalf("got anchor seq %d, want 22", result.Anchor.Seq)
	}
}

func TestModelSearchResetsSelectionToFirstFilteredMessageOnQueryChange(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 1, TextNorm: "alpha one"},
		{Seq: 2, TextNorm: "beta two"},
		{Seq: 3, TextNorm: "beta three"},
	})

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})

	got, ok := m.CurrentSelection()
	if !ok {
		t.Fatal("expected filtered selection to exist")
	}
	if got.Seq != 2 {
		t.Fatalf("got filtered selection seq %d, want 2", got.Seq)
	}

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	result, ok := m.Result()
	if !ok {
		t.Fatal("expected result to be available")
	}
	if !result.Selected || result.Cancelled {
		t.Fatalf("expected enter to select filtered message, got %+v", result)
	}
	if result.Anchor.Seq != 2 {
		t.Fatalf("got selected seq %d, want 2", result.Anchor.Seq)
	}
}

func TestModelSearchModeArrowKeysMoveFilteredSelection(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 1, TextNorm: "alpha one"},
		{Seq: 2, TextNorm: "beta two"},
		{Seq: 3, TextNorm: "beta three"},
	})

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	for _, r := range []rune("beta") {
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}

	got, ok := m.CurrentSelection()
	if !ok || got.Seq != 2 {
		t.Fatalf("got initial filtered selection %+v ok=%v, want seq 2", got, ok)
	}

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	got, ok = m.CurrentSelection()
	if !ok || got.Seq != 3 {
		t.Fatalf("got selection after down %+v ok=%v, want seq 3", got, ok)
	}

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
	got, ok = m.CurrentSelection()
	if !ok || got.Seq != 2 {
		t.Fatalf("got selection after up %+v ok=%v, want seq 2", got, ok)
	}
}

func TestModelEscapeCancelsSelection(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 1, TextNorm: "first"},
	})

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})

	result, ok := m.Result()
	if !ok {
		t.Fatal("expected result to be available")
	}
	if !result.Cancelled {
		t.Fatal("expected escape to cancel")
	}
	if result.Selected {
		t.Fatal("expected cancelled result to be unselected")
	}
}

func TestModelViewRendersTwoLineCardsWithSpacing(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 1, Role: "user", TextNorm: "first message preview"},
		{Seq: 2, Role: "assistant", TextNorm: "second message preview"},
	})

	view := m.View()

	if !strings.Contains(view, "> [1] user\n  first message preview\n\n  [2] assistant\n  second message preview\n") {
		t.Fatalf("unexpected card layout:\n%s", view)
	}
}

func TestModelViewTruncatesLongPreview(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{
			Seq:      9,
			Role:     "assistant",
			TextNorm: "this is a deliberately long message preview that should be truncated before it fills the entire overlay row with unreadable text",
		},
	})

	view := m.View()

	if !strings.Contains(view, "[9] assistant") {
		t.Fatalf("missing title line:\n%s", view)
	}
	if !strings.Contains(view, "this is a deliberately long message preview") {
		t.Fatalf("missing preview text:\n%s", view)
	}
	if !strings.Contains(view, "…") {
		t.Fatalf("expected truncated preview with ellipsis:\n%s", view)
	}
	if strings.Contains(view, "fills the entire overlay row with unreadable text") {
		t.Fatalf("expected long preview to be truncated:\n%s", view)
	}
}

func TestModelViewStartsFromTopWhenMessagesOverflow(t *testing.T) {
	m := NewModel(testAnchors(6))
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 7})

	view := m.View()

	if !strings.Contains(view, "> [1] message") {
		t.Fatalf("expected first message to stay visible at top:\n%s", view)
	}
	if !strings.Contains(view, "[2] message") {
		t.Fatalf("expected second message to be visible in first window:\n%s", view)
	}
	if strings.Contains(view, "[6] message") {
		t.Fatalf("expected overflowing view to crop before latest message:\n%s", view)
	}
}

func TestModelMoveKeepsCurrentSelectionVisibleWithinViewport(t *testing.T) {
	m := NewModel(testAnchors(6))
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 7})

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})

	view := m.View()

	if !strings.Contains(view, "> [3] message") {
		t.Fatalf("expected selected message to remain visible after scrolling:\n%s", view)
	}
	if !strings.Contains(view, "[2] message") {
		t.Fatalf("expected viewport to shift by one message when cursor moves down:\n%s", view)
	}
	if strings.Contains(view, "[1] message") {
		t.Fatalf("expected first message to scroll out after moving selection down:\n%s", view)
	}
}

func TestModelArrowKeysMoveSelectionWithinVisibleMessages(t *testing.T) {
	m := NewModel([]session.MessageAnchor{
		{Seq: 1, TextNorm: "first"},
		{Seq: 2, TextNorm: "second"},
		{Seq: 3, TextNorm: "third"},
	})

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})

	got, ok := m.CurrentSelection()
	if !ok || got.Seq != 2 {
		t.Fatalf("got selection after down %+v ok=%v, want seq 2", got, ok)
	}

	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
	got, ok = m.CurrentSelection()
	if !ok || got.Seq != 1 {
		t.Fatalf("got selection after up %+v ok=%v, want seq 1", got, ok)
	}
}

func testAnchors(count int) []session.MessageAnchor {
	anchors := make([]session.MessageAnchor, 0, count)
	for i := 1; i <= count; i++ {
		anchors = append(anchors, session.MessageAnchor{
			Seq:      i,
			TextNorm: "message preview",
		})
	}
	return anchors
}

func updateModel(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()

	next, _ := m.Update(msg)
	updated, ok := next.(Model)
	if !ok {
		t.Fatalf("got model type %T, want overlay.Model", next)
	}
	return updated
}
