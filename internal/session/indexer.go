package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

type MessageAnchor struct {
	Seq        int
	Role       string
	TurnID     string
	Timestamp  time.Time
	TextRaw    string
	TextNorm   string
	AnchorHead string
	AnchorMid  string
	AnchorTail string
	FilePath   string
	LineNo     int
}

type messageState struct {
	Best       messageDraft
	SourceMask uint8
}

type Indexer struct {
	FilePath string
	messages []MessageAnchor
}

func (i *Indexer) Refresh() error {
	if i == nil {
		return errors.New("nil indexer")
	}
	if i.FilePath == "" {
		return errors.New("indexer file path is required")
	}

	messages, err := readIndexedMessages(i.FilePath)
	if err != nil {
		return err
	}
	i.messages = messages
	return nil
}

func (i *Indexer) Messages() []MessageAnchor {
	if i == nil || len(i.messages) == 0 {
		return nil
	}
	out := make([]MessageAnchor, len(i.messages))
	copy(out, i.messages)
	return out
}

func NormalizeText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func readIndexedMessages(filePath string) ([]MessageAnchor, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	var (
		currentTurn         string
		pending             = make(map[string]messageDraft)
		indexed             = make(map[string]messageState)
		pendingNextTurn     bool
		seenAssistantInTurn bool
	)

	flushPending := func(turnID string) {
		if turnID == "" {
			return
		}
		currentTurn = turnID
		pendingNextTurn = false
		seenAssistantInTurn = false
		for key, draft := range pending {
			draft.TurnID = turnID
			upsertDraft(indexed, turnID+"\x00"+draft.Role+"\x00"+draft.TextNorm, draft)
			if draft.Role == "assistant" {
				seenAssistantInTurn = true
			}
			delete(pending, key)
		}
	}

	commitDraft := func(draft messageDraft) {
		if draft.TextNorm == "" {
			return
		}
		if draft.TurnID == "" {
			draft.TurnID = currentTurn
		}
		if draft.TurnID == "" {
			return
		}
		key := draft.TurnID + "\x00" + draft.Role + "\x00" + draft.TextNorm
		upsertDraft(indexed, key, draft)
		if draft.Role == "assistant" {
			seenAssistantInTurn = true
		}
	}

	for lineNo := 1; scanner.Scan(); lineNo++ {
		var envelope struct {
			Type      string          `json:"type"`
			Timestamp string          `json:"timestamp"`
			Payload   json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &envelope); err != nil {
			return nil, fmt.Errorf("parse line %d: %w", lineNo, err)
		}

		ts, _ := parseTimestamp(envelope.Timestamp)

		switch envelope.Type {
		case "event_msg":
			var meta struct {
				Type    string `json:"type"`
				TurnID  string `json:"turn_id"`
				Message string `json:"message"`
				Phase   string `json:"phase"`
			}
			if err := json.Unmarshal(envelope.Payload, &meta); err != nil {
				return nil, fmt.Errorf("parse line %d event_msg: %w", lineNo, err)
			}
			switch meta.Type {
			case "task_started":
				flushPending(meta.TurnID)
			case "user_message":
				draft := messageDraft{
					SourceRank: sourceEventUserMessage,
					SourceMask: sourceMaskUserEvent,
					Role:       "user",
					Timestamp:  ts,
					TextRaw:    meta.Message,
					TextNorm:   NormalizeText(meta.Message),
					FilePath:   filePath,
					LineNo:     lineNo,
					TurnID:     currentTurn,
				}
				if currentTurn == "" {
					upsertPending(pending, draft.Role+"\x00"+draft.TextNorm, draft)
					continue
				}
				if seenAssistantInTurn {
					pendingNextTurn = true
					upsertPending(pending, draft.Role+"\x00"+draft.TextNorm, draft)
					continue
				}
				commitDraft(draft)
			case "agent_message":
				draft := messageDraft{
					SourceRank: sourceEventAgentMessage,
					SourceMask: sourceMaskAgentEvent,
					Role:       "assistant",
					Timestamp:  ts,
					TextRaw:    meta.Message,
					TextNorm:   NormalizeText(meta.Message),
					FilePath:   filePath,
					LineNo:     lineNo,
					TurnID:     currentTurn,
				}
				if currentTurn == "" || pendingNextTurn {
					upsertPending(pending, draft.Role+"\x00"+draft.TextNorm, draft)
					continue
				}
				commitDraft(draft)
			}
		case "turn_context":
			var turnContext struct {
				TurnID string `json:"turn_id"`
			}
			if err := json.Unmarshal(envelope.Payload, &turnContext); err != nil {
				return nil, fmt.Errorf("parse line %d turn_context: %w", lineNo, err)
			}
			flushPending(turnContext.TurnID)
		case "response_item":
			var item struct {
				Type    string `json:"type"`
				Role    string `json:"role"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			}
			if err := json.Unmarshal(envelope.Payload, &item); err != nil {
				return nil, fmt.Errorf("parse line %d response_item: %w", lineNo, err)
			}
			if item.Type != "message" {
				continue
			}
			role := strings.TrimSpace(item.Role)
			if role != "user" && role != "assistant" {
				continue
			}
			draft := messageDraft{
				SourceRank: sourceResponseItemMessage,
				SourceMask: sourceMaskResponseItem,
				Role:       role,
				Timestamp:  ts,
				TextRaw:    strings.TrimSpace(joinMessageContent(item.Content)),
				TextNorm:   NormalizeText(joinMessageContent(item.Content)),
				FilePath:   filePath,
				LineNo:     lineNo,
				TurnID:     currentTurn,
			}
			if role == "user" {
				if currentTurn == "" {
					upsertPending(pending, draft.Role+"\x00"+draft.TextNorm, draft)
					continue
				}
				if seenAssistantInTurn {
					pendingNextTurn = true
					upsertPending(pending, draft.Role+"\x00"+draft.TextNorm, draft)
					continue
				}
				commitDraft(draft)
				continue
			}
			if currentTurn == "" || pendingNextTurn {
				upsertPending(pending, draft.Role+"\x00"+draft.TextNorm, draft)
				continue
			}
			commitDraft(draft)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	if len(indexed) == 0 {
		return nil, nil
	}

	out := make([]MessageAnchor, 0, len(indexed))
	for _, state := range indexed {
		draft := state.Best
		if draft.TurnID == "" || !shouldKeepMessage(state) {
			continue
		}
		out = append(out, draft.toAnchor())
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].LineNo == out[j].LineNo {
			if out[i].Timestamp.Equal(out[j].Timestamp) {
				return out[i].Seq < out[j].Seq
			}
			return out[i].Timestamp.Before(out[j].Timestamp)
		}
		return out[i].LineNo < out[j].LineNo
	})
	for idx := range out {
		out[idx].Seq = idx + 1
	}

	return out, nil
}

type messageDraft struct {
	SourceRank int
	SourceMask uint8
	Role       string
	TurnID     string
	Timestamp  time.Time
	TextRaw    string
	TextNorm   string
	FilePath   string
	LineNo     int
}

const (
	sourceEventUserMessage = iota
	sourceEventAgentMessage
	sourceResponseItemMessage
)

const (
	sourceMaskUserEvent uint8 = 1 << iota
	sourceMaskAgentEvent
	sourceMaskResponseItem
)

func upsertDraft(store map[string]messageState, key string, draft messageDraft) {
	existing, ok := store[key]
	if !ok {
		store[key] = messageState{
			Best:       draft,
			SourceMask: draft.SourceMask,
		}
		return
	}

	existing.SourceMask |= draft.SourceMask
	if draft.SourceRank > existing.Best.SourceRank || (draft.SourceRank == existing.Best.SourceRank && draft.LineNo < existing.Best.LineNo) {
		existing.Best = draft
	}
	store[key] = existing
}

func upsertPending(store map[string]messageDraft, key string, draft messageDraft) {
	existing, ok := store[key]
	if !ok {
		store[key] = draft
		return
	}

	existing.SourceMask |= draft.SourceMask
	if draft.SourceRank > existing.SourceRank || (draft.SourceRank == existing.SourceRank && draft.LineNo < existing.LineNo) {
		existing.SourceRank = draft.SourceRank
		existing.Role = draft.Role
		existing.TurnID = draft.TurnID
		existing.Timestamp = draft.Timestamp
		existing.TextRaw = draft.TextRaw
		existing.TextNorm = draft.TextNorm
		existing.FilePath = draft.FilePath
		existing.LineNo = draft.LineNo
	}
	store[key] = existing
}

func shouldKeepMessage(state messageState) bool {
	if state.Best.Role != "user" {
		return true
	}
	return state.SourceMask&sourceMaskUserEvent != 0
}

func (d messageDraft) toAnchor() MessageAnchor {
	return MessageAnchor{
		Role:       d.Role,
		TurnID:     d.TurnID,
		Timestamp:  d.Timestamp,
		TextRaw:    d.TextRaw,
		TextNorm:   d.TextNorm,
		AnchorHead: anchorSlice(d.TextNorm, 0),
		AnchorMid:  anchorSlice(d.TextNorm, 1),
		AnchorTail: anchorSlice(d.TextNorm, 2),
		FilePath:   d.FilePath,
		LineNo:     d.LineNo,
	}
}

func joinMessageContent(parts []struct {
	Type string `json:"type"`
	Text string `json:"text"`
}) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, part := range parts {
		if part.Text == "" {
			continue
		}
		b.WriteString(part.Text)
	}
	return b.String()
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
