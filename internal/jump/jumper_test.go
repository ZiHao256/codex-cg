package jump

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiHao256/codex-cg/internal/screen"
	"github.com/ZiHao256/codex-cg/internal/session"
)

func TestJumpBusyStateReturnsBusy(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		busy: true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonBusy {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonBusy)
	}
}

func TestJumpTranscriptOpenFailureReturnsTranscriptOpenFailed(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		openTranscriptFails: true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonTranscriptOpenFailed {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonTranscriptOpenFailed)
	}
}

func TestJumpSessionNotBoundReturnsSessionNotBound(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		sessionBoundSet: true,
		sessionBound:    false,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonSessionNotBound {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonSessionNotBound)
	}
}

func TestJumpPrimaryPathSuccess(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	target := mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker")
	host := newFakeHost(pages, fakeHostOptions{
		requireFineTuneViewportChange: true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        target,
		TotalMessages: 10,
	})

	if !got.Success {
		t.Fatalf("Jump().Success = false, want true (reason=%q)", got.Reason)
	}
	if got.Reason != "" {
		t.Fatalf("Jump().Reason = %q, want empty", got.Reason)
	}
	if !host.sawKey([]byte("HOME")) {
		t.Fatalf("expected HOME scan plan, keys=%q", host.keyLog())
	}
	if host.sawKey([]byte("END")) {
		t.Fatalf("did not expect END retry, keys=%q", host.keyLog())
	}
	assertFineTuneMovedViewport(t, host, target)
}

func TestJumpScanFromEndFindsTargetNearBottom(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 9, "seq 09 target near bottom omega marker"),
		TotalMessages: 10,
	})

	if !got.Success {
		t.Fatalf("Jump().Success = false, want true (reason=%q)", got.Reason)
	}
	if got.Reason != "" {
		t.Fatalf("Jump().Reason = %q, want empty", got.Reason)
	}
	if !host.sawKey([]byte("END")) {
		t.Fatalf("expected END scan plan, keys=%q", host.keyLog())
	}
	if host.sawKey([]byte("HOME")) {
		t.Fatalf("did not expect HOME scan plan, keys=%q", host.keyLog())
	}
}

func TestJumpExceedingPageBudgetReturnsAnchorNotFound(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    1,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 6, "seq 06 deferred budget target"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonAnchorNotFound {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonAnchorNotFound)
	}
	if !host.sawKey([]byte("END")) {
		t.Fatalf("expected END scan plan before budget exhaustion, keys=%q", host.keyLog())
	}
	if !host.sawKey([]byte("HOME")) {
		t.Fatalf("expected opposite-side retry before anchor_not_found, keys=%q", host.keyLog())
	}
}

func TestJumpScanWaitStableFailureReturnsViewportUnstable(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		waitStableErrCall: 3,
		waitStableErr:     errors.New("viewport unstable"),
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 6, "seq 06 deferred budget target"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonViewportUnstable {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonViewportUnstable)
	}
}

func TestJumpScanProfileDriftReturnsProfileMismatch(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		profileDriftCall: 3,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 6, "seq 06 deferred budget target"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonProfileMismatch {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonProfileMismatch)
	}
}

func TestJumpSuccessfulPathEmitsExplicitStateSequence(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	target := mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker")
	host := newFakeHost(pages, fakeHostOptions{
		requireFineTuneViewportChange: true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        target,
		TotalMessages: 10,
	})

	if !got.Success {
		t.Fatalf("Jump().Success = false, want true (reason=%q)", got.Reason)
	}

	want := []state{
		statePreflight,
		stateOpenTranscript,
		stateChooseScanPlan,
		stateScanPages,
		stateFineTune,
		stateDone,
	}
	if len(jumper.lastTrace) != len(want) {
		t.Fatalf("len(jumper.lastTrace) = %d, want %d; trace=%v", len(jumper.lastTrace), len(want), jumper.lastTrace)
	}
	for i := range want {
		if jumper.lastTrace[i] != want[i] {
			t.Fatalf("jumper.lastTrace[%d] = %v, want %v; trace=%v", i, jumper.lastTrace[i], want[i], jumper.lastTrace)
		}
	}
	assertFineTuneMovedViewport(t, host, target)
}

