package session

import (
	"path/filepath"
	"testing"
)

func TestIndexerRefreshBuildsPrimaryMessagesAndAnchors(t *testing.T) {
	fixture := filepath.Join("testdata", "current_session.jsonl")
	const (
		oldTurnID      = "019d1605-9f00-7000-b000-111111111111"
		wantTurnID     = "019d1605-9fee-7970-b5d3-919a4a5b657f"
		oldUserText    = "Old turn user message stays on the old turn."
		oldAsstText    = "Old turn assistant reply stays on the old turn."
		userText       = "Please inspect the export path and tell me which file builds it, because I need a jump target that points at the real user request."
		userHead       = "Please inspect the expor"
		userMid        = " builds it, because I ne"
		userTail       = "t the real user request."
		asstText       = "Assistant reply stays canonical and is long enough to make the mid anchor nontrivial for this session indexer fixture."
		asstHead       = "Assistant reply stays ca"
		asstMid        = "ugh to make the mid anch"
		asstTail       = "session indexer fixture."
		oldUserLineNo  = 4
		oldAsstLineNo  = 5
		newUserLineNo  = 10
		newAsstLineNo  = 14
	)

	i := &Indexer{FilePath: fixture}
	if err := i.Refresh(); err != nil {
		t.Fatalf("Refresh returned error: %v", err)
	}

	got := i.Messages()
	if len(got) != 4 {
		t.Fatalf("Messages length = %d, want 4", len(got))
	}

	if got[0].Role != "user" {
		t.Fatalf("first role = %q, want %q", got[0].Role, "user")
	}
	if got[0].TurnID != oldTurnID {
		t.Fatalf("first turn id = %q, want %q", got[0].TurnID, oldTurnID)
	}
	if got[0].LineNo != oldUserLineNo {
		t.Fatalf("first line no = %d, want %d", got[0].LineNo, oldUserLineNo)
	}
	if got[0].TextRaw != oldUserText {
		t.Fatalf("first text raw = %q, want %q", got[0].TextRaw, oldUserText)
	}

	if got[1].Role != "assistant" {
		t.Fatalf("second role = %q, want %q", got[1].Role, "assistant")
	}
	if got[1].TurnID != oldTurnID {
		t.Fatalf("second turn id = %q, want %q", got[1].TurnID, oldTurnID)
	}
	if got[1].LineNo != oldAsstLineNo {
		t.Fatalf("second line no = %d, want %d", got[1].LineNo, oldAsstLineNo)
	}
	if got[1].TextRaw != oldAsstText {
		t.Fatalf("second text raw = %q, want %q", got[1].TextRaw, oldAsstText)
	}

	if got[2].Role != "user" {
		t.Fatalf("third role = %q, want %q", got[2].Role, "user")
	}
	if got[2].TurnID != wantTurnID {
		t.Fatalf("third turn id = %q, want %q", got[2].TurnID, wantTurnID)
	}
	if got[2].LineNo != newUserLineNo {
		t.Fatalf("third line no = %d, want %d", got[2].LineNo, newUserLineNo)
	}
	if got[2].TextRaw != userText {
		t.Fatalf("third text raw = %q, want %q", got[2].TextRaw, userText)
	}
	if got[2].AnchorHead != userHead || got[2].AnchorMid != userMid || got[2].AnchorTail != userTail {
		t.Fatalf("third anchors = (%q, %q, %q), want (%q, %q, %q)", got[2].AnchorHead, got[2].AnchorMid, got[2].AnchorTail, userHead, userMid, userTail)
	}

	if got[3].Role != "assistant" {
		t.Fatalf("fourth role = %q, want %q", got[3].Role, "assistant")
	}
	if got[3].TurnID != wantTurnID {
		t.Fatalf("fourth turn id = %q, want %q", got[3].TurnID, wantTurnID)
	}
	if got[3].LineNo != newAsstLineNo {
		t.Fatalf("fourth line no = %d, want %d", got[3].LineNo, newAsstLineNo)
	}
	if got[3].TextRaw != asstText {
		t.Fatalf("fourth text raw = %q, want %q", got[3].TextRaw, asstText)
	}
	if got[3].AnchorHead != asstHead || got[3].AnchorMid != asstMid || got[3].AnchorTail != asstTail {
		t.Fatalf("fourth anchors = (%q, %q, %q), want (%q, %q, %q)", got[3].AnchorHead, got[3].AnchorMid, got[3].AnchorTail, asstHead, asstMid, asstTail)
	}

	for _, msg := range got {
		if msg.TextNorm == NormalizeText("# AGENTS.md instructions for /Users/zihao/.codex") {
			t.Fatal("AGENTS wrapper text should not be indexed")
		}
		if msg.TextNorm == NormalizeText("<environment_context>\n  <cwd>/Users/zihao/.codex</cwd>\n  <shell>zsh</shell>\n</environment_context>") {
			t.Fatal("environment_context wrapper text should not be indexed")
		}
	}
}

func TestNormalizeTextCollapsesWhitespace(t *testing.T) {
	got := NormalizeText("  hello\tworld\n\n Codex  ")
	want := "hello world Codex"
	if got != want {
		t.Fatalf("NormalizeText = %q, want %q", got, want)
	}
}
