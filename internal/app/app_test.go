package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiHao256/codex-cg/internal/jump"
	"github.com/ZiHao256/codex-cg/internal/overlay"
	"github.com/ZiHao256/codex-cg/internal/profile"
	"github.com/ZiHao256/codex-cg/internal/screen"
	"github.com/ZiHao256/codex-cg/internal/session"
	"github.com/creack/pty"
)

func TestBuildCodexArgs_DefaultsToPassthrough(t *testing.T) {
	got := BuildCodexArgs([]string{"resume", "--last"})
	want := []string{"resume", "--last"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestResolveBindingCwdUsesCurrentDirectoryByDefault(t *testing.T) {
	oldGetwd := appGetwd
	appGetwd = func() (string, error) { return "/tmp/app-test-cwd", nil }
	t.Cleanup(func() {
		appGetwd = oldGetwd
	})

	got, err := resolveBindingCwd([]string{"resume", "--last"})
	if err != nil {
		t.Fatalf("resolveBindingCwd returned error: %v", err)
	}
	if got != "/tmp/app-test-cwd" {
		t.Fatalf("got %q want %q", got, "/tmp/app-test-cwd")
	}
}

func TestResolveBindingCwdUsesDashCRelativePath(t *testing.T) {
	oldGetwd := appGetwd
	appGetwd = func() (string, error) { return "/tmp/app-test-cwd", nil }
	t.Cleanup(func() {
		appGetwd = oldGetwd
	})

	got, err := resolveBindingCwd([]string{"-C", "../repo", "resume"})
	if err != nil {
		t.Fatalf("resolveBindingCwd returned error: %v", err)
	}
	if got != "/tmp/repo" {
		t.Fatalf("got %q want %q", got, "/tmp/repo")
	}
}

func TestResolveBindingCwdUsesLongFlagAssignment(t *testing.T) {
	oldGetwd := appGetwd
	appGetwd = func() (string, error) { return "/tmp/app-test-cwd", nil }
	t.Cleanup(func() {
		appGetwd = oldGetwd
	})

	got, err := resolveBindingCwd([]string{"resume", "--cd=child"})
	if err != nil {
		t.Fatalf("resolveBindingCwd returned error: %v", err)
	}
	if got != "/tmp/app-test-cwd/child" {
		t.Fatalf("got %q want %q", got, "/tmp/app-test-cwd/child")
	}
}

func TestResolveBindingSpecDefaultsToFreshSession(t *testing.T) {
	got := resolveBindingSpec([]string{"resume"})
	if got.Mode != bindingModeFresh {
		t.Fatalf("mode = %v, want %v", got.Mode, bindingModeFresh)
	}
	if got.SessionID != "" {
		t.Fatalf("session id = %q, want empty", got.SessionID)
	}
}

func TestResolveBindingSpecUsesResumeLast(t *testing.T) {
	got := resolveBindingSpec([]string{"resume", "--last"})
	if got.Mode != bindingModeResumeLast {
		t.Fatalf("mode = %v, want %v", got.Mode, bindingModeResumeLast)
	}
	if got.SessionID != "" {
		t.Fatalf("session id = %q, want empty", got.SessionID)
	}
}

func TestResolveBindingSpecUsesResumeSessionID(t *testing.T) {
	got := resolveBindingSpec([]string{"-C", "../repo", "resume", "session-123"})
	if got.Mode != bindingModeResumeSessionID {
		t.Fatalf("mode = %v, want %v", got.Mode, bindingModeResumeSessionID)
	}
	if got.SessionID != "session-123" {
		t.Fatalf("session id = %q, want %q", got.SessionID, "session-123")
	}
}

func TestLoadSessionMessagesUsesResumeLastBinder(t *testing.T) {
	oldBindFresh := appBindFreshSession
	oldBindLatest := appBindLatestSession
	oldBindByID := appBindSessionID
	t.Cleanup(func() {
		appBindFreshSession = oldBindFresh
		appBindLatestSession = oldBindLatest
		appBindSessionID = oldBindByID
	})

	var freshCalls atomic.Int32
	var latestCalls atomic.Int32
	var byIDCalls atomic.Int32
	filePath := writeAppRolloutMetaFile(t, "session-last", "/tmp/repo")

	appBindFreshSession = func(context.Context, string, string, time.Time) (session.BoundSession, error) {
		freshCalls.Add(1)
		return session.BoundSession{}, errors.New("unexpected fresh bind")
	}
	appBindLatestSession = func(context.Context, string, string) (session.BoundSession, error) {
		latestCalls.Add(1)
		return session.BoundSession{
			SessionID: "session-last",
			FilePath:  filePath,
			CWD:       "/tmp/repo",
			StartedAt: time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC),
		}, nil
	}
	appBindSessionID = func(context.Context, string, string) (session.BoundSession, error) {
		byIDCalls.Add(1)
		return session.BoundSession{}, errors.New("unexpected session-id bind")
	}

	state := &runState{
		startedAt: time.Date(2026, 3, 23, 10, 0, 0, 0, time.UTC),
		cwd:       "/tmp/repo",
		codexHome: "/tmp/codex-home",
		binding: bindingSpec{
			Mode: bindingModeResumeLast,
		},
	}

	got, err := loadSessionMessages(context.Background(), state)
	if err != nil {
		t.Fatalf("loadSessionMessages returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("messages = %v, want empty refresh result", got)
	}
	if freshCalls.Load() != 0 {
		t.Fatalf("fresh bind calls = %d, want 0", freshCalls.Load())
	}
	if latestCalls.Load() != 1 {
		t.Fatalf("latest bind calls = %d, want 1", latestCalls.Load())
	}
	if byIDCalls.Load() != 0 {
		t.Fatalf("session-id bind calls = %d, want 0", byIDCalls.Load())
	}
	if state.boundSession == nil || state.boundSession.SessionID != "session-last" {
		t.Fatalf("bound session = %#v, want session-last", state.boundSession)
	}
}

func TestLoadSessionMessagesUsesResumeSessionIDBinder(t *testing.T) {
	oldBindFresh := appBindFreshSession
	oldBindLatest := appBindLatestSession
	oldBindByID := appBindSessionID
	t.Cleanup(func() {
		appBindFreshSession = oldBindFresh
		appBindLatestSession = oldBindLatest
		appBindSessionID = oldBindByID
	})

	var freshCalls atomic.Int32
	var latestCalls atomic.Int32
	var byIDCalls atomic.Int32
	filePath := writeAppRolloutMetaFile(t, "session-id-123", "/tmp/repo")

	appBindFreshSession = func(context.Context, string, string, time.Time) (session.BoundSession, error) {
		freshCalls.Add(1)
		return session.BoundSession{}, errors.New("unexpected fresh bind")
	}
	appBindLatestSession = func(context.Context, string, string) (session.BoundSession, error) {
		latestCalls.Add(1)
		return session.BoundSession{}, errors.New("unexpected latest bind")
	}
	appBindSessionID = func(_ context.Context, codexHome, sessionID string) (session.BoundSession, error) {
		byIDCalls.Add(1)
		if codexHome != "/tmp/codex-home" {
			t.Fatalf("codexHome = %q, want %q", codexHome, "/tmp/codex-home")
		}
		if sessionID != "session-id-123" {
			t.Fatalf("sessionID = %q, want %q", sessionID, "session-id-123")
		}
		return session.BoundSession{
			SessionID: "session-id-123",
			FilePath:  filePath,
			CWD:       "/tmp/repo",
			StartedAt: time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC),
		}, nil
	}

	state := &runState{
		startedAt: time.Date(2026, 3, 23, 10, 0, 0, 0, time.UTC),
		cwd:       "/tmp/repo",
		codexHome: "/tmp/codex-home",
		binding: bindingSpec{
			Mode:      bindingModeResumeSessionID,
			SessionID: "session-id-123",
		},
	}

	got, err := loadSessionMessages(context.Background(), state)
	if err != nil {
		t.Fatalf("loadSessionMessages returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("messages = %v, want empty refresh result", got)
	}
	if freshCalls.Load() != 0 {
		t.Fatalf("fresh bind calls = %d, want 0", freshCalls.Load())
	}
	if latestCalls.Load() != 0 {
		t.Fatalf("latest bind calls = %d, want 0", latestCalls.Load())
	}
	if byIDCalls.Load() != 1 {
		t.Fatalf("session-id bind calls = %d, want 1", byIDCalls.Load())
	}
	if state.boundSession == nil || state.boundSession.SessionID != "session-id-123" {
		t.Fatalf("bound session = %#v, want session-id-123", state.boundSession)
	}
}

func TestLoadSessionMessagesUsesFreshBinderByDefault(t *testing.T) {
	oldBindFresh := appBindFreshSession
	oldBindLatest := appBindLatestSession
	oldBindByID := appBindSessionID
	t.Cleanup(func() {
		appBindFreshSession = oldBindFresh
		appBindLatestSession = oldBindLatest
		appBindSessionID = oldBindByID
	})

	var freshCalls atomic.Int32
	var latestCalls atomic.Int32
	var byIDCalls atomic.Int32
	filePath := writeAppRolloutMetaFile(t, "session-fresh", "/tmp/repo")
	startedAt := time.Date(2026, 3, 23, 10, 0, 0, 0, time.UTC)

	appBindFreshSession = func(_ context.Context, codexHome, cwd string, gotStartedAt time.Time) (session.BoundSession, error) {
		freshCalls.Add(1)
		if codexHome != "/tmp/codex-home" {
			t.Fatalf("codexHome = %q, want %q", codexHome, "/tmp/codex-home")
		}
		if cwd != "/tmp/repo" {
			t.Fatalf("cwd = %q, want %q", cwd, "/tmp/repo")
		}
		if !gotStartedAt.Equal(startedAt) {
			t.Fatalf("startedAt = %s, want %s", gotStartedAt, startedAt)
		}
		return session.BoundSession{
			SessionID: "session-fresh",
			FilePath:  filePath,
			CWD:       "/tmp/repo",
			StartedAt: time.Date(2026, 3, 23, 10, 0, 1, 0, time.UTC),
		}, nil
	}
	appBindLatestSession = func(context.Context, string, string) (session.BoundSession, error) {
		latestCalls.Add(1)
		return session.BoundSession{}, errors.New("unexpected latest bind")
	}
	appBindSessionID = func(context.Context, string, string) (session.BoundSession, error) {
		byIDCalls.Add(1)
		return session.BoundSession{}, errors.New("unexpected session-id bind")
	}

	state := &runState{
		startedAt: startedAt,
		cwd:       "/tmp/repo",
		codexHome: "/tmp/codex-home",
	}

	got, err := loadSessionMessages(context.Background(), state)
	if err != nil {
		t.Fatalf("loadSessionMessages returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("messages = %v, want empty refresh result", got)
	}
	if freshCalls.Load() != 1 {
		t.Fatalf("fresh bind calls = %d, want 1", freshCalls.Load())
	}
	if latestCalls.Load() != 0 {
		t.Fatalf("latest bind calls = %d, want 0", latestCalls.Load())
	}
	if byIDCalls.Load() != 0 {
		t.Fatalf("session-id bind calls = %d, want 0", byIDCalls.Load())
	}
	if state.boundSession == nil || state.boundSession.SessionID != "session-fresh" {
		t.Fatalf("bound session = %#v, want session-fresh", state.boundSession)
	}
}

func TestRunReturnsWaitErrAfterOutputCloses(t *testing.T) {
	waitErr := errors.New("exit status 7")
	output := make(chan []byte, 1)
	output <- []byte("hello")
	close(output)

	waitRelease := make(chan struct{})
	fake := &fakeRunnerHost{
		output: output,
		waitFn: func() error {
			<-waitRelease
			return waitErr
		},
	}

	stdout := &bytes.Buffer{}
	setAppTestDeps(t, fake, stdout)

	time.AfterFunc(20*time.Millisecond, func() {
		close(waitRelease)
	})

	err := Run(context.Background(), []string{"resume"})
	if !errors.Is(err, waitErr) {
		t.Fatalf("got %v want %v", err, waitErr)
	}
	if got := stdout.String(); got != "hello" {
		t.Fatalf("got stdout %q want %q", got, "hello")
	}
	if len(fake.startArgv) != 2 || fake.startArgv[0] != "codex-test" || fake.startArgv[1] != "resume" {
		t.Fatalf("unexpected argv: %v", fake.startArgv)
	}
}

func TestRunReturnsWaitErrAfterContextCancel(t *testing.T) {
	waitErr := errors.New("wait after cancel")
	output := make(chan []byte)
	closed := make(chan struct{})

	fake := &fakeRunnerHost{
		output: output,
		waitFn: func() error {
			<-closed
			return waitErr
		},
		closeFn: func() error {
			select {
			case <-closed:
			default:
				close(closed)
				close(output)
			}
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	setAppTestDeps(t, fake, stdout)

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)

	err := Run(ctx, []string{"resume"})
	if !errors.Is(err, waitErr) {
		t.Fatalf("got %v want %v", err, waitErr)
	}
	if fake.closeCalls == 0 {
		t.Fatal("expected host close to be called")
	}
}

func TestRunDrainsTailOutputAfterWaitReturns(t *testing.T) {
	waitErr := errors.New("exit status 9")
	output := make(chan []byte, 2)
	output <- []byte("head")

	waitReturned := make(chan struct{})
	closeCalled := make(chan struct{})

	fake := &fakeRunnerHost{
		output: output,
		waitFn: func() error {
			close(waitReturned)
			return waitErr
		},
		closeFn: func() error {
			select {
			case <-closeCalled:
			default:
				close(closeCalled)
			}
			return nil
		},
	}

	go func() {
		<-waitReturned
		select {
		case <-closeCalled:
			close(output)
			return
		case <-time.After(20 * time.Millisecond):
		}
		output <- []byte("tail")
		close(output)
	}()

	stdout := &bytes.Buffer{}
	setAppTestDeps(t, fake, stdout)

	err := Run(context.Background(), []string{"resume"})
	if !errors.Is(err, waitErr) {
		t.Fatalf("got %v want %v", err, waitErr)
	}
	if got := stdout.String(); got != "headtail" {
		t.Fatalf("got stdout %q want %q", got, "headtail")
	}
	if fake.closeCalls == 0 {
		t.Fatal("expected deferred host close to run")
	}
}

func TestRunPassthroughNormalKeyToHost(t *testing.T) {
	output := make(chan []byte)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	var wrote bytes.Buffer
	fake := &fakeRunnerHost{
		output: output,
		writeFn: func(data []byte) error {
			_, _ = wrote.Write(data)
			if wrote.String() == "ab" {
				closeDone()
			}
			return nil
		},
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	setAppTestDepsWithInput(t, fake, stdout, []byte("ab"))

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if got := wrote.String(); got != "ab" {
		t.Fatalf("got host input %q want %q", got, "ab")
	}
}

func TestRunCtrlGSelectCallsJumper(t *testing.T) {
	output := make(chan []byte)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	var wrote bytes.Buffer
	var loaderCalls atomic.Int32
	var overlayCalls atomic.Int32
	var jumperCalls atomic.Int32

	checkDone := func() {
		if wrote.String() == "x" && jumperCalls.Load() == 1 {
			closeDone()
		}
	}

	fake := &fakeRunnerHost{
		output: output,
		writeFn: func(data []byte) error {
			_, _ = wrote.Write(data)
			checkDone()
			return nil
		},
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)

	messages := []session.MessageAnchor{
		makeAppTestMessageAnchor(1, 10, "user", "first message"),
		makeAppTestMessageAnchor(2, 20, "assistant", "target message for jump"),
	}
	wantAnchor := messages[1]
	wantTarget := mustResolveAppTarget(t, messages, wantAnchor)
	jumperDone := make(chan struct{})

	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) {
		loaderCalls.Add(1)
		return messages, nil
	}
	appOverlayOpener = func(anchors []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		overlayCalls.Add(1)
		if len(anchors) != 2 {
			t.Fatalf("got %d anchors want 2", len(anchors))
		}
		return overlay.SelectionResult{Anchor: wantAnchor, Selected: true}, nil
	}
	appJumper = func(target jump.ResolvedTarget, total int, _ *runState) error {
		jumperCalls.Add(1)
		if target != wantTarget {
			t.Fatalf("got target %#v want %#v", target, wantTarget)
		}
		if total != 2 {
			t.Fatalf("got total %d want 2", total)
		}
		close(jumperDone)
		checkDone()
		return nil
	}

	go func() {
		_, _ = stdinWriter.Write([]byte{0x07})
		<-jumperDone
		_, _ = stdinWriter.Write([]byte("x"))
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if loaderCalls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1", loaderCalls.Load())
	}
	if overlayCalls.Load() != 1 {
		t.Fatalf("overlay calls = %d, want 1", overlayCalls.Load())
	}
	if jumperCalls.Load() != 1 {
		t.Fatalf("jumper calls = %d, want 1", jumperCalls.Load())
	}
	if got := wrote.String(); got != "x" {
		t.Fatalf("got host input %q want %q", got, "x")
	}
}

func TestHandleCtrlGResolvesTargetBeforeJump(t *testing.T) {
	oldMessageLoader := appMessageLoader
	oldOverlayOpener := appOverlayOpener
	t.Cleanup(func() {
		appMessageLoader = oldMessageLoader
		appOverlayOpener = oldOverlayOpener
	})

	messages := []session.MessageAnchor{
		makeAppTestMessageAnchor(1, 10, "user", "first message"),
		makeAppTestMessageAnchor(2, 20, "assistant", "target message for jump"),
	}
	wantAnchor := messages[1]
	wantTarget := mustResolveAppTarget(t, messages, wantAnchor)

	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) {
		return messages, nil
	}
	appOverlayOpener = func(anchors []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		if len(anchors) != len(messages) {
			t.Fatalf("got %d anchors want %d", len(anchors), len(messages))
		}
		return overlay.SelectionResult{Anchor: wantAnchor, Selected: true}, nil
	}

	got := handleCtrlG(context.Background(), &runState{}, nil)
	if got.err != nil {
		t.Fatalf("handleCtrlG returned error: %v", got.err)
	}
	if !got.selected {
		t.Fatal("expected selected result")
	}
	if got.total != len(messages) {
		t.Fatalf("total = %d, want %d", got.total, len(messages))
	}
	if got.target != wantTarget {
		t.Fatalf("target = %#v, want %#v", got.target, wantTarget)
	}
}

func TestRunCtrlGUsesEffectiveCwdFromDashCForSessionBinding(t *testing.T) {
	output := make(chan []byte)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	fake := &fakeRunnerHost{
		output: output,
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)

	overlayDone := make(chan struct{})
	appMessageLoader = func(_ context.Context, state *runState) ([]session.MessageAnchor, error) {
		if state == nil {
			t.Fatal("expected run state")
		}
		if state.cwd != "/tmp/repo" {
			t.Fatalf("state.cwd = %q, want %q", state.cwd, "/tmp/repo")
		}
		close(overlayDone)
		return []session.MessageAnchor{{Seq: 1, TextNorm: "first"}}, nil
	}
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		return overlay.SelectionResult{Cancelled: true}, nil
	}

	go func() {
		_, _ = stdinWriter.Write([]byte{0x07})
		<-overlayDone
		_ = stdinWriter.Close()
		closeDone()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"-C", "../repo", "resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}
}

func TestRunCtrlGClosesTranscriptBeforeOpeningOverlay(t *testing.T) {
	output := make(chan []byte, 4)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	transcriptANSI := mustLoadAppANSIFixture(t, "../screen/testdata/codex_0116_transcript.ansi")
	mainANSI := mustLoadAppANSIFixture(t, "../screen/testdata/codex_0116_main.ansi")

	var wrote bytes.Buffer
	fake := &fakeRunnerHost{
		output: output,
		writeFn: func(data []byte) error {
			_, _ = wrote.Write(data)
			if bytes.Equal(data, []byte("q")) {
				output <- mainANSI
			}
			return nil
		},
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)
	overlayDone := make(chan struct{})
	output <- transcriptANSI

	appMessageLoader = func(_ context.Context, state *runState) ([]session.MessageAnchor, error) {
		if !strings.Contains(wrote.String(), "q") {
			t.Fatalf("expected transcript close key before loading messages, wrote=%q", wrote.String())
		}
		if state == nil || state.screen == nil {
			t.Fatal("expected screen state")
		}
		if profile.Codex0116.MatchesTranscriptOpen(state.screen.Snapshot()) {
			t.Fatalf("expected main screen before opening overlay, snapshot=%q", state.screen.VisibleText())
		}
		return []session.MessageAnchor{{Seq: 1, TextNorm: "first"}}, nil
	}
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		close(overlayDone)
		closeDone()
		return overlay.SelectionResult{Cancelled: true}, nil
	}

	go func() {
		time.Sleep(20 * time.Millisecond)
		_, _ = stdinWriter.Write([]byte{0x07})
		<-overlayDone
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}
}

func TestRunCtrlGCsiUSequenceSelectCallsJumper(t *testing.T) {
	output := make(chan []byte)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	var wrote bytes.Buffer
	var loaderCalls atomic.Int32
	var overlayCalls atomic.Int32
	var jumperCalls atomic.Int32

	checkDone := func() {
		if wrote.String() == "x" && jumperCalls.Load() == 1 {
			closeDone()
		}
	}

	fake := &fakeRunnerHost{
		output: output,
		writeFn: func(data []byte) error {
			_, _ = wrote.Write(data)
			checkDone()
			return nil
		},
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)

	messages := []session.MessageAnchor{
		makeAppTestMessageAnchor(1, 10, "user", "first message"),
		makeAppTestMessageAnchor(2, 20, "assistant", "target message for jump"),
	}
	wantAnchor := messages[1]
	wantTarget := mustResolveAppTarget(t, messages, wantAnchor)
	jumperDone := make(chan struct{})

	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) {
		loaderCalls.Add(1)
		return messages, nil
	}
	appOverlayOpener = func(anchors []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		overlayCalls.Add(1)
		if len(anchors) != 2 {
			t.Fatalf("got %d anchors want 2", len(anchors))
		}
		return overlay.SelectionResult{Anchor: wantAnchor, Selected: true}, nil
	}
	appJumper = func(target jump.ResolvedTarget, total int, _ *runState) error {
		jumperCalls.Add(1)
		if target != wantTarget {
			t.Fatalf("got target %#v want %#v", target, wantTarget)
		}
		if total != 2 {
			t.Fatalf("got total %d want 2", total)
		}
		close(jumperDone)
		checkDone()
		return nil
	}

	go func() {
		_, _ = stdinWriter.Write([]byte("\x1b[103;5u"))
		<-jumperDone
		_, _ = stdinWriter.Write([]byte("x"))
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if loaderCalls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1", loaderCalls.Load())
	}
	if overlayCalls.Load() != 1 {
		t.Fatalf("overlay calls = %d, want 1", overlayCalls.Load())
	}
	if jumperCalls.Load() != 1 {
		t.Fatalf("jumper calls = %d, want 1", jumperCalls.Load())
	}
	if got := wrote.String(); got != "x" {
		t.Fatalf("got host input %q want %q", got, "x")
	}
}

func TestRunCtrlGCancelRestoresPassthroughWithoutJumper(t *testing.T) {
	output := make(chan []byte)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	var wrote bytes.Buffer
	var loaderCalls atomic.Int32
	var overlayCalls atomic.Int32
	var jumperCalls atomic.Int32

	fake := &fakeRunnerHost{
		output: output,
		writeFn: func(data []byte) error {
			_, _ = wrote.Write(data)
			if wrote.String() == "yz" {
				closeDone()
			}
			return nil
		},
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)
	overlayDone := make(chan struct{})

	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) {
		loaderCalls.Add(1)
		return []session.MessageAnchor{{Seq: 1, TextNorm: "first"}}, nil
	}
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		overlayCalls.Add(1)
		close(overlayDone)
		return overlay.SelectionResult{Cancelled: true}, nil
	}
	appJumper = func(jump.ResolvedTarget, int, *runState) error {
		jumperCalls.Add(1)
		return nil
	}

	go func() {
		_, _ = stdinWriter.Write([]byte{0x07})
		<-overlayDone
		_, _ = stdinWriter.Write([]byte("yz"))
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if loaderCalls.Load() != 1 {
		t.Fatalf("loader calls = %d, want 1", loaderCalls.Load())
	}
	if overlayCalls.Load() != 1 {
		t.Fatalf("overlay calls = %d, want 1", overlayCalls.Load())
	}
	if jumperCalls.Load() != 0 {
		t.Fatalf("jumper calls = %d, want 0", jumperCalls.Load())
	}
	if got := wrote.String(); got != "yz" {
		t.Fatalf("got host input %q want %q", got, "yz")
	}
}

