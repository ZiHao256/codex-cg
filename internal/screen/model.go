package screen

import (
	"io"
	"strings"

	"github.com/hinshun/vt10x"
)

type Model struct {
	term vt10x.Terminal
}

type Snapshot struct {
	Width  int
	Height int
	Rows   []string
}

func New(width, height int) *Model {
	if width < 1 {
		width = 80
	}
	if height < 1 {
		height = 24
	}

	return &Model{
		term: vt10x.New(vt10x.WithSize(width, height)),
	}
}

func (m *Model) ApplyANSI(chunk []byte) error {
	for _, b := range chunk {
		if _, err := m.term.Write([]byte{b}); err != nil && err != io.EOF {
			return err
		}
	}
	return nil
}

func (m *Model) Snapshot() Snapshot {
	cols, rows := m.term.Size()
	return Snapshot{
		Width:  cols,
		Height: rows,
		Rows:   m.visibleRows(),
	}
}

func (m *Model) VisibleText() string {
	return strings.Join(m.Snapshot().Rows, "\n")
}

func (m *Model) visibleRows() []string {
	cols, rows := m.term.Size()
	out := make([]string, rows)

	m.term.Lock()
	defer m.term.Unlock()

	for y := 0; y < rows; y++ {
		line := make([]rune, cols)
		for x := 0; x < cols; x++ {
			ch := m.term.Cell(x, y).Char
			if ch == 0 {
				ch = ' '
			}
			line[x] = ch
		}
		out[y] = strings.TrimRight(string(line), " ")
	}
	return out
}