func TestJumpAlreadyInTranscriptSkipsOpenAndStillSucceeds(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	target := mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker")
	host := newFakeHost(pages, fakeHostOptions{
		mainScreenSet:                 true,
		mainScreen:                    false,
		requireFineTuneViewportChange: true,
	})
	host.transcriptOn = true
	host.currentPage = len(pages) - 1

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        target,
		TotalMessages: 10,
	})

	if !got.Success {
		t.Fatalf("Jump().Success = false, want true (reason=%q)", got.Reason)
	}
	if host.sawKey([]byte("OPEN")) {
		t.Fatalf("did not expect transcript open key when already in transcript, keys=%q", host.keyLog())
	}

	want := []state{
		statePreflight,
		stateChooseScanPlan,
		stateScanPages,
		stateFineTune,
		stateDone,
	}
	if len(jumper.lastTrace) != len(want) {
		t.Fatalf("len(jumper.lastTrace) = %d, want %d; trace=%v", len(jumper.lastTrace), len(want), jumper.lastTrace)
	}
	for i := range want {
		if jumper.lastTrace[i] != want[i] {
			t.Fatalf("jumper.lastTrace[%d] = %v, want %v; trace=%v", i, jumper.lastTrace[i], want[i], jumper.lastTrace)
		}
	}
	assertFineTuneMovedViewport(t, host, target)
}

