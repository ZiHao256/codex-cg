package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrNoMatchingSession = errors.New("no matching rollout session")
	ErrAmbiguousSession  = errors.New("ambiguous session candidates")
)

type BoundSession struct {
	SessionID string
	FilePath  string
	CWD       string
	StartedAt time.Time
}

type rolloutCandidate struct {
	filePath   string
	sessionID  string
	cwd        string
	startedAt  time.Time
	modifiedAt time.Time
}

func WaitUntilBound(ctx context.Context, codexHome, cwd string, startedAt time.Time) (BoundSession, error) {
	if err := ctx.Err(); err != nil {
		return BoundSession{}, err
	}

	codexHome = filepath.Clean(codexHome)
	cwd = filepath.Clean(cwd)

	candidates, err := scanRolloutCandidates(ctx, codexHome)
	if err != nil {
		return BoundSession{}, err
	}
	var fresh []rolloutCandidate
	for _, candidate := range candidates {
		if filepath.Clean(candidate.cwd) != cwd {
			continue
		}
		if candidate.modifiedAt.Before(startedAt) {
			continue
		}
		fresh = append(fresh, candidate)
	}
	if len(fresh) == 0 {
		return BoundSession{}, fmt.Errorf("%w: cwd=%s started_at=%s", ErrNoMatchingSession, cwd, startedAt.UTC().Format(time.RFC3339Nano))
	}
	if len(fresh) > 1 {
		return BoundSession{}, fmt.Errorf("%w: cwd=%s started_at=%s", ErrAmbiguousSession, cwd, startedAt.UTC().Format(time.RFC3339Nano))
	}
	return boundSessionFromCandidate(fresh[0]), nil
}

func BindLatestInCWD(ctx context.Context, codexHome, cwd string) (BoundSession, error) {
	if err := ctx.Err(); err != nil {
		return BoundSession{}, err
	}

	codexHome = filepath.Clean(codexHome)
	cwd = filepath.Clean(cwd)

	candidates, err := scanRolloutCandidates(ctx, codexHome)
	if err != nil {
		return BoundSession{}, err
	}

	var latest *rolloutCandidate
	for i := range candidates {
		candidate := candidates[i]
		if filepath.Clean(candidate.cwd) != cwd {
			continue
		}
		if latest == nil || newerRolloutCandidate(candidate, *latest) {
			copyCandidate := candidate
			latest = &copyCandidate
		}
	}
	if latest == nil {
		return BoundSession{}, fmt.Errorf("%w: cwd=%s", ErrNoMatchingSession, cwd)
	}
	return boundSessionFromCandidate(*latest), nil
}

func BindSessionID(ctx context.Context, codexHome, sessionID string) (BoundSession, error) {
	if err := ctx.Err(); err != nil {
		return BoundSession{}, err
	}

	codexHome = filepath.Clean(codexHome)

	candidates, err := scanRolloutCandidates(ctx, codexHome)
	if err != nil {
		return BoundSession{}, err
	}

	var matches []rolloutCandidate
	for _, candidate := range candidates {
		if candidate.sessionID != sessionID {
			continue
		}
		matches = append(matches, candidate)
	}
	if len(matches) == 0 {
		return BoundSession{}, fmt.Errorf("%w: session_id=%s", ErrNoMatchingSession, sessionID)
	}
	if len(matches) > 1 {
		return BoundSession{}, fmt.Errorf("%w: session_id=%s", ErrAmbiguousSession, sessionID)
	}
	return boundSessionFromCandidate(matches[0]), nil
}

func BindResumeReference(ctx context.Context, codexHome, resumeRef string) (BoundSession, error) {
	if err := ctx.Err(); err != nil {
		return BoundSession{}, err
	}

	if bound, err := BindSessionID(ctx, codexHome, resumeRef); err == nil {
		return bound, nil
	} else if !errors.Is(err, ErrNoMatchingSession) {
		return BoundSession{}, err
	}

	sessionID, err := resolveThreadNameSessionID(ctx, codexHome, resumeRef)
	if err != nil {
		return BoundSession{}, err
	}
	return BindSessionID(ctx, codexHome, sessionID)
}

