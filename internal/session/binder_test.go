package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWaitUntilBoundSelectsBestRolloutByStartedAtAndCWD(t *testing.T) {
	codexHome := t.TempDir()
	cwd := filepath.Join(codexHome, "repo")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}

	startedAt := time.Date(2026, 3, 22, 2, 0, 0, 0, time.UTC)
	writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-00-00-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.jsonl", "session-a", cwd, startedAt.Add(5*time.Second), startedAt.Add(-time.Minute))
	wantPath := writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T09-00-00-ffffffff-1111-2222-3333-444444444444.jsonl", "session-b", cwd, startedAt.Add(-time.Hour), startedAt.Add(10*time.Second))
	writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-03-00-99999999-8888-7777-6666-555555555555.jsonl", "session-c", filepath.Join(codexHome, "other"), startedAt.Add(5*time.Second), startedAt.Add(20*time.Second))

	got, err := WaitUntilBound(context.Background(), codexHome, cwd, startedAt)
	if err != nil {
		t.Fatalf("WaitUntilBound returned error: %v", err)
	}
	if got.SessionID != "session-b" {
		t.Fatalf("SessionID = %q, want %q", got.SessionID, "session-b")
	}
	if got.FilePath != wantPath {
		t.Fatalf("FilePath = %q, want %q", got.FilePath, wantPath)
	}
	if got.CWD != cwd {
		t.Fatalf("CWD = %q, want %q", got.CWD, cwd)
	}
	if !got.StartedAt.Equal(startedAt.Add(-time.Hour)) {
		t.Fatalf("StartedAt = %s, want %s", got.StartedAt, startedAt.Add(-time.Hour))
	}
}

func TestWaitUntilBoundReportsAmbiguousCandidates(t *testing.T) {
	codexHome := t.TempDir()
	cwd := filepath.Join(codexHome, "repo")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}

	startedAt := time.Date(2026, 3, 22, 2, 0, 0, 0, time.UTC)
	writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-00-00-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.jsonl", "session-a", cwd, startedAt.Add(-time.Minute), startedAt.Add(5*time.Second))
	writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-00-01-ffffffff-1111-2222-3333-444444444444.jsonl", "session-b", cwd, startedAt.Add(-2*time.Minute), startedAt.Add(10*time.Second))

	_, err := WaitUntilBound(context.Background(), codexHome, cwd, startedAt)
	if err == nil {
		t.Fatal("expected ambiguous error")
	}
	if !errors.Is(err, ErrAmbiguousSession) {
		t.Fatalf("error = %v, want ErrAmbiguousSession", err)
	}
}

func TestWaitUntilBoundIgnoresStaleRolloutsThatNeverUpdatedAfterWrapperStart(t *testing.T) {
	codexHome := t.TempDir()
	cwd := filepath.Join(codexHome, "repo")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}

	startedAt := time.Date(2026, 3, 22, 2, 0, 0, 0, time.UTC)
	writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-00-00-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.jsonl", "session-a", cwd, startedAt.Add(2*time.Second), startedAt.Add(-time.Minute))

	_, err := WaitUntilBound(context.Background(), codexHome, cwd, startedAt)
	if err == nil {
		t.Fatal("expected no matching session error")
	}
	if !errors.Is(err, ErrNoMatchingSession) {
		t.Fatalf("error = %v, want ErrNoMatchingSession", err)
	}
}