func TestJumpFineTunePostMoveVerificationReturnsViewportUnstable(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	target := mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker")
	host := newFakeHost(pages, fakeHostOptions{
		requireFineTuneViewportChange: true,
		fineTunePostMoveAbsent:        true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        target,
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonViewportUnstable {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonViewportUnstable)
	}
	if !host.sawKey([]byte("UP")) {
		t.Fatalf("expected fineTune to send UP, keys=%q", host.keyLog())
	}
	if sameSnapshot(host.snapshotBeforeFirstUp, host.snapshotAfterLastUp) {
		t.Fatalf("expected post-UP viewport to differ before=%v after=%v", host.snapshotBeforeFirstUp.Rows, host.snapshotAfterLastUp.Rows)
	}
}

func TestJumpFineTunePostMoveVerificationReturnsAmbiguousMatch(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	target := mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker")
	host := newFakeHost(pages, fakeHostOptions{
		requireFineTuneViewportChange: true,
		fineTunePostMoveAmbiguous:     true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        target,
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonAmbiguousMatch {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonAmbiguousMatch)
	}
	if !host.sawKey([]byte("UP")) {
		t.Fatalf("expected fineTune to send UP, keys=%q", host.keyLog())
	}
	if sameSnapshot(host.snapshotBeforeFirstUp, host.snapshotAfterLastUp) {
		t.Fatalf("expected post-UP viewport to differ before=%v after=%v", host.snapshotBeforeFirstUp.Rows, host.snapshotAfterLastUp.Rows)
	}

	before := VerifyViewport(target, host.snapshotBeforeFirstUp)
	if before.State != VerifyStateConfirmed {
		t.Fatalf("VerifyViewport(before UP).State = %q, want confirmed", before.State)
	}
	after := VerifyViewport(target, host.snapshotAfterLastUp)
	if after.State != VerifyStateAmbiguous {
		t.Fatalf("VerifyViewport(after UP).State = %q, want ambiguous", after.State)
	}
}

func TestResolveFineTuneRowKeepsFallbackWhenSingleRowsHaveNoBetterEvidence(t *testing.T) {
	t.Parallel()

	text := "alpha bravo charlie delta echo foxtrot golf hotel"
	target := resolvedTargetForTest(
		"assistant",
		text,
		anchorChunk(text, 0),
		anchorChunk(text, 1),
		anchorChunk(text, 2),
		"",
		"",
	)
	snapshot := snapForTest(
		"noise row before confirmed region",
		"alpha bravo",
		"charlie delta",
		"echo foxtrot",
		"golf hotel",
		"assistant",
	)

	verified := VerifyViewport(target, snapshot)
	if verified.State != VerifyStateConfirmed {
		t.Fatalf("VerifyViewport().State = %q, want confirmed", verified.State)
	}
	if verified.Row != 1 {
		t.Fatalf("VerifyViewport().Row = %d, want 1", verified.Row)
	}

	for idx, row := range snapshot.Rows {
		if score := rowEvidenceScore(target, row); score != 0 {
			t.Fatalf("rowEvidenceScore(row %d) = %d, want 0", idx, score)
		}
	}

	got := resolveFineTuneRow(target, snapshot, verified.Row)
	if got != verified.Row {
		t.Fatalf("resolveFineTuneRow(..., fallback=%d) = %d, want fallback", verified.Row, got)
	}
}

func assertFineTuneMovedViewport(t *testing.T, host *fakeHost, target ResolvedTarget) {
	t.Helper()

	if host == nil {
		t.Fatalf("host is nil")
	}
	if !host.sawKey([]byte("UP")) {
		t.Fatalf("expected fineTune to send UP, keys=%q", host.keyLog())
	}
	if host.sawKey([]byte("DOWN")) {
		t.Fatalf("did not expect fineTune to send DOWN, keys=%q", host.keyLog())
	}
	if host.fineTuneUpCount != 1 {
		t.Fatalf("fineTuneUpCount = %d, want 1", host.fineTuneUpCount)
	}
	if sameSnapshot(host.snapshotBeforeFirstUp, host.snapshotAfterLastUp) {
		t.Fatalf("expected post-UP viewport to differ before=%v after=%v", host.snapshotBeforeFirstUp.Rows, host.snapshotAfterLastUp.Rows)
	}

	before := VerifyViewport(target, host.snapshotBeforeFirstUp)
	if before.State != VerifyStateConfirmed {
		t.Fatalf("VerifyViewport(before UP).State = %q, want confirmed", before.State)
	}
	beforeRow := resolveFineTuneRow(target, host.snapshotBeforeFirstUp, before.Row)

	after := VerifyViewport(target, host.snapshotAfterLastUp)
	if after.State != VerifyStateConfirmed {
		t.Fatalf("VerifyViewport(after UP).State = %q, want confirmed", after.State)
	}
	afterRow := resolveFineTuneRow(target, host.snapshotAfterLastUp, after.Row)
	if afterRow >= beforeRow {
		t.Fatalf("expected target to move upward after UP, before row=%d after row=%d", beforeRow, afterRow)
	}
}

func TestJumpRetriesFromOppositeSideBeforeAnchorNotFound(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		forcePrimarySideMiss: true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    4,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if !got.Success {
		t.Fatalf("Jump().Success = false, want true (reason=%q)", got.Reason)
	}
	if !host.sawKey([]byte("HOME")) || !host.sawKey([]byte("END")) {
		t.Fatalf("expected primary HOME and opposite END search, keys=%q", host.keyLog())
	}
}

func TestJumpLocalExpansionFindsTargetAfterInitialMiss(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		targetAppearsAfterOnePage: true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    2,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if !got.Success {
		t.Fatalf("Jump().Success = false, want true (reason=%q)", got.Reason)
	}
	if !host.sawKey([]byte("PGDN")) {
		t.Fatalf("expected local +1 expansion, keys=%q", host.keyLog())
	}
	if host.sawKey([]byte("END")) {
		t.Fatalf("did not expect opposite-side retry, keys=%q", host.keyLog())
	}
}

func TestJumpReturnsTimeBudgetExceededWhenDeadlineExpires(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		waitStableDelay: 15 * time.Millisecond,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    3,
		FineTuneSteps: 2,
		Deadline:      5 * time.Millisecond,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonTimeBudgetExceeded {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonTimeBudgetExceeded)
	}
}

func TestJumpReturnsAmbiguousMatchWhenVerifierCannotDisambiguate(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		ambiguousVerifier: true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    4,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonAmbiguousMatch {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonAmbiguousMatch)
	}
}

