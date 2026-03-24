package jump

import (
	"testing"

	"github.com/ZiHao256/codex-cg/internal/screen"
	"github.com/ZiHao256/codex-cg/internal/session"
)

func TestVerifyViewportConfirmedForStrongTarget(t *testing.T) {
	t.Parallel()

	target := resolvedTargetForTest(
		"assistant",
		"strong target stable fragment alpha beta gamma delta epsilon",
		"",
		"",
		"",
		"neighbor prev marker",
		"neighbor next marker",
	)
	snapshot := snapForTest(
		"strong target stable fragment alpha beta gamma delta epsilon",
		"neighbor prev marker",
		"neighbor next marker",
		"noise row between",
		"assistant",
	)

	got := VerifyViewport(target, snapshot)

	if got.State != "confirmed" {
		t.Fatalf("VerifyViewport().State = %q, want confirmed", got.State)
	}
	if got.Row != 0 {
		t.Fatalf("VerifyViewport().Row = %d, want 0", got.Row)
	}
	if got.Score != 10 {
		t.Fatalf("VerifyViewport().Score = %d, want 10", got.Score)
	}
}

func TestVerifyViewportOverlappingConfirmedWindowsRemainConfirmed(t *testing.T) {
	t.Parallel()

	target := resolvedTargetForTest(
		"assistant",
		"strong target stable fragment alpha beta gamma delta epsilon",
		"",
		"",
		"",
		"neighbor prev marker",
		"",
	)
	snapshot := snapForTest(
		"assistant",
		"strong target stable fragment alpha",
		"beta gamma delta epsilon",
		"neighbor prev marker",
		"assistant",
	)

	var confirmedWindows []viewportRegion
	for _, region := range allViewportRegions(snapshot.Rows) {
		evaluated := evaluateViewportRegion(target, snapshot.Rows[region.start:region.end])
		if evaluated.state != VerifyStateConfirmed {
			continue
		}
		confirmedWindows = append(confirmedWindows, viewportRegion{
			start: region.start,
			end:   region.end,
			score: evaluated.score,
			state: evaluated.state,
		})
	}

	wantWindows := []viewportRegion{
		{start: 0, end: 4, score: 8, state: VerifyStateConfirmed},
		{start: 0, end: 5, score: 8, state: VerifyStateConfirmed},
		{start: 1, end: 5, score: 8, state: VerifyStateConfirmed},
		{start: 2, end: 5, score: 8, state: VerifyStateConfirmed},
	}
	if len(confirmedWindows) != len(wantWindows) {
		t.Fatalf("confirmed window count = %d, want %d (%v)", len(confirmedWindows), len(wantWindows), confirmedWindows)
	}
	for i := range wantWindows {
		if confirmedWindows[i] != wantWindows[i] {
			t.Fatalf("confirmedWindows[%d] = %+v, want %+v", i, confirmedWindows[i], wantWindows[i])
		}
	}

	got := VerifyViewport(target, snapshot)

	if got.State != VerifyStateConfirmed {
		t.Fatalf("VerifyViewport().State = %q, want confirmed", got.State)
	}
	if got.Row != 0 {
		t.Fatalf("VerifyViewport().Row = %d, want 0", got.Row)
	}
	if got.Score != 8 {
		t.Fatalf("VerifyViewport().Score = %d, want 8", got.Score)
	}
}

func TestVerifyViewportAdjacentConfirmedRegionsRemainAmbiguous(t *testing.T) {
	t.Parallel()

	confirmedRegions := []viewportRegion{
		{start: 0, end: 4, score: 8, state: VerifyStateConfirmed},
		{start: 4, end: 8, score: 8, state: VerifyStateConfirmed},
	}

	merged := mergeViewportRegions(confirmedRegions)
	if len(merged) != 2 {
		t.Fatalf("len(mergeViewportRegions()) = %d, want 2 (%v)", len(merged), merged)
	}

	var got VerifyResult
	switch {
	case len(merged) == 1:
		got = VerifyResult{State: VerifyStateConfirmed, Row: merged[0].start, Score: merged[0].score}
	case len(merged) > 1:
		best := bestViewportRegionInRegions(merged)
		got = VerifyResult{State: VerifyStateAmbiguous, Row: best.start, Score: best.score}
	default:
		got = VerifyResult{State: VerifyStateAbsent, Row: -1}
	}

	if got.State != VerifyStateAmbiguous {
		t.Fatalf("resolved state = %q, want ambiguous", got.State)
	}
	if got.Row != 0 {
		t.Fatalf("resolved row = %d, want 0", got.Row)
	}
	if got.Score != 8 {
		t.Fatalf("resolved score = %d, want 8", got.Score)
	}
}

