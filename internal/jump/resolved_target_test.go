package jump

import (
	"errors"
	"testing"

	"github.com/ZiHao256/codex-cg/internal/session"
)

func TestResolveTargetIncludesNeighborHints(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "user",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "first message",
			AnchorHead: "first message",
			AnchorMid:  "first message",
			AnchorTail: "first message",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        2,
			LineNo:     20,
			TextNorm:   "target message",
			AnchorHead: "target message",
			AnchorMid:  "target message",
			AnchorTail: "target message",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-2",
			Role:       "user",
			Seq:        3,
			LineNo:     30,
			TextNorm:   "last message",
			AnchorHead: "last message",
			AnchorMid:  "last message",
			AnchorTail: "last message",
		},
	}

	got, err := ResolveTarget(messages, messages[1])
	if err != nil {
		t.Fatalf("ResolveTarget returned error: %v", err)
	}

	if got.SessionFilePath != "/tmp/session.jsonl" {
		t.Fatalf("SessionFilePath = %q, want %q", got.SessionFilePath, "/tmp/session.jsonl")
	}
	if got.TurnID != "turn-1" {
		t.Fatalf("TurnID = %q, want %q", got.TurnID, "turn-1")
	}
	if got.Role != "assistant" {
		t.Fatalf("Role = %q, want %q", got.Role, "assistant")
	}
	if got.Seq != 2 {
		t.Fatalf("Seq = %d, want %d", got.Seq, 2)
	}
	if got.LineNo != 20 {
		t.Fatalf("LineNo = %d, want %d", got.LineNo, 20)
	}
	if got.TextNorm != "target message" {
		t.Fatalf("TextNorm = %q, want %q", got.TextNorm, "target message")
	}
	if got.AnchorHead != "target message" || got.AnchorMid != "target message" || got.AnchorTail != "target message" {
		t.Fatalf("anchor fields = (%q, %q, %q), want all %q", got.AnchorHead, got.AnchorMid, got.AnchorTail, "target message")
	}
	if got.PrevWeakHint != "first message" {
		t.Fatalf("PrevWeakHint = %q, want %q", got.PrevWeakHint, "first message")
	}
	if got.NextWeakHint != "last message" {
		t.Fatalf("NextWeakHint = %q, want %q", got.NextWeakHint, "last message")
	}
}

func TestResolveTargetFirstMessageHasEmptyPrevWeakHint(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "user",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "first message",
			AnchorHead: "first message",
			AnchorMid:  "first message",
			AnchorTail: "first message",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        2,
			LineNo:     20,
			TextNorm:   "second message",
			AnchorHead: "second message",
			AnchorMid:  "second message",
			AnchorTail: "second message",
		},
	}

	got, err := ResolveTarget(messages, messages[0])
	if err != nil {
		t.Fatalf("ResolveTarget returned error: %v", err)
	}
	if got.PrevWeakHint != "" {
		t.Fatalf("PrevWeakHint = %q, want empty", got.PrevWeakHint)
	}
	if got.NextWeakHint != "second message" {
		t.Fatalf("NextWeakHint = %q, want %q", got.NextWeakHint, "second message")
	}
}

func TestResolveTargetLastMessageHasEmptyNextWeakHint(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "user",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "first message",
			AnchorHead: "first message",
			AnchorMid:  "first message",
			AnchorTail: "first message",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        2,
			LineNo:     20,
			TextNorm:   "second message",
			AnchorHead: "second message",
			AnchorMid:  "second message",
			AnchorTail: "second message",
		},
	}

	got, err := ResolveTarget(messages, messages[1])
	if err != nil {
		t.Fatalf("ResolveTarget returned error: %v", err)
	}
	if got.PrevWeakHint != "first message" {
		t.Fatalf("PrevWeakHint = %q, want %q", got.PrevWeakHint, "first message")
	}
	if got.NextWeakHint != "" {
		t.Fatalf("NextWeakHint = %q, want empty", got.NextWeakHint)
	}
}

func TestResolveTargetRejectsSelectionOutsideMessageList(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "user",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "first message",
			AnchorHead: "first message",
			AnchorMid:  "first message",
			AnchorTail: "first message",
		},
	}

	_, err := ResolveTarget(messages, session.MessageAnchor{
		FilePath:   "/tmp/session.jsonl",
		TurnID:     "turn-1",
		Role:       "assistant",
		Seq:        2,
		LineNo:     20,
		TextNorm:   "missing target",
		AnchorHead: "missing target",
		AnchorMid:  "missing target",
		AnchorTail: "missing target",
	})
	if !errors.Is(err, errResolveTargetNotPresent) {
		t.Fatalf("ResolveTarget error = %v, want %v", err, errResolveTargetNotPresent)
	}
}