func TestJumpReturnsAnchorNotFoundOnlyAfterBothSidesExhaustAbsent(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		alwaysAbsent: true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    4,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonAnchorNotFound {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonAnchorNotFound)
	}
	if !host.sawKey([]byte("END")) {
		t.Fatalf("expected opposite-side retry before anchor_not_found, keys=%q", host.keyLog())
	}
}

func TestJumpPreservesAmbiguousEvidenceAcrossRetry(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		primaryAmbiguous: true,
		oppositeAbsent:   true,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    4,
		FineTuneSteps: 2,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonAmbiguousMatch {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonAmbiguousMatch)
	}
}

func TestJumpReturnsTimeBudgetExceededWhenAmbiguousRetryCannotStart(t *testing.T) {
	t.Parallel()

	pages := loadTranscriptPages(t)
	host := newFakeHost(pages, fakeHostOptions{
		primaryAmbiguous: true,
		waitStableDelay:  5 * time.Millisecond,
	})

	jumper := New(host, newFakeProfile(), Config{
		PageBudget:    1,
		FineTuneSteps: 2,
		Deadline:      12 * time.Millisecond,
		RetryReserve:  10 * time.Millisecond,
	})

	got := jumper.Jump(Request{
		Target:        mustResolveFakeTarget(t, 2, "seq 02 target near top alpha marker"),
		TotalMessages: 10,
	})

	if got.Success {
		t.Fatalf("Jump().Success = true, want false")
	}
	if got.Reason != ReasonTimeBudgetExceeded {
		t.Fatalf("Jump().Reason = %q, want %q", got.Reason, ReasonTimeBudgetExceeded)
	}
}

type transcriptFixture struct {
	Pages []fixturePage `json:"pages"`
}

type fixturePage struct {
	ID   string   `json:"id"`
	Rows []string `json:"rows"`
}

type fakeHostOptions struct {
	sessionBoundSet               bool
	sessionBound                  bool
	busy                          bool
	mainScreenSet                 bool
	mainScreen                    bool
	openTranscriptFails           bool
	waitStableErrCall             int
	waitStableErr                 error
	profileDriftCall              int
	forcePrimarySideMiss          bool
	targetAppearsAfterOnePage     bool
	ambiguousVerifier             bool
	alwaysAbsent                  bool
	primaryAmbiguous              bool
	oppositeAbsent                bool
	waitStableDelay               time.Duration
	requireFineTuneViewportChange bool
	fineTunePostMoveAbsent        bool
	fineTunePostMoveAmbiguous     bool
}

type fakeHost struct {
	sessionBound                  bool
	busy                          bool
	mainScreen                    bool
	openFails                     bool
	waitStableCall                int
	waitStableErrCall             int
	waitStableErr                 error
	waitStableDelay               time.Duration
	profileDriftCall              int
	forcePrimarySideMiss          bool
	targetAppearsAfterOnePage     bool
	ambiguousVerifier             bool
	alwaysAbsent                  bool
	primaryAmbiguous              bool
	oppositeAbsent                bool
	transcriptOn                  bool
	currentPage                   int
	pages                         []screen.Snapshot
	main                          screen.Snapshot
	drift                         screen.Snapshot
	keys                          [][]byte
	searchStartCount              int
	searchPhase                   string
	requireFineTuneViewportChange bool
	fineTunePostMoveAbsent        bool
	fineTunePostMoveAmbiguous     bool
	fineTuneUpCount               int
	snapshotBeforeFirstUp         screen.Snapshot
	snapshotAfterLastUp           screen.Snapshot
}