func TestRunEscSequenceStillPassesThroughToHost(t *testing.T) {
	output := make(chan []byte)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	var wrote bytes.Buffer
	fake := &fakeRunnerHost{
		output: output,
		writeFn: func(data []byte) error {
			_, _ = wrote.Write(data)
			if wrote.String() == "\x1b" {
				closeDone()
			}
			return nil
		},
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)

	go func() {
		_, _ = stdinWriter.Write([]byte{0x1b})
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if got := wrote.String(); got != "\x1b" {
		t.Fatalf("got host input %q want ESC", got)
	}
}

func TestRunCtrlGOverlayActiveStillConsumesOutputIntoScreen(t *testing.T) {
	output := make(chan []byte, 8)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	fake := &fakeRunnerHost{
		output: output,
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	setAppTestDepsWithInput(t, fake, stdout, []byte{0x07})

	wantAnchor := makeAppTestMessageAnchor(1, 10, "assistant", "anchor message")
	overlayStarted := make(chan struct{})
	overlayRelease := make(chan struct{})

	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) {
		return []session.MessageAnchor{wantAnchor}, nil
	}
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		close(overlayStarted)
		<-overlayRelease
		return overlay.SelectionResult{Anchor: wantAnchor, Selected: true}, nil
	}
	appJumper = func(_ jump.ResolvedTarget, _ int, state *runState) error {
		deadline := time.Now().Add(300 * time.Millisecond)
		for {
			if state != nil && state.screen != nil && strings.Contains(state.screen.VisibleText(), "during-overlay-output") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("screen model did not receive overlay-period output: %q", state.screen.VisibleText())
			}
			time.Sleep(10 * time.Millisecond)
		}
		closeDone()
		return nil
	}

	go func() {
		<-overlayStarted
		output <- []byte("during-overlay-output")
		close(overlayRelease)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if strings.Contains(stdout.String(), "during-overlay-output") {
		t.Fatalf("expected stdout passthrough to pause during overlay, got %q", stdout.String())
	}
}

