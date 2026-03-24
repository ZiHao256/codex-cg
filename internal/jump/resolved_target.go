package jump

import (
	"errors"
	"fmt"

	"github.com/ZiHao256/codex-cg/internal/session"
)

var (
	errResolveTargetEmptyList   = errors.New("resolve target: message list is empty")
	errResolveTargetNotPresent  = errors.New("resolve target: selected message is not present in current message list")
	errResolveTargetNotSpecific = errors.New("resolve target: selected message cannot be uniquely or specifically resolved")
)

type ResolvedTarget struct {
	SessionFilePath string
	TurnID          string
	Role            string
	Seq             int
	LineNo          int
	TextNorm        string
	AnchorHead      string
	AnchorMid       string
	AnchorTail      string
	PrevWeakHint    string
	NextWeakHint    string
}

func ResolveTarget(messages []session.MessageAnchor, selected session.MessageAnchor) (ResolvedTarget, error) {
	if len(messages) == 0 {
		return ResolvedTarget{}, fmt.Errorf("%w", errResolveTargetEmptyList)
	}
	if !hasSufficientLocalIdentity(selected) {
		return ResolvedTarget{}, fmt.Errorf("%w", errResolveTargetNotSpecific)
	}

	var (
		matched session.MessageAnchor
		matches int
	)
	for i := range messages {
		if sameMessageIdentity(messages[i], selected) {
			matched = messages[i]
			matches++
			if matches > 1 {
				return ResolvedTarget{}, fmt.Errorf("%w", errResolveTargetNotSpecific)
			}
		}
	}
	switch matches {
	case 0:
		return ResolvedTarget{}, fmt.Errorf("%w", errResolveTargetNotPresent)
	default:
		return resolveTargetFromMessage(messages, matched), nil
	}
}

func resolveTargetFromMessage(messages []session.MessageAnchor, matched session.MessageAnchor) ResolvedTarget {
	resolved := ResolvedTarget{
		SessionFilePath: matched.FilePath,
		TurnID:          matched.TurnID,
		Role:            matched.Role,
		Seq:             matched.Seq,
		LineNo:          matched.LineNo,
		TextNorm:        matched.TextNorm,
		AnchorHead:      matched.AnchorHead,
		AnchorMid:       matched.AnchorMid,
		AnchorTail:      matched.AnchorTail,
	}
	matchIdx := -1
	for i := range messages {
		if sameMessageIdentity(messages[i], matched) {
			matchIdx = i
			break
		}
	}
	if matchIdx > 0 {
		resolved.PrevWeakHint = messages[matchIdx-1].TextNorm
	}
	if matchIdx >= 0 && matchIdx < len(messages)-1 {
		resolved.NextWeakHint = messages[matchIdx+1].TextNorm
	}

	return resolved
}

func hasSufficientLocalIdentity(selected session.MessageAnchor) bool {
	return selected.FilePath != "" &&
		selected.TurnID != "" &&
		selected.Role != "" &&
		selected.Seq > 0 &&
		selected.LineNo > 0 &&
		selected.TextNorm != "" &&
		selected.AnchorHead != "" &&
		selected.AnchorMid != "" &&
		selected.AnchorTail != "" &&
		selected.AnchorHead == anchorSlice(selected.TextNorm, 0) &&
		selected.AnchorMid == anchorSlice(selected.TextNorm, 1) &&
		selected.AnchorTail == anchorSlice(selected.TextNorm, 2)
}

func anchorSlice(text string, kind int) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return ""
	}

	const width = 24
	if len(runes) <= width {
		return text
	}

	switch kind {
	case 0:
		return string(runes[:width])
	case 1:
		midStart := (len(runes) - width) / 2
		return string(runes[midStart : midStart+width])
	default:
		return string(runes[len(runes)-width:])
	}
}

func sameMessageIdentity(left, right session.MessageAnchor) bool {
	return left.FilePath == right.FilePath &&
		left.TurnID == right.TurnID &&
		left.Role == right.Role &&
		left.Seq == right.Seq &&
		left.LineNo == right.LineNo &&
		left.TextNorm == right.TextNorm &&
		left.AnchorHead == right.AnchorHead &&
		left.AnchorMid == right.AnchorMid &&
		left.AnchorTail == right.AnchorTail
}