func newFakeHost(pages []screen.Snapshot, opts fakeHostOptions) *fakeHost {
	sessionBound := true
	if opts.sessionBoundSet {
		sessionBound = opts.sessionBound
	}
	mainScreen := true
	if opts.mainScreenSet {
		mainScreen = opts.mainScreen
	}

	return &fakeHost{
		sessionBound:                  sessionBound,
		busy:                          opts.busy,
		mainScreen:                    mainScreen,
		openFails:                     opts.openTranscriptFails,
		waitStableErrCall:             opts.waitStableErrCall,
		waitStableErr:                 opts.waitStableErr,
		waitStableDelay:               opts.waitStableDelay,
		profileDriftCall:              opts.profileDriftCall,
		forcePrimarySideMiss:          opts.forcePrimarySideMiss,
		targetAppearsAfterOnePage:     opts.targetAppearsAfterOnePage,
		ambiguousVerifier:             opts.ambiguousVerifier,
		alwaysAbsent:                  opts.alwaysAbsent,
		primaryAmbiguous:              opts.primaryAmbiguous,
		oppositeAbsent:                opts.oppositeAbsent,
		requireFineTuneViewportChange: opts.requireFineTuneViewportChange,
		fineTunePostMoveAbsent:        opts.fineTunePostMoveAbsent,
		fineTunePostMoveAmbiguous:     opts.fineTunePostMoveAmbiguous,
		pages:                         pages,
		main: screen.Snapshot{
			Width:  80,
			Height: 8,
			Rows: []string{
				"Codex main screen",
				"status idle",
			},
		},
		drift: screen.Snapshot{
			Width:  80,
			Height: 8,
			Rows: []string{
				"unexpected overlay",
				"profile drifted away from transcript",
			},
		},
	}
}

func (h *fakeHost) SessionBound() bool {
	return h.sessionBound
}

func (h *fakeHost) Busy() bool {
	return h.busy
}

func (h *fakeHost) MainScreen() bool {
	return h.mainScreen
}

func (h *fakeHost) Snapshot() screen.Snapshot {
	if h.transcriptOn && len(h.pages) > 0 {
		return h.decorateSnapshot(h.pages[h.currentPage])
	}
	return h.main
}

func (h *fakeHost) SendKey(data []byte) error {
	h.keys = append(h.keys, append([]byte(nil), data...))

	switch {
	case bytes.Equal(data, []byte("OPEN")):
		if h.openFails {
			h.transcriptOn = false
			return nil
		}
		h.transcriptOn = true
		h.currentPage = 0
	case bytes.Equal(data, []byte("HOME")):
		h.searchStartCount++
		h.searchPhase = h.phaseName()
		if len(h.pages) > 0 {
			h.currentPage = 0
		}
	case bytes.Equal(data, []byte("END")):
		h.searchStartCount++
		h.searchPhase = h.phaseName()
		if len(h.pages) > 0 {
			h.currentPage = len(h.pages) - 1
		}
	case bytes.Equal(data, []byte("PGDN")):
		if h.currentPage < len(h.pages)-1 {
			h.currentPage++
		}
	case bytes.Equal(data, []byte("PGUP")):
		if h.currentPage > 0 {
			h.currentPage--
		}
	case bytes.Equal(data, []byte("UP")):
		if h.requireFineTuneViewportChange {
			if h.fineTuneUpCount == 0 {
				h.snapshotBeforeFirstUp = h.Snapshot()
			}
			h.fineTuneUpCount++
			h.snapshotAfterLastUp = h.Snapshot()
		}
	case bytes.Equal(data, []byte("DOWN")):
	default:
		return errors.New("unknown key")
	}

	return nil
}

func (h *fakeHost) WaitStable() (screen.Snapshot, error) {
	h.waitStableCall++
	if h.waitStableDelay > 0 {
		time.Sleep(h.waitStableDelay)
	}
	if h.waitStableErrCall > 0 && h.waitStableCall == h.waitStableErrCall {
		return screen.Snapshot{}, h.waitStableErr
	}
	if h.profileDriftCall > 0 && h.waitStableCall == h.profileDriftCall {
		return h.drift, nil
	}
	if h.waitStableErrCall == 0 && h.waitStableErr != nil {
		return screen.Snapshot{}, h.waitStableErr
	}
	return h.Snapshot(), nil
}

