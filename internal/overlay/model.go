package overlay

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ZiHao256/codex-cg/internal/session"
	tea "github.com/charmbracelet/bubbletea"
)

type SelectionResult struct {
	Anchor    session.MessageAnchor
	Selected  bool
	Cancelled bool
}

type Model struct {
	all        []session.MessageAnchor
	visible    []int
	searchMode bool
	query      string
	cursor     int
	offset     int
	height     int
	result     SelectionResult
	done       bool
}

const (
	defaultViewportHeight = 9
	cardHeight            = 3
)

func NewModel(messages []session.MessageAnchor) Model {
	all := make([]session.MessageAnchor, len(messages))
	copy(all, messages)

	m := Model{all: all}
	m.rebuildVisible()
	return m
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, tea.Quit
	}

	switch msg := msg.(type) {
	case tea.KeyMsg:
		return m.updateKey(msg)
	case tea.WindowSizeMsg:
		m.height = msg.Height
		m.syncOffset()
		return m, nil
	default:
		return m, nil
	}
}

func (m Model) View() string {
	if m.done {
		if m.result.Cancelled {
			return "cancelled"
		}
		if m.result.Selected {
			return fmt.Sprintf("selected: %s", m.result.Anchor.TextNorm)
		}
	}

	var b strings.Builder
	if m.searchMode {
		b.WriteString("/")
		b.WriteString(m.query)
		b.WriteString("\n")
	}

	if len(m.visible) == 0 {
		if m.searchMode && m.query != "" {
			b.WriteString("no matches\n")
		} else {
			b.WriteString("no messages\n")
		}
		return b.String()
	}

	start, end := m.windowRange()
	for i := start; i < end; i++ {
		anchor := m.all[m.visible[i]]
		marker := " "
		if i == m.cursor {
			marker = ">"
		}
		fmt.Fprintf(&b, "%s %s\n", marker, cardTitle(anchor))
		fmt.Fprintf(&b, "  %s\n", cardPreview(anchor))
		if i != end-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func cardTitle(anchor session.MessageAnchor) string {
	role := strings.TrimSpace(anchor.Role)
	if role == "" {
		role = "message"
	}
	return fmt.Sprintf("[%d] %s", anchor.Seq, role)
}

func cardPreview(anchor session.MessageAnchor) string {
	text := strings.TrimSpace(anchor.TextNorm)
	if text == "" {
		return "(empty)"
	}
	return truncateRunes(text, 64)
}

func truncateRunes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= limit {
		return s
	}

	runes := []rune(s)
	if limit == 1 {
		return "…"
	}
	return string(runes[:limit-1]) + "…"
}

func (m Model) SearchMode() bool {
	return m.searchMode
}

func (m Model) VisibleMessages() []session.MessageAnchor {
	if len(m.visible) == 0 {
		return nil
	}

	out := make([]session.MessageAnchor, 0, len(m.visible))
	for _, idx := range m.visible {
		if idx < 0 || idx >= len(m.all) {
			continue
		}
		out = append(out, m.all[idx])
	}
	return out
}

func (m Model) CurrentSelection() (session.MessageAnchor, bool) {
	if len(m.visible) == 0 || m.cursor < 0 || m.cursor >= len(m.visible) {
		return session.MessageAnchor{}, false
	}

	idx := m.visible[m.cursor]
	if idx < 0 || idx >= len(m.all) {
		return session.MessageAnchor{}, false
	}
	return m.all[idx], true
}

func (m Model) Result() (SelectionResult, bool) {
	if !m.done {
		return SelectionResult{}, false
	}
	return m.result, true
}

func (m Model) ApplyRune(r rune) Model {
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	updated, ok := next.(Model)
	if !ok {
		return m
	}
	return updated
}

func (m Model) updateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC, tea.KeyEsc:
		m.result = SelectionResult{Cancelled: true}
		m.done = true
		return m, tea.Quit
	case tea.KeyUp:
		m.move(-1)
		return m, nil
	case tea.KeyDown:
		m.move(1)
		return m, nil
	case tea.KeyEnter:
		anchor, ok := m.CurrentSelection()
		if !ok {
			m.result = SelectionResult{Cancelled: true}
			m.done = true
			return m, tea.Quit
		}
		m.result = SelectionResult{Anchor: anchor, Selected: true}
		m.done = true
		return m, tea.Quit
	case tea.KeyBackspace, tea.KeyDelete:
		if m.searchMode {
			m.updateQuery(trimLastRune(m.query))
		}
		return m, nil
	case tea.KeyRunes:
		if m.searchMode {
			m.updateQuery(m.query + string(msg.Runes))
			return m, nil
		}
		if len(msg.Runes) == 1 {
			switch msg.Runes[0] {
			case '/':
				m.searchMode = true
				m.query = ""
				m.rebuildVisible()
				return m, nil
			case 'j':
				m.move(1)
				return m, nil
			case 'k':
				m.move(-1)
				return m, nil
			}
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m *Model) rebuildVisible() {
	if len(m.all) == 0 {
		m.visible = nil
		m.cursor = 0
		m.offset = 0
		return
	}

	query := session.NormalizeText(m.query)
	m.visible = m.visible[:0]
	if query == "" {
		m.visible = make([]int, 0, len(m.all))
		for i := range m.all {
			m.visible = append(m.visible, i)
		}
		m.cursor = clampIndex(m.cursor, len(m.visible))
		m.syncOffset()
		return
	}

	for i, anchor := range m.all {
		if strings.Contains(anchor.TextNorm, query) {
			m.visible = append(m.visible, i)
		}
	}
	m.cursor = clampIndex(m.cursor, len(m.visible))
	m.syncOffset()
}

func (m *Model) move(delta int) {
	if len(m.visible) == 0 {
		m.cursor = 0
		m.offset = 0
		return
	}
	next := m.cursor + delta
	if next < 0 {
		next = 0
	}
	if next >= len(m.visible) {
		next = len(m.visible) - 1
	}
	m.cursor = next
	m.syncOffset()
}

func clampIndex(idx, size int) int {
	if size <= 0 {
		return 0
	}
	if idx < 0 {
		return 0
	}
	if idx >= size {
		return size - 1
	}
	return idx
}

func trimLastRune(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return ""
	}
	return string(runes[:len(runes)-1])
}