func TestEvaluateViewportRegionScoringContract(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		target    ResolvedTarget
		rows      []string
		wantScore int
		wantState VerifyState
	}{
		{
			name: "anchor evidence contributes +3 exactly",
			target: resolvedTargetForTest(
				"assistant",
				"",
				"anchor evidence marker",
				"",
				"",
				"",
				"",
			),
			rows:      []string{"anchor evidence marker"},
			wantScore: 3,
			wantState: VerifyStateAbsent,
		},
		{
			name: "weak hint contributes +2 exactly",
			target: resolvedTargetForTest(
				"assistant",
				"",
				"",
				"",
				"",
				"prev weak marker",
				"",
			),
			rows:      []string{"prev weak marker"},
			wantScore: 2,
			wantState: VerifyStateAbsent,
		},
		{
			name: "role bonus adds +1 when anchor evidence exists",
			target: resolvedTargetForTest(
				"assistant",
				"",
				"anchor evidence marker",
				"",
				"",
				"",
				"",
			),
			rows:      []string{"anchor evidence marker assistant"},
			wantScore: 4,
			wantState: VerifyStateAmbiguous,
		},
		{
			name: "role bonus adds +1 when weak hint exists",
			target: resolvedTargetForTest(
				"assistant",
				"",
				"",
				"",
				"",
				"prev weak marker",
				"",
			),
			rows:      []string{"prev weak marker assistant"},
			wantScore: 3,
			wantState: VerifyStateAbsent,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := evaluateViewportRegion(tt.target, tt.rows)

			if got.score != tt.wantScore {
				t.Fatalf("evaluateViewportRegion().score = %d, want %d", got.score, tt.wantScore)
			}
			if got.state != tt.wantState {
				t.Fatalf("evaluateViewportRegion().state = %q, want %q", got.state, tt.wantState)
			}
		})
	}
}

func TestVerifyViewportAmbiguousForRepeatedShortFragments(t *testing.T) {
	t.Parallel()

	target := resolvedTargetForTest(
		"user",
		"repeat repeat",
		"repeat repeat",
		"repeat repeat",
		"repeat repeat",
		"",
		"",
	)
	snapshot := snapForTest(
		"repeat repeat",
		"repeat repeat",
		"repeat repeat",
		"repeat repeat",
	)

	got := VerifyViewport(target, snapshot)

	if got.State != "ambiguous" {
		t.Fatalf("VerifyViewport().State = %q, want ambiguous", got.State)
	}
	if got.Score != 9 {
		t.Fatalf("VerifyViewport().Score = %d, want 9", got.Score)
	}
}

func TestVerifyViewportAbsentForUnrelatedViewport(t *testing.T) {
	t.Parallel()

	target := resolvedTargetForTest(
		"assistant",
		"target content with no match here",
		"target content with no",
		"content with no match",
		"no match here",
		"",
		"",
	)
	snapshot := snapForTest(
		"completely unrelated row",
		"another line with no evidence",
		"still unrelated",
	)

	got := VerifyViewport(target, snapshot)

	if got.State != "absent" {
		t.Fatalf("VerifyViewport().State = %q, want absent", got.State)
	}
}