func TestRunJumpOutputResumesPassthroughAfterOverlayCloses(t *testing.T) {
	output := make(chan []byte, 8)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	fake := &fakeRunnerHost{
		output: output,
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)

	wantAnchor := makeAppTestMessageAnchor(1, 10, "assistant", "anchor message")
	overlayStarted := make(chan struct{})
	overlayRelease := make(chan struct{})
	jumpStarted := make(chan struct{})
	jumpRelease := make(chan struct{})

	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) {
		return []session.MessageAnchor{wantAnchor}, nil
	}
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		close(overlayStarted)
		<-overlayRelease
		return overlay.SelectionResult{Anchor: wantAnchor, Selected: true}, nil
	}
	appJumper = func(_ jump.ResolvedTarget, _ int, _ *runState) error {
		close(jumpStarted)
		<-jumpRelease
		closeDone()
		return nil
	}

	go func() {
		_, _ = stdinWriter.Write([]byte{0x07})
		<-overlayStarted
		output <- []byte("overlay-hidden")
		close(overlayRelease)
		<-jumpStarted
		output <- []byte("jump-visible")
		close(jumpRelease)
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if strings.Contains(stdout.String(), "overlay-hidden") {
		t.Fatalf("expected overlay output to stay hidden, got %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "jump-visible") {
		t.Fatalf("expected jump output to passthrough after overlay closes, got %q", stdout.String())
	}
}

func TestRunJumpFailureReportsAmbiguousMatch(t *testing.T) {
	testRunJumpFailureReportsReason(t, "ambiguous_match")
}

func TestRunJumpFailureReportsTimeBudgetExceeded(t *testing.T) {
	testRunJumpFailureReportsReason(t, "time_budget_exceeded")
}

func TestRunJumpDeadlineReportsTimeBudgetExceeded(t *testing.T) {
	output := make(chan []byte, 8)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	var wrote bytes.Buffer
	fake := &fakeRunnerHost{
		output: output,
		writeFn: func(data []byte) error {
			_, _ = wrote.Write(data)
			if wrote.String() == "n" {
				closeDone()
			}
			return nil
		},
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)

	messages := []session.MessageAnchor{
		makeAppTestMessageAnchor(1, 10, "assistant", "anchor message"),
	}
	var notifyCalls atomic.Int32
	var notifiedErr error
	notified := make(chan struct{})
	appJumpConfig = func() jump.Config {
		return jump.Config{
			PageBudget:    64,
			FineTuneSteps: 3,
			Deadline:      80 * time.Millisecond,
			RetryReserve:  20 * time.Millisecond,
		}
	}
	appNotifyNonFatal = func(err error) {
		notifiedErr = err
		notifyCalls.Add(1)
		close(notified)
	}
	appMessageLoader = func(_ context.Context, state *runState) ([]session.MessageAnchor, error) {
		if state == nil {
			t.Fatal("expected run state")
		}
		state.boundSession = &session.BoundSession{SessionID: "session-app-test"}
		return messages, nil
	}
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		return overlay.SelectionResult{Anchor: messages[0], Selected: true}, nil
	}
	appJumper = func(target jump.ResolvedTarget, total int, state *runState) error {
		return jumpToAnchor(target, total, state)
	}

	go func() {
		_, _ = stdinWriter.Write([]byte{0x07})
		<-notified
		_, _ = stdinWriter.Write([]byte("n"))
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if notifyCalls.Load() != 1 {
		t.Fatalf("notify calls = %d, want 1", notifyCalls.Load())
	}
	if notifiedErr == nil || !strings.Contains(notifiedErr.Error(), "jump: jump failed: time_budget_exceeded") {
		t.Fatalf("got notified err %v, want time_budget_exceeded", notifiedErr)
	}
	if strings.Contains(notifiedErr.Error(), "viewport_unstable") {
		t.Fatalf("got notified err %v, should not expose viewport_unstable", notifiedErr)
	}
	if got := wrote.String(); !strings.HasSuffix(got, "n") {
		t.Fatalf("got host input %q, want suffix %q", got, "n")
	}
}

func testRunJumpFailureReportsReason(t *testing.T, reason string) {
	t.Helper()

	output := make(chan []byte, 8)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	var wrote bytes.Buffer
	fake := &fakeRunnerHost{
		output: output,
		writeFn: func(data []byte) error {
			_, _ = wrote.Write(data)
			if wrote.String() == "n" {
				closeDone()
			}
			return nil
		},
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)

	var notifyCalls atomic.Int32
	var notifiedErr error
	notified := make(chan struct{})
	appNotifyNonFatal = func(err error) {
		notifiedErr = err
		notifyCalls.Add(1)
		close(notified)
	}
	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) {
		return []session.MessageAnchor{makeAppTestMessageAnchor(1, 10, "assistant", "anchor message")}, nil
	}
	appOverlayOpener = func(anchors []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		return overlay.SelectionResult{Anchor: anchors[0], Selected: true}, nil
	}
	appJumper = func(jump.ResolvedTarget, int, *runState) error {
		return errors.New("jump failed: " + reason)
	}

	go func() {
		_, _ = stdinWriter.Write([]byte{0x07})
		<-notified
		_, _ = stdinWriter.Write([]byte("n"))
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if notifyCalls.Load() != 1 {
		t.Fatalf("notify calls = %d, want 1", notifyCalls.Load())
	}
	if notifiedErr == nil || !strings.Contains(notifiedErr.Error(), "jump: jump failed: "+reason) {
		t.Fatalf("got notified err %v, want jump failure reason %q", notifiedErr, reason)
	}
	if got := wrote.String(); got != "n" {
		t.Fatalf("got host input %q want %q", got, "n")
	}
}

func TestRunKeepsRawModeForWholeSession(t *testing.T) {
	output := make(chan []byte)
	done := make(chan struct{})
	var doneOnce sync.Once
	closeDone := func() {
		doneOnce.Do(func() {
			close(done)
			close(output)
		})
	}

	fake := &fakeRunnerHost{
		output: output,
		waitFn: func() error {
			<-done
			return nil
		},
		closeFn: func() error {
			closeDone()
			return nil
		},
	}

	stdout := &bytes.Buffer{}
	stdinWriter := setAppTestDepsWithLiveInput(t, fake, stdout)

	var enableCalls atomic.Int32
	var disableCalls atomic.Int32
	overlayDone := make(chan struct{})

	appRawModeEnable = func() error {
		enableCalls.Add(1)
		return nil
	}
	appRawModeDisable = func() error {
		disableCalls.Add(1)
		return nil
	}
	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) {
		return []session.MessageAnchor{{Seq: 1, TextNorm: "anchor"}}, nil
	}
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		close(overlayDone)
		closeDone()
		return overlay.SelectionResult{Cancelled: true}, nil
	}

	go func() {
		_, _ = stdinWriter.Write([]byte{0x07})
		<-overlayDone
		_ = stdinWriter.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, []string{"resume"}); err != nil {
		t.Fatalf("run failed: %v", err)
	}

	if enableCalls.Load() != 1 {
		t.Fatalf("raw mode enable calls = %d, want 1", enableCalls.Load())
	}
	if disableCalls.Load() != 1 {
		t.Fatalf("raw mode disable calls = %d, want 1", disableCalls.Load())
	}
}

