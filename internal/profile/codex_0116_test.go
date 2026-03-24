package profile_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiHao256/codex-cg/internal/profile"
	"github.com/ZiHao256/codex-cg/internal/screen"
)

func TestCodex0116MatchesTranscriptOpenFixtureOnly(t *testing.T) {
	transcript := loadSnapshot(t, "../screen/testdata/codex_0116_transcript.ansi")
	if !profile.Codex0116.MatchesTranscriptOpen(transcript) {
		t.Fatal("expected transcript fixture to match transcript-open markers")
	}

	main := loadSnapshot(t, "../screen/testdata/codex_0116_main.ansi")
	if profile.Codex0116.MatchesTranscriptOpen(main) {
		t.Fatal("expected main fixture not to match transcript-open markers")
	}
}

func TestCodex0116MatchesTranscriptOpenWhenFooterHintsChange(t *testing.T) {
	transcript := loadSnapshot(t, "../screen/testdata/codex_0116_transcript.ansi")

	rows := append([]string(nil), transcript.Rows...)
	for i, row := range rows {
		switch {
		case row == "":
			continue
		case containsAny(row, "pgup/pgdn to page", "home/end to jump", "q to quit"):
			rows[i] = ""
		}
	}
	transcript.Rows = rows

	if !profile.Codex0116.MatchesTranscriptOpen(transcript) {
		t.Fatal("expected transcript snapshot to remain matched after footer hints change")
	}
}

func TestCodex0116MatchesTranscriptOpenWhenHeaderScrollsOut(t *testing.T) {
	transcript := loadSnapshot(t, "../screen/testdata/codex_0116_transcript.ansi")

	rows := append([]string(nil), transcript.Rows...)
	for i, row := range rows {
		if strings.Contains(row, "/ T R A N S C R I P T /") {
			rows[i] = ""
		}
	}
	transcript.Rows = rows

	if !profile.Codex0116.MatchesTranscriptOpen(transcript) {
		t.Fatal("expected transcript snapshot to remain matched when header scrolls out")
	}
}

func TestCodex0116DefinesTranscriptNavigationKeys(t *testing.T) {
	keys := profile.Codex0116.Keys

	if string(keys.TranscriptOpen) != "\x14" {
		t.Fatalf("TranscriptOpen = %q, want Ctrl-T", keys.TranscriptOpen)
	}
	if string(keys.PageUp) != "\x1b[5~" {
		t.Fatalf("PageUp = %q, want ESC [ 5 ~", keys.PageUp)
	}
	if string(keys.PageDown) != "\x1b[6~" {
		t.Fatalf("PageDown = %q, want ESC [ 6 ~", keys.PageDown)
	}
	if string(keys.Home) != "\x1b[H" {
		t.Fatalf("Home = %q, want ESC [ H", keys.Home)
	}
	if string(keys.End) != "\x1b[F" {
		t.Fatalf("End = %q, want ESC [ F", keys.End)
	}
	if string(keys.Up) != "\x1b[A" {
		t.Fatalf("Up = %q, want ESC [ A", keys.Up)
	}
	if string(keys.Down) != "\x1b[B" {
		t.Fatalf("Down = %q, want ESC [ B", keys.Down)
	}
}

func loadSnapshot(t *testing.T, relPath string) screen.Snapshot {
	t.Helper()

	path := filepath.Clean(relPath)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) returned error: %v", path, err)
	}

	model := screen.New(80, 24)
	if err := model.ApplyANSI(data); err != nil {
		t.Fatalf("ApplyANSI returned error: %v", err)
	}
	return model.Snapshot()
}

func containsAny(row string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(row, needle) {
			return true
		}
	}
	return false
}
