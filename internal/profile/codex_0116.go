package profile

import (
	"strings"

	"github.com/ZiHao256/codex-cg/internal/screen"
)

type KeyBytes struct {
	TranscriptOpen []byte
	PageUp         []byte
	PageDown       []byte
	Home           []byte
	End            []byte
	Up             []byte
	Down           []byte
}

type TranscriptProfile struct {
	Keys                  KeyBytes
	TranscriptOpenMarkers []string
}

var Codex0116 = TranscriptProfile{
	Keys: KeyBytes{
		TranscriptOpen: []byte{0x14},
		PageUp:         []byte("\x1b[5~"),
		PageDown:       []byte("\x1b[6~"),
		Home:           []byte("\x1b[H"),
		End:            []byte("\x1b[F"),
		Up:             []byte("\x1b[A"),
		Down:           []byte("\x1b[B"),
	},
	TranscriptOpenMarkers: []string{
		"/ T R A N S C R I P T /",
		"pgup/pgdn to page",
		"home/end to jump",
		"q to quit",
	},
}

func (p TranscriptProfile) MatchesTranscriptOpen(snapshot screen.Snapshot) bool {
	if len(p.TranscriptOpenMarkers) == 0 {
		return false
	}
	if snapshotContains(snapshot, p.TranscriptOpenMarkers[0]) {
		return true
	}
	for _, marker := range p.TranscriptOpenMarkers[1:] {
		if !snapshotContains(snapshot, marker) {
			return false
		}
	}
	return true
}

func snapshotContains(snapshot screen.Snapshot, want string) bool {
	for _, row := range snapshot.Rows {
		if strings.Contains(row, want) {
			return true
		}
	}
	return false
}