func TestOverlayInputReaderBatchesBufferedEscapeSequence(t *testing.T) {
	ch := make(chan byte, 3)
	ch <- 0x1b
	ch <- '['
	ch <- 'B'
	close(ch)

	reader := &overlayInputReader{
		ctx: context.Background(),
		ch:  ch,
	}
	buf := make([]byte, 8)

	n, err := reader.Read(buf)
	if err != nil {
		t.Fatalf("read returned error: %v", err)
	}
	if n != 3 || string(buf[:n]) != "\x1b[B" {
		t.Fatalf("read = (%d, %q), want (3, %q)", n, buf[:n], []byte("\x1b[B"))
	}

	n, err = reader.Read(buf)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("second read error = %v, want EOF", err)
	}
	if n != 0 {
		t.Fatalf("second read bytes = %d, want 0", n)
	}
}

func TestOverlayInputReaderWaitsBrieflyForEscapeSequenceTail(t *testing.T) {
	ch := make(chan byte, 3)
	reader := &overlayInputReader{
		ctx: context.Background(),
		ch:  ch,
	}
	buf := make([]byte, 8)

	go func() {
		ch <- 0x1b
		time.Sleep(5 * time.Millisecond)
		ch <- '['
		ch <- 'A'
		close(ch)
	}()

	n, err := reader.Read(buf)
	if err != nil {
		t.Fatalf("read returned error: %v", err)
	}
	if n != 3 || string(buf[:n]) != "\x1b[A" {
		t.Fatalf("read = (%d, %q), want (3, %q)", n, buf[:n], []byte("\x1b[A"))
	}
}