func TestBindLatestInCWDSelectsMostRecentlyModifiedRollout(t *testing.T) {
	codexHome := t.TempDir()
	cwd := filepath.Join(codexHome, "repo")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}

	writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-00-00-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.jsonl", "session-a", cwd, time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC), time.Date(2026, 3, 23, 1, 0, 0, 0, time.UTC))
	wantPath := writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-10-00-ffffffff-1111-2222-3333-444444444444.jsonl", "session-b", cwd, time.Date(2026, 3, 22, 10, 10, 0, 0, time.UTC), time.Date(2026, 3, 23, 2, 0, 0, 0, time.UTC))
	writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-20-00-99999999-8888-7777-6666-555555555555.jsonl", "session-c", filepath.Join(codexHome, "other"), time.Date(2026, 3, 22, 10, 20, 0, 0, time.UTC), time.Date(2026, 3, 23, 3, 0, 0, 0, time.UTC))

	got, err := BindLatestInCWD(context.Background(), codexHome, cwd)
	if err != nil {
		t.Fatalf("BindLatestInCWD returned error: %v", err)
	}
	if got.SessionID != "session-b" {
		t.Fatalf("SessionID = %q, want %q", got.SessionID, "session-b")
	}
	if got.FilePath != wantPath {
		t.Fatalf("FilePath = %q, want %q", got.FilePath, wantPath)
	}
}

func TestBindSessionIDReturnsMatchingRollout(t *testing.T) {
	codexHome := t.TempDir()
	cwd := filepath.Join(codexHome, "repo")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}

	wantPath := writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-10-00-ffffffff-1111-2222-3333-444444444444.jsonl", "session-b", cwd, time.Date(2026, 3, 22, 10, 10, 0, 0, time.UTC), time.Date(2026, 3, 23, 2, 0, 0, 0, time.UTC))

	got, err := BindSessionID(context.Background(), codexHome, "session-b")
	if err != nil {
		t.Fatalf("BindSessionID returned error: %v", err)
	}
	if got.SessionID != "session-b" {
		t.Fatalf("SessionID = %q, want %q", got.SessionID, "session-b")
	}
	if got.FilePath != wantPath {
		t.Fatalf("FilePath = %q, want %q", got.FilePath, wantPath)
	}
}

func TestBindResumeReferenceResolvesThreadNameFromSessionIndex(t *testing.T) {
	codexHome := t.TempDir()
	cwd := filepath.Join(codexHome, "repo")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}

	wantPath := writeRolloutFixture(t, codexHome, "sessions/2026/03/22/rollout-2026-03-22T10-10-00-ffffffff-1111-2222-3333-444444444444.jsonl", "session-b", cwd, time.Date(2026, 3, 22, 10, 10, 0, 0, time.UTC), time.Date(2026, 3, 23, 2, 0, 0, 0, time.UTC))
	writeSessionIndexEntry(t, codexHome, "session-b", "install and configure rtk-ai", time.Date(2026, 3, 23, 3, 0, 0, 0, time.UTC))

	got, err := BindResumeReference(context.Background(), codexHome, "install and configure rtk-ai")
	if err != nil {
		t.Fatalf("BindResumeReference returned error: %v", err)
	}
	if got.SessionID != "session-b" {
		t.Fatalf("SessionID = %q, want %q", got.SessionID, "session-b")
	}
	if got.FilePath != wantPath {
		t.Fatalf("FilePath = %q, want %q", got.FilePath, wantPath)
	}
}

func writeRolloutFixture(t *testing.T, codexHome, relPath, sessionID, cwd string, startedAt, modifiedAt time.Time) string {
	t.Helper()

	path := filepath.Join(codexHome, relPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	entry := map[string]any{
		"timestamp": startedAt.UTC().Format(time.RFC3339Nano),
		"type":      "session_meta",
		"payload": map[string]any{
			"id":        sessionID,
			"timestamp": startedAt.UTC().Format(time.RFC3339Nano),
			"cwd":       cwd,
		},
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modifiedAt, modifiedAt); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeSessionIndexEntry(t *testing.T, codexHome, sessionID, threadName string, updatedAt time.Time) {
	t.Helper()

	path := filepath.Join(codexHome, "session_index.jsonl")
	entry := map[string]any{
		"id":          sessionID,
		"thread_name": threadName,
		"updated_at":  updatedAt.UTC().Format(time.RFC3339Nano),
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	if _, err := file.Write(append(raw, '\n')); err != nil {
		t.Fatal(err)
	}
}
