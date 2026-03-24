package screen_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ZiHao256/codex-cg/internal/screen"
)

func TestModelSnapshotIsStableAcrossANSIChunkBoundaries(t *testing.T) {
	data := readFixture(t, "codex_0116_main.ansi")

	whole := screen.New(80, 24)
	if err := whole.ApplyANSI(data); err != nil {
		t.Fatalf("ApplyANSI(whole) returned error: %v", err)
	}

	chunked := screen.New(80, 24)
	for _, chunk := range splitIntoChunks(data, 3) {
		if err := chunked.ApplyANSI(chunk); err != nil {
			t.Fatalf("ApplyANSI(chunk) returned error: %v", err)
		}
	}

	got := chunked.Snapshot()
	want := whole.Snapshot()
	if !reflect.DeepEqual(got.Rows, want.Rows) {
		t.Fatalf("chunked rows do not match whole rows\ngot:\n%s\nwant:\n%s", strings.Join(got.Rows, "\n"), strings.Join(want.Rows, "\n"))
	}
	if got.Width != 80 || got.Height != 24 {
		t.Fatalf("got snapshot size %dx%d, want 80x24", got.Width, got.Height)
	}
	assertRowsContain(t, got.Rows, "OpenAI Codex (v0.116.0)")
	assertRowsContain(t, got.Rows, "gpt-5.4 xhigh")
	assertRowsContain(t, got.Rows, "directory: ~/.codex/worktrees/cg-wrapper-overlay")
	if strings.Contains(chunked.VisibleText(), "\x1b") {
		t.Fatal("VisibleText should not contain ANSI escape sequences")
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()

	path := filepath.Join("testdata", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) returned error: %v", path, err)
	}
	return data
}

func splitIntoChunks(data []byte, parts int) [][]byte {
	if parts <= 1 || len(data) == 0 {
		return [][]byte{data}
	}

	size := (len(data) + parts - 1) / parts
	chunks := make([][]byte, 0, parts)
	for start := 0; start < len(data); start += size {
		end := start + size
		if end > len(data) {
			end = len(data)
		}
		chunks = append(chunks, data[start:end])
	}
	return chunks
}

func assertRowsContain(t *testing.T, rows []string, want string) {
	t.Helper()

	for _, row := range rows {
		if strings.Contains(row, want) {
			return
		}
	}
	t.Fatalf("rows did not contain %q\nrows:\n%s", want, strings.Join(rows, "\n"))
}