func TestJumpHostAdapterProvidesRuntimeSemantics(t *testing.T) {
	oldNow := appNow
	now := time.Unix(1700000000, 0)
	appNow = func() time.Time { return now }
	t.Cleanup(func() {
		appNow = oldNow
	})

	state := &runState{
		screen:       screen.New(80, 24),
		outputSignal: make(chan struct{}, 1),
	}
	adapter := &jumpHostAdapter{
		screen:       state.screen,
		sessionBound: true,
		state:        state,
	}

	if !adapter.MainScreen() {
		t.Fatal("expected blank snapshot to be treated as main screen")
	}

	state.markOutput()
	if !adapter.Busy() {
		t.Fatal("expected adapter to report busy right after output")
	}

	now = now.Add(appBusyWindow + time.Millisecond)
	if adapter.Busy() {
		t.Fatal("expected adapter to become idle after busy window")
	}

	if err := state.screen.ApplyANSI([]byte("Working (0s • esc to interrupt)\n")); err != nil {
		t.Fatalf("apply busy ansi failed: %v", err)
	}
	if !adapter.Busy() {
		t.Fatal("expected busy markers to force busy state")
	}

	state.screen = screen.New(80, 24)
	adapter.screen = state.screen
	if err := state.screen.ApplyANSI([]byte("/ T R A N S C R I P T /\npgup/pgdn to page\nhome/end to jump\nq to quit\n")); err != nil {
		t.Fatalf("apply ansi failed: %v", err)
	}
	if adapter.MainScreen() {
		t.Fatal("expected transcript marker snapshot to not be main screen")
	}

	now = now.Add(appStableWindow + time.Millisecond)
	if _, err := adapter.WaitStable(); err != nil {
		t.Fatalf("wait stable failed: %v", err)
	}
}