func (h *fakeHost) sawKey(want []byte) bool {
	for _, key := range h.keys {
		if bytes.Equal(key, want) {
			return true
		}
	}
	return false
}

func (h *fakeHost) keyLog() string {
	out := make([]string, 0, len(h.keys))
	for _, key := range h.keys {
		out = append(out, string(key))
	}
	return strings.Join(out, ",")
}

func (h *fakeHost) decorateSnapshot(base screen.Snapshot) screen.Snapshot {
	rows := append([]string(nil), base.Rows...)

	if h.targetAppearsAfterOnePage && h.searchPhase == "primary" {
		switch h.currentPage {
		case 0:
			rows = hideTargetRows(rows)
		case 1:
			rows = injectTargetRows(rows)
		}
	}

	if h.requireFineTuneViewportChange && containsTargetRow(rows) {
		rows = applyFineTuneViewport(rows, h.fineTuneUpCount, h.fineTunePostMoveAbsent, h.fineTunePostMoveAmbiguous)
	}

	switch h.targetMode(rows) {
	case "absent":
		rows = hideTargetRows(rows)
	case "ambiguous":
		rows = ambiguateTargetRows(rows)
	}

	width := 0
	for _, row := range rows {
		if len(row) > width {
			width = len(row)
		}
	}

	return screen.Snapshot{
		Width:  width,
		Height: len(rows),
		Rows:   rows,
	}
}

func (h *fakeHost) phaseName() string {
	if h.searchStartCount <= 1 {
		return "primary"
	}
	return "opposite"
}

func (h *fakeHost) targetMode(rows []string) string {
	if !containsTargetRow(rows) {
		return ""
	}
	if h.alwaysAbsent {
		return "absent"
	}
	if h.forcePrimarySideMiss && h.searchPhase == "primary" {
		return "absent"
	}
	if h.oppositeAbsent && h.searchPhase == "opposite" {
		return "absent"
	}
	if h.ambiguousVerifier {
		return "ambiguous"
	}
	if h.primaryAmbiguous && h.searchPhase == "primary" {
		return "ambiguous"
	}
	return ""
}

func containsTargetRow(rows []string) bool {
	for _, row := range rows {
		if strings.Contains(row, "target") {
			return true
		}
	}
	return false
}

func hideTargetRows(rows []string) []string {
	out := append([]string(nil), rows...)
	for idx, row := range out {
		if !strings.Contains(row, "target") {
			continue
		}
		out[idx] = "redacted viewport row"
		if idx > 4 {
			out[idx-1] = "redacted neighboring context"
		}
		if idx+1 < len(out)-1 {
			out[idx+1] = "redacted neighboring context"
		}
	}
	return out
}

func ambiguateTargetRows(rows []string) []string {
	out := append([]string(nil), rows...)
	for idx, row := range out {
		if !strings.Contains(row, "target") {
			continue
		}
		fragment := longFragmentForTest(row)
		if fragment == "" {
			fragment = row
		}
		out[idx] = fragment
	}
	return out
}

func injectTargetRows(rows []string) []string {
	out := append([]string(nil), rows...)
	if len(out) < 7 {
		return out
	}
	out[4] = "seq 01 bootstrap context"
	out[5] = "seq 02 target near top alpha marker"
	out[6] = "seq 03 neighboring context"
	return out
}

func applyFineTuneViewport(rows []string, upCount int, postMoveAbsent, postMoveAmbiguous bool) []string {
	out := append([]string(nil), rows...)

	if upCount == 0 {
		return out
	}
	if postMoveAbsent || upCount > 1 {
		return hideTargetRows(out)
	}

	targetIdx := -1
	for idx, row := range out {
		if strings.Contains(row, "target") {
			targetIdx = idx
			break
		}
	}
	if targetIdx <= 4 {
		if postMoveAmbiguous {
			return ambiguateTargetRows(out)
		}
		return out
	}

	out[targetIdx], out[targetIdx-1] = out[targetIdx-1], out[targetIdx]
	out[len(out)-1] = "fine tune settled context"
	if postMoveAmbiguous {
		return ambiguateTargetRows(out)
	}
	return out
}