func TestResolveTargetUsesLocalIdentityForRepeatedText(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "repeated text",
			AnchorHead: "repeated text",
			AnchorMid:  "repeated text",
			AnchorTail: "repeated text",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-2",
			Role:       "assistant",
			Seq:        2,
			LineNo:     20,
			TextNorm:   "repeated text",
			AnchorHead: "repeated text",
			AnchorMid:  "repeated text",
			AnchorTail: "repeated text",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-2",
			Role:       "user",
			Seq:        3,
			LineNo:     30,
			TextNorm:   "tail message",
			AnchorHead: "tail message",
			AnchorMid:  "tail message",
			AnchorTail: "tail message",
		},
	}

	got, err := ResolveTarget(messages, messages[1])
	if err != nil {
		t.Fatalf("ResolveTarget returned error: %v", err)
	}
	if got.TurnID != "turn-2" || got.Seq != 2 || got.LineNo != 20 {
		t.Fatalf("resolved identity = (%q, %d, %d), want (%q, %d, %d)", got.TurnID, got.Seq, got.LineNo, "turn-2", 2, 20)
	}
	if got.PrevWeakHint != "repeated text" {
		t.Fatalf("PrevWeakHint = %q, want %q", got.PrevWeakHint, "repeated text")
	}
	if got.NextWeakHint != "tail message" {
		t.Fatalf("NextWeakHint = %q, want %q", got.NextWeakHint, "tail message")
	}
}

func TestResolveTargetRejectsDuplicateFullIdentity(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "duplicate target msg",
			AnchorHead: "duplicate target msg",
			AnchorMid:  "duplicate target msg",
			AnchorTail: "duplicate target msg",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "duplicate target msg",
			AnchorHead: "duplicate target msg",
			AnchorMid:  "duplicate target msg",
			AnchorTail: "duplicate target msg",
		},
	}

	_, err := ResolveTarget(messages, messages[0])
	if !errors.Is(err, errResolveTargetNotSpecific) {
		t.Fatalf("ResolveTarget error = %v, want %v", err, errResolveTargetNotSpecific)
	}
}

func TestResolveTargetRejectsMismatchedAnchorSegmentDespiteMatchingOtherFields(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "anchor mismatch target",
			AnchorHead: "anchor mismatch target",
			AnchorMid:  "anchor mismatch target",
			AnchorTail: "anchor mismatch target",
		},
	}

	_, err := ResolveTarget(messages, session.MessageAnchor{
		FilePath:   "/tmp/session.jsonl",
		TurnID:     "turn-1",
		Role:       "assistant",
		Seq:        1,
		LineNo:     10,
		TextNorm:   "anchor mismatch target",
		AnchorHead: "anchor mismatch target",
		AnchorMid:  "anchor mismatch target",
		AnchorTail: "anchor mismatch targe!",
	})
	if !errors.Is(err, errResolveTargetNotSpecific) {
		t.Fatalf("ResolveTarget error = %v, want %v", err, errResolveTargetNotSpecific)
	}
}

func TestResolveTargetRejectsWeakIdentityThatOnlyMatchesOneCurrentMessage(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "target message",
			AnchorHead: "target message",
			AnchorMid:  "target message",
			AnchorTail: "target message",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-2",
			Role:       "assistant",
			Seq:        2,
			LineNo:     20,
			TextNorm:   "other message",
			AnchorHead: "other message",
			AnchorMid:  "other message",
			AnchorTail: "other message",
		},
	}

	_, err := ResolveTarget(messages, session.MessageAnchor{
		FilePath:   "/tmp/session.jsonl",
		Role:       "assistant",
		TextNorm:   "target message",
		AnchorHead: "target message",
		AnchorMid:  "target message",
		AnchorTail: "target message",
	})
	if !errors.Is(err, errResolveTargetNotSpecific) {
		t.Fatalf("ResolveTarget error = %v, want %v", err, errResolveTargetNotSpecific)
	}
}

func TestResolveTargetRejectsWeakIdentityWhenItWouldMatchMultipleMessages(t *testing.T) {
	t.Parallel()

	messages := []session.MessageAnchor{
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-1",
			Role:       "assistant",
			Seq:        1,
			LineNo:     10,
			TextNorm:   "repeated text",
			AnchorHead: "repeated text",
			AnchorMid:  "repeated text",
			AnchorTail: "repeated text",
		},
		{
			FilePath:   "/tmp/session.jsonl",
			TurnID:     "turn-2",
			Role:       "assistant",
			Seq:        2,
			LineNo:     20,
			TextNorm:   "repeated text",
			AnchorHead: "repeated text",
			AnchorMid:  "repeated text",
			AnchorTail: "repeated text",
		},
	}

	_, err := ResolveTarget(messages, session.MessageAnchor{
		FilePath:   "/tmp/session.jsonl",
		Role:       "assistant",
		TextNorm:   "repeated text",
		AnchorHead: "repeated text",
		AnchorMid:  "repeated text",
		AnchorTail: "repeated text",
	})
	if !errors.Is(err, errResolveTargetNotSpecific) {
		t.Fatalf("ResolveTarget error = %v, want %v", err, errResolveTargetNotSpecific)
	}
}

func TestResolveTargetRejectsEmptyMessageList(t *testing.T) {
	t.Parallel()

	_, err := ResolveTarget(nil, session.MessageAnchor{
		FilePath:   "/tmp/session.jsonl",
		TurnID:     "turn-1",
		Role:       "assistant",
		Seq:        1,
		LineNo:     10,
		TextNorm:   "target",
		AnchorHead: "target",
		AnchorMid:  "target",
		AnchorTail: "target",
	})
	if !errors.Is(err, errResolveTargetEmptyList) {
		t.Fatalf("ResolveTarget error = %v, want %v", err, errResolveTargetEmptyList)
	}
}