func TestAppJumpConfigMatchesSpecBudget(t *testing.T) {
	cfg := appJumpConfig()
	if cfg.PageBudget != 64 {
		t.Fatalf("PageBudget = %d, want 64", cfg.PageBudget)
	}
	if cfg.FineTuneSteps != 3 {
		t.Fatalf("FineTuneSteps = %d, want 3", cfg.FineTuneSteps)
	}
	if cfg.Deadline != 1500*time.Millisecond {
		t.Fatalf("Deadline = %s, want %s", cfg.Deadline, 1500*time.Millisecond)
	}
	if cfg.RetryReserve != 400*time.Millisecond {
		t.Fatalf("RetryReserve = %s, want %s", cfg.RetryReserve, 400*time.Millisecond)
	}
}

func TestJumpHostAdapterWaitStableWaitsForOutputAfterSendKey(t *testing.T) {
	state := &runState{
		screen:       screen.New(80, 24),
		outputSignal: make(chan struct{}, 1),
	}
	adapter := &jumpHostAdapter{
		host:   &fakeRunnerHost{},
		screen: state.screen,
		state:  state,
	}

	outputAtCh := make(chan time.Time, 1)
	start := time.Now()
	if err := adapter.SendKey([]byte{0x14}); err != nil {
		t.Fatalf("send key failed: %v", err)
	}

	go func() {
		time.Sleep(50 * time.Millisecond)
		outputAtCh <- time.Now()
		_ = state.screen.ApplyANSI([]byte("/ T R A N S C R I P T /\npgup/pgdn to page\nhome/end to jump\nq to quit\n"))
		state.markOutput()
	}()

	snapshot, err := adapter.WaitStable()
	returnedAt := time.Now()
	if err != nil {
		t.Fatalf("wait stable failed: %v", err)
	}
	if returnedAt.Sub(start) < 50*time.Millisecond {
		t.Fatal("wait stable returned before new output arrived")
	}
	outputAt := <-outputAtCh
	const quietAllowance = 30 * time.Millisecond
	if quietElapsed := returnedAt.Sub(outputAt); quietElapsed < appStableWindow-quietAllowance {
		t.Fatalf("wait stable quiet period = %s, want at least %s", quietElapsed, appStableWindow-quietAllowance)
	}
	if !strings.Contains(strings.Join(snapshot.Rows, "\n"), "/ T R A N S C R I P T /") {
		t.Fatalf("expected transcript markers in snapshot, got %q", strings.Join(snapshot.Rows, "\n"))
	}
}