func (m *Model) updateQuery(query string) {
	m.query = query
	m.cursor = 0
	m.offset = 0
	m.rebuildVisible()
}

func (m *Model) syncOffset() {
	if len(m.visible) == 0 {
		m.offset = 0
		return
	}

	maxVisible := m.maxVisibleCards()
	maxOffset := len(m.visible) - maxVisible
	if maxOffset < 0 {
		maxOffset = 0
	}

	if m.offset > maxOffset {
		m.offset = maxOffset
	}
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+maxVisible {
		m.offset = m.cursor - maxVisible + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
	if m.offset > maxOffset {
		m.offset = maxOffset
	}
}

func (m Model) windowRange() (int, int) {
	if len(m.visible) == 0 {
		return 0, 0
	}

	start := m.offset
	if start < 0 {
		start = 0
	}
	if start >= len(m.visible) {
		start = len(m.visible) - 1
	}

	end := start + m.maxVisibleCards()
	if end > len(m.visible) {
		end = len(m.visible)
	}
	return start, end
}

func (m Model) maxVisibleCards() int {
	if len(m.visible) == 0 {
		return 0
	}

	height := m.height
	if height <= 0 {
		height = defaultViewportHeight
	}
	if m.searchMode {
		height--
	}
	if height <= 0 {
		return 1
	}

	count := height / cardHeight
	if count <= 0 {
		count = 1
	}
	if count > len(m.visible) {
		count = len(m.visible)
	}
	return count
}