func boundSessionFromCandidate(candidate rolloutCandidate) BoundSession {
	return BoundSession{
		SessionID: candidate.sessionID,
		FilePath:  candidate.filePath,
		CWD:       candidate.cwd,
		StartedAt: candidate.startedAt,
	}
}

func newerRolloutCandidate(left, right rolloutCandidate) bool {
	if left.modifiedAt.After(right.modifiedAt) {
		return true
	}
	if right.modifiedAt.After(left.modifiedAt) {
		return false
	}
	if left.startedAt.After(right.startedAt) {
		return true
	}
	if right.startedAt.After(left.startedAt) {
		return false
	}
	return left.filePath > right.filePath
}

func scanRolloutCandidates(ctx context.Context, codexHome string) ([]rolloutCandidate, error) {
	var candidates []rolloutCandidate

	err := filepath.WalkDir(codexHome, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		base := filepath.Base(path)
		if !strings.HasPrefix(base, "rollout-") || !strings.HasSuffix(base, ".jsonl") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}

		candidate, ok, err := parseRolloutCandidate(path)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		candidate.modifiedAt = info.ModTime()

		candidates = append(candidates, candidate)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return candidates, nil
}

func resolveThreadNameSessionID(ctx context.Context, codexHome, threadName string) (string, error) {
	path := filepath.Join(filepath.Clean(codexHome), "session_index.jsonl")
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: session_ref=%s", ErrNoMatchingSession, threadName)
		}
		return "", err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	var (
		bestID      string
		bestUpdated time.Time
		found       bool
	)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		var entry struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
			UpdatedAt  string `json:"updated_at"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			return "", err
		}
		if entry.ID == "" || entry.ThreadName != threadName {
			continue
		}

		updatedAt, ok := parseTimestamp(entry.UpdatedAt)
		if !ok {
			updatedAt = time.Time{}
		}
		if !found || updatedAt.After(bestUpdated) || updatedAt.Equal(bestUpdated) {
			bestID = entry.ID
			bestUpdated = updatedAt
			found = true
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("%w: session_ref=%s", ErrNoMatchingSession, threadName)
	}
	return bestID, nil
}

func parseRolloutCandidate(path string) (rolloutCandidate, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return rolloutCandidate{}, false, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var envelope struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &envelope); err != nil {
			return rolloutCandidate{}, false, err
		}
		if envelope.Type != "session_meta" {
			continue
		}

		var meta struct {
			ID        string `json:"id"`
			Timestamp string `json:"timestamp"`
			CWD       string `json:"cwd"`
		}
		if err := json.Unmarshal(envelope.Payload, &meta); err != nil {
			return rolloutCandidate{}, false, err
		}

		startedAt, ok := parseTimestamp(meta.Timestamp)
		if !ok {
			startedAt, ok = parseTimestampFromFilename(path)
		}
		if !ok {
			return rolloutCandidate{}, false, nil
		}
		if meta.ID == "" || meta.CWD == "" {
			return rolloutCandidate{}, false, nil
		}

		return rolloutCandidate{
			filePath:  path,
			sessionID: meta.ID,
			cwd:       meta.CWD,
			startedAt: startedAt,
		}, true, nil
	}
	if err := scanner.Err(); err != nil {
		return rolloutCandidate{}, false, err
	}

	return rolloutCandidate{}, false, nil
}

func parseTimestamp(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if ts, err := time.Parse(layout, raw); err == nil {
			return ts, true
		}
	}
	return time.Time{}, false
}

func parseTimestampFromFilename(path string) (time.Time, bool) {
	base := filepath.Base(path)
	const prefix = "rollout-"
	const suffix = ".jsonl"
	if !strings.HasPrefix(base, prefix) || !strings.HasSuffix(base, suffix) {
		return time.Time{}, false
	}
	stem := strings.TrimSuffix(strings.TrimPrefix(base, prefix), suffix)
	if len(stem) < len("2006-01-02T15-04-05") {
		return time.Time{}, false
	}
	if ts, err := time.ParseInLocation("2006-01-02T15-04-05", stem[:19], time.Local); err == nil {
		return ts, true
	}
	return time.Time{}, false
}