func TestJumpHostAdapterWaitStableUsesJumpDeadline(t *testing.T) {
	state := &runState{
		screen:       screen.New(80, 24),
		outputSignal: make(chan struct{}, 1),
	}
	adapter := &jumpHostAdapter{
		host:         &fakeRunnerHost{},
		screen:       state.screen,
		state:        state,
		waitDeadline: time.Now().Add(80 * time.Millisecond),
	}

	start := time.Now()
	if err := adapter.SendKey([]byte{0x14}); err != nil {
		t.Fatalf("send key failed: %v", err)
	}

	_, err := adapter.WaitStable()
	if err == nil {
		t.Fatal("expected wait stable deadline error")
	}
	if err.Error() != "wait stable deadline exceeded" {
		t.Fatalf("wait stable error = %q, want %q", err.Error(), "wait stable deadline exceeded")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("wait stable elapsed = %s, want under %s", elapsed, 500*time.Millisecond)
	}
}

type fakeRunnerHost struct {
	mu         sync.Mutex
	output     chan []byte
	startArgv  []string
	startEnv   []string
	startFn    func(context.Context, []string, []string) error
	writeFn    func([]byte) error
	resizeFn   func(int, int) error
	waitFn     func() error
	closeFn    func() error
	closeCalls int
}

func (h *fakeRunnerHost) Start(ctx context.Context, argv []string, env []string) error {
	h.mu.Lock()
	h.startArgv = append([]string(nil), argv...)
	h.startEnv = append([]string(nil), env...)
	startFn := h.startFn
	h.mu.Unlock()
	if startFn != nil {
		return startFn(ctx, argv, env)
	}
	return nil
}

func (h *fakeRunnerHost) WriteInput(data []byte) error {
	if h.writeFn != nil {
		return h.writeFn(data)
	}
	return nil
}

func (h *fakeRunnerHost) Output() <-chan []byte {
	return h.output
}

func (h *fakeRunnerHost) Resize(cols, rows int) error {
	if h.resizeFn != nil {
		return h.resizeFn(cols, rows)
	}
	return nil
}

func (h *fakeRunnerHost) Wait() error {
	if h.waitFn != nil {
		return h.waitFn()
	}
	return nil
}

func (h *fakeRunnerHost) Close() error {
	h.mu.Lock()
	h.closeCalls++
	closeFn := h.closeFn
	h.mu.Unlock()
	if closeFn != nil {
		return closeFn()
	}
	return nil
}

func setAppTestDeps(t *testing.T, fake runnerHost, stdout io.Writer) {
	t.Helper()
	setAppTestDepsWithInput(t, fake, stdout, nil)
}

func setAppTestDepsWithInput(t *testing.T, fake runnerHost, stdout io.Writer, stdinPayload []byte) {
	t.Helper()

	oldNewRunnerHost := newRunnerHost
	oldStdin := appStdin
	oldStdout := appStdout
	oldEnviron := appEnviron
	oldGetsizeFull := appGetsizeFull
	oldSignalNotify := appSignalNotify
	oldSignalStop := appSignalStop
	oldCodexBinary := appCodexBinary
	oldNow := appNow
	oldGetwd := appGetwd
	oldResolveCodexHome := appResolveCodexHome
	oldBindFresh := appBindFreshSession
	oldBindLatest := appBindLatestSession
	oldBindByID := appBindSessionID
	oldMessageLoader := appMessageLoader
	oldOverlayOpener := appOverlayOpener
	oldJumper := appJumper
	oldJumpConfig := appJumpConfig
	oldNotifyNonFatal := appNotifyNonFatal
	oldRawModeEnable := appRawModeEnable
	oldRawModeDisable := appRawModeDisable

	stdin, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if len(stdinPayload) > 0 {
		if _, err := writer.Write(stdinPayload); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	newRunnerHost = func() runnerHost { return fake }
	appStdin = stdin
	appStdout = stdout
	appEnviron = func() []string { return []string{"APP_TEST=1"} }
	appGetsizeFull = func(*os.File) (*pty.Winsize, error) { return nil, errors.New("no tty") }
	appSignalNotify = func(chan<- os.Signal, ...os.Signal) {}
	appSignalStop = func(chan<- os.Signal) {}
	appCodexBinary = "codex-test"
	appNow = func() time.Time { return time.Unix(1700000000, 0) }
	appGetwd = func() (string, error) { return "/tmp/app-test-cwd", nil }
	appResolveCodexHome = func() string { return "/tmp/app-test-home" }
	appBindFreshSession = func(context.Context, string, string, time.Time) (session.BoundSession, error) {
		return session.BoundSession{}, nil
	}
	appBindLatestSession = func(context.Context, string, string) (session.BoundSession, error) {
		return session.BoundSession{}, nil
	}
	appBindSessionID = func(context.Context, string, string) (session.BoundSession, error) {
		return session.BoundSession{}, nil
	}
	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) { return nil, nil }
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		return overlay.SelectionResult{Cancelled: true}, nil
	}
	appJumper = func(jump.ResolvedTarget, int, *runState) error { return nil }
	appJumpConfig = func() jump.Config {
		return jump.Config{
			PageBudget:    64,
			FineTuneSteps: 3,
			Deadline:      1500 * time.Millisecond,
			RetryReserve:  400 * time.Millisecond,
		}
	}
	appNotifyNonFatal = func(error) {}
	appRawModeEnable = func() error { return nil }
	appRawModeDisable = func() error { return nil }

	t.Cleanup(func() {
		_ = stdin.Close()
		newRunnerHost = oldNewRunnerHost
		appStdin = oldStdin
		appStdout = oldStdout
		appEnviron = oldEnviron
		appGetsizeFull = oldGetsizeFull
		appSignalNotify = oldSignalNotify
		appSignalStop = oldSignalStop
		appCodexBinary = oldCodexBinary
		appNow = oldNow
		appGetwd = oldGetwd
		appResolveCodexHome = oldResolveCodexHome
		appBindFreshSession = oldBindFresh
		appBindLatestSession = oldBindLatest
		appBindSessionID = oldBindByID
		appMessageLoader = oldMessageLoader
		appOverlayOpener = oldOverlayOpener
		appJumper = oldJumper
		appJumpConfig = oldJumpConfig
		appNotifyNonFatal = oldNotifyNonFatal
		appRawModeEnable = oldRawModeEnable
		appRawModeDisable = oldRawModeDisable
	})
}