type fakeProfile struct{}

func newFakeProfile() fakeProfile {
	return fakeProfile{}
}

func (p fakeProfile) TranscriptOpenKey() []byte { return []byte("OPEN") }
func (p fakeProfile) PageUpKey() []byte         { return []byte("PGUP") }
func (p fakeProfile) PageDownKey() []byte       { return []byte("PGDN") }
func (p fakeProfile) HomeKey() []byte           { return []byte("HOME") }
func (p fakeProfile) EndKey() []byte            { return []byte("END") }
func (p fakeProfile) UpKey() []byte             { return []byte("UP") }
func (p fakeProfile) DownKey() []byte           { return []byte("DOWN") }

func (p fakeProfile) MatchesTranscriptOpen(snapshot screen.Snapshot) bool {
	text := session.NormalizeText(strings.Join(snapshot.Rows, "\n"))
	for _, marker := range []string{
		"/ T R A N S C R I P T /",
		"pgup/pgdn to page",
		"home/end to jump",
		"q to quit",
	} {
		if !strings.Contains(text, marker) {
			return false
		}
	}
	return true
}

func loadTranscriptPages(t *testing.T) []screen.Snapshot {
	t.Helper()

	path := filepath.Join("testdata", "transcript_pages.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	var fixture transcriptFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	if len(fixture.Pages) == 0 {
		t.Fatalf("%s has no pages", path)
	}

	out := make([]screen.Snapshot, 0, len(fixture.Pages))
	for _, page := range fixture.Pages {
		width := 0
		for _, row := range page.Rows {
			if len(row) > width {
				width = len(row)
			}
		}
		out = append(out, screen.Snapshot{
			Width:  width,
			Height: len(page.Rows),
			Rows:   append([]string(nil), page.Rows...),
		})
	}
	return out
}

func mustResolveFakeTarget(t *testing.T, seq int, text string) ResolvedTarget {
	t.Helper()

	prev, next := fakeTargetNeighbors(seq)
	messages := make([]session.MessageAnchor, 0, 3)
	lineNo := 10
	if prev != "" {
		messages = append(messages, makeAnchor(seq-1, lineNo, prev))
		lineNo += 10
	}

	selected := makeAnchor(seq, lineNo, text)
	messages = append(messages, selected)
	lineNo += 10

	if next != "" {
		messages = append(messages, makeAnchor(seq+1, lineNo, next))
	}

	resolved, err := ResolveTarget(messages, selected)
	if err != nil {
		t.Fatalf("ResolveTarget(%d, %q) returned error: %v", seq, text, err)
	}
	return resolved
}

func fakeTargetNeighbors(seq int) (prev, next string) {
	switch seq {
	case 2:
		return "seq 01 bootstrap context", "seq 03 neighboring context"
	case 6:
		return "seq 05 middle context", "seq 07 later context"
	case 9:
		return "footer still above target", ""
	default:
		return "", ""
	}
}

func makeAnchor(seq, lineNo int, text string) session.MessageAnchor {
	text = session.NormalizeText(text)
	return session.MessageAnchor{
		Seq:        seq,
		Role:       "assistant",
		TurnID:     "turn-fake",
		TextNorm:   text,
		AnchorHead: anchorChunk(text, 0),
		AnchorMid:  anchorChunk(text, 1),
		AnchorTail: anchorChunk(text, 2),
		FilePath:   "/tmp/fake-session.jsonl",
		LineNo:     lineNo,
	}
}

func anchorChunk(text string, kind int) string {
	runes := []rune(text)
	if len(runes) <= 24 {
		return text
	}

	switch kind {
	case 0:
		return string(runes[:24])
	case 1:
		start := (len(runes) - 24) / 2
		return string(runes[start : start+24])
	default:
		return string(runes[len(runes)-24:])
	}
}