func TestVerifyViewportRoleMismatchDoesNotConfirm(t *testing.T) {
	t.Parallel()

	target := resolvedTargetForTest(
		"assistant",
		"role mismatch target stable fragment alpha beta gamma delta",
		"role mismatch target stabl",
		"e target stable fragment ",
		"alpha beta gamma delta",
		"",
		"",
	)
	snapshot := snapForTest(
		"user",
		"role mismatch target stable fragment alpha beta gamma delta",
		"role mismatch target stable fragment alpha beta gamma delta",
		"role mismatch target stable fragment alpha beta gamma delta",
	)

	got := VerifyViewport(target, snapshot)

	if got.State != "ambiguous" {
		t.Fatalf("VerifyViewport().State = %q, want ambiguous", got.State)
	}
	if got.Score != 11 {
		t.Fatalf("VerifyViewport().Score = %d, want 11", got.Score)
	}
}

func TestVerifyViewportClippedBoundaryReturnsAmbiguous(t *testing.T) {
	t.Parallel()

	target := resolvedTargetForTest(
		"assistant",
		"boundary clipped target stable fragment alpha beta gamma delta epsilon",
		"",
		"",
		"",
		"",
		"",
	)
	snapshot := snapForTest(
		"boundary clipped target stable fragment alpha beta gamma delta epsilon",
		"noise row 1",
		"noise row 2",
		"noise row 3",
		"noise row 4",
		"assistant",
	)

	got := VerifyViewport(target, snapshot)

	if got.State != "ambiguous" {
		t.Fatalf("VerifyViewport().State = %q, want ambiguous", got.State)
	}
	if got.Row != 0 {
		t.Fatalf("VerifyViewport().Row = %d, want 0", got.Row)
	}
}

func TestVerifyViewportMultipleConfirmedRegionsCollapseToAmbiguous(t *testing.T) {
	t.Parallel()

	target := resolvedTargetForTest(
		"assistant",
		"strong target stable fragment alpha beta gamma delta epsilon",
		"",
		"",
		"",
		"neighbor prev marker",
		"neighbor next marker",
	)
	snapshot := snapForTest(
		"strong target stable fragment alpha beta gamma delta epsilon",
		"neighbor prev marker",
		"neighbor next marker",
		"assistant",
		"separator row 1",
		"separator row 2",
		"separator row 3",
		"separator row 4",
		"strong target stable fragment alpha beta gamma delta epsilon",
		"neighbor prev marker",
		"neighbor next marker",
		"assistant",
	)

	got := VerifyViewport(target, snapshot)

	if got.State != "ambiguous" {
		t.Fatalf("VerifyViewport().State = %q, want ambiguous", got.State)
	}
	if got.Row != 0 {
		t.Fatalf("VerifyViewport().Row = %d, want 0", got.Row)
	}
	if got.Score != 10 {
		t.Fatalf("VerifyViewport().Score = %d, want 10", got.Score)
	}
}

func TestVerifyViewportLongFragmentSliceScoresWithoutFullText(t *testing.T) {
	t.Parallel()

	text := "alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima"
	fragment := longFragmentForTest(text)

	target := resolvedTargetForTest(
		"assistant",
		text,
		"",
		"",
		"",
		"",
		"",
	)
	snapshot := snapForTest(
		fragment,
		"unrelated row",
	)

	got := VerifyViewport(target, snapshot)

	if got.State != "ambiguous" {
		t.Fatalf("VerifyViewport().State = %q, want ambiguous", got.State)
	}
	if got.Score != 5 {
		t.Fatalf("VerifyViewport().Score = %d, want 5", got.Score)
	}
	if got.Row != 0 {
		t.Fatalf("VerifyViewport().Row = %d, want 0", got.Row)
	}
}

func resolvedTargetForTest(role, text, head, mid, tail, prev, next string) ResolvedTarget {
	return ResolvedTarget{
		Role:         role,
		TextNorm:     text,
		AnchorHead:   head,
		AnchorMid:    mid,
		AnchorTail:   tail,
		PrevWeakHint: prev,
		NextWeakHint: next,
	}
}

func snapForTest(rows ...string) screen.Snapshot {
	return screen.Snapshot{
		Width:  80,
		Height: len(rows),
		Rows:   append([]string(nil), rows...),
	}
}

func longFragmentForTest(text string) string {
	text = session.NormalizeText(text)
	runes := []rune(text)
	if len(runes) < 24 {
		return ""
	}
	start := (len(runes) - 24) / 2
	return string(runes[start : start+24])
}