func setAppTestDepsWithLiveInput(t *testing.T, fake runnerHost, stdout io.Writer) *os.File {
	t.Helper()

	oldNewRunnerHost := newRunnerHost
	oldStdin := appStdin
	oldStdout := appStdout
	oldEnviron := appEnviron
	oldGetsizeFull := appGetsizeFull
	oldSignalNotify := appSignalNotify
	oldSignalStop := appSignalStop
	oldCodexBinary := appCodexBinary
	oldNow := appNow
	oldGetwd := appGetwd
	oldResolveCodexHome := appResolveCodexHome
	oldBindFresh := appBindFreshSession
	oldBindLatest := appBindLatestSession
	oldBindByID := appBindSessionID
	oldMessageLoader := appMessageLoader
	oldOverlayOpener := appOverlayOpener
	oldJumper := appJumper
	oldJumpConfig := appJumpConfig
	oldNotifyNonFatal := appNotifyNonFatal
	oldRawModeEnable := appRawModeEnable
	oldRawModeDisable := appRawModeDisable

	stdin, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	newRunnerHost = func() runnerHost { return fake }
	appStdin = stdin
	appStdout = stdout
	appEnviron = func() []string { return []string{"APP_TEST=1"} }
	appGetsizeFull = func(*os.File) (*pty.Winsize, error) { return nil, errors.New("no tty") }
	appSignalNotify = func(chan<- os.Signal, ...os.Signal) {}
	appSignalStop = func(chan<- os.Signal) {}
	appCodexBinary = "codex-test"
	appNow = func() time.Time { return time.Now() }
	appGetwd = func() (string, error) { return "/tmp/app-test-cwd", nil }
	appResolveCodexHome = func() string { return "/tmp/app-test-home" }
	appBindFreshSession = func(context.Context, string, string, time.Time) (session.BoundSession, error) {
		return session.BoundSession{}, nil
	}
	appBindLatestSession = func(context.Context, string, string) (session.BoundSession, error) {
		return session.BoundSession{}, nil
	}
	appBindSessionID = func(context.Context, string, string) (session.BoundSession, error) {
		return session.BoundSession{}, nil
	}
	appMessageLoader = func(context.Context, *runState) ([]session.MessageAnchor, error) { return nil, nil }
	appOverlayOpener = func(_ []session.MessageAnchor, _ io.Reader) (overlay.SelectionResult, error) {
		return overlay.SelectionResult{Cancelled: true}, nil
	}
	appJumper = func(jump.ResolvedTarget, int, *runState) error { return nil }
	appJumpConfig = func() jump.Config {
		return jump.Config{
			PageBudget:    64,
			FineTuneSteps: 3,
			Deadline:      1500 * time.Millisecond,
			RetryReserve:  400 * time.Millisecond,
		}
	}
	appNotifyNonFatal = func(error) {}
	appRawModeEnable = func() error { return nil }
	appRawModeDisable = func() error { return nil }

	t.Cleanup(func() {
		_ = stdin.Close()
		_ = writer.Close()
		newRunnerHost = oldNewRunnerHost
		appStdin = oldStdin
		appStdout = oldStdout
		appEnviron = oldEnviron
		appGetsizeFull = oldGetsizeFull
		appSignalNotify = oldSignalNotify
		appSignalStop = oldSignalStop
		appCodexBinary = oldCodexBinary
		appNow = oldNow
		appGetwd = oldGetwd
		appResolveCodexHome = oldResolveCodexHome
		appBindFreshSession = oldBindFresh
		appBindLatestSession = oldBindLatest
		appBindSessionID = oldBindByID
		appMessageLoader = oldMessageLoader
		appOverlayOpener = oldOverlayOpener
		appJumper = oldJumper
		appJumpConfig = oldJumpConfig
		appNotifyNonFatal = oldNotifyNonFatal
		appRawModeEnable = oldRawModeEnable
		appRawModeDisable = oldRawModeDisable
	})

	return writer
}

func writeAppRolloutMetaFile(t *testing.T, sessionID, cwd string) string {
	t.Helper()

	dir := t.TempDir()
	path := filepath.Join(dir, "rollout-test.jsonl")
	entry := map[string]any{
		"timestamp": time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
		"type":      "session_meta",
		"payload": map[string]any{
			"id":        sessionID,
			"timestamp": time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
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
	return path
}

func mustLoadAppANSIFixture(t *testing.T, relPath string) []byte {
	t.Helper()

	path := filepath.Clean(relPath)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) returned error: %v", path, err)
	}
	return data
}

func mustResolveAppTarget(t *testing.T, messages []session.MessageAnchor, selected session.MessageAnchor) jump.ResolvedTarget {
	t.Helper()

	target, err := jump.ResolveTarget(messages, selected)
	if err != nil {
		t.Fatalf("ResolveTarget returned error: %v", err)
	}
	return target
}

func makeAppTestMessageAnchor(seq, lineNo int, role, text string) session.MessageAnchor {
	normalized := session.NormalizeText(text)
	return session.MessageAnchor{
		Seq:        seq,
		Role:       role,
		TurnID:     "turn-app-test",
		TextRaw:    text,
		TextNorm:   normalized,
		AnchorHead: appTestAnchorSlice(normalized, 0),
		AnchorMid:  appTestAnchorSlice(normalized, 1),
		AnchorTail: appTestAnchorSlice(normalized, 2),
		FilePath:   "/tmp/app-test-rollout.jsonl",
		LineNo:     lineNo,
	}
}

func appTestAnchorSlice(text string, kind int) string {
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
		start := (len(runes) - width) / 2
		return string(runes[start : start+width])
	default:
		return string(runes[len(runes)-width:])
	}
}
