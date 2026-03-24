package jump

import (
	"strings"

	"github.com/ZiHao256/codex-cg/internal/screen"
	"github.com/ZiHao256/codex-cg/internal/session"
)

type VerifyState string

const (
	VerifyStateConfirmed VerifyState = "confirmed"
	VerifyStateAmbiguous VerifyState = "ambiguous"
	VerifyStateAbsent    VerifyState = "absent"
)

type VerifyResult struct {
	State VerifyState
	Row   int
	Score int
}

type viewportRegion struct {
	start int
	end   int
	score int
	state VerifyState
}

func VerifyViewport(target ResolvedTarget, snapshot screen.Snapshot) VerifyResult {
	if len(snapshot.Rows) == 0 {
		return VerifyResult{State: VerifyStateAbsent, Row: -1}
	}

	var (
		confirmedRegions []viewportRegion
		ambiguousRegions []viewportRegion
	)

	for _, region := range allViewportRegions(snapshot.Rows) {
		evaluated := evaluateViewportRegion(target, snapshot.Rows[region.start:region.end])
		candidate := viewportRegion{
			start: region.start,
			end:   region.end,
			score: evaluated.score,
			state: evaluated.state,
		}

		switch candidate.state {
		case VerifyStateConfirmed:
			confirmedRegions = append(confirmedRegions, candidate)
		case VerifyStateAmbiguous:
			ambiguousRegions = append(ambiguousRegions, candidate)
		}
	}

	mergedConfirmed := mergeViewportRegions(confirmedRegions)
	switch {
	case len(mergedConfirmed) == 1:
		bestConfirmed := mergedConfirmed[0]
		return VerifyResult{State: VerifyStateConfirmed, Row: bestConfirmed.start, Score: bestConfirmed.score}
	case len(mergedConfirmed) > 1:
		bestConfirmed := bestViewportRegionInRegions(mergedConfirmed)
		return VerifyResult{State: VerifyStateAmbiguous, Row: bestConfirmed.start, Score: bestConfirmed.score}
	}

	mergedAmbiguous := mergeViewportRegions(ambiguousRegions)
	if len(mergedAmbiguous) > 0 {
		bestAmbiguous := bestViewportRegionInRegions(mergedAmbiguous)
		return VerifyResult{State: VerifyStateAmbiguous, Row: bestAmbiguous.start, Score: bestAmbiguous.score}
	}

	return VerifyResult{State: VerifyStateAbsent, Row: -1}
}

func allViewportRegions(rows []string) []viewportRegion {
	out := make([]viewportRegion, 0)
	for start := 0; start < len(rows); start++ {
		for size := 1; size <= 5 && start+size <= len(rows); size++ {
			out = append(out, viewportRegion{
				start: start,
				end:   start + size,
			})
		}
	}
	return out
}

func evaluateViewportRegion(target ResolvedTarget, rows []string) viewportRegion {
	regionText := session.NormalizeText(strings.Join(rows, "\n"))
	longFragments := longStableFragments(target.TextNorm)

	matchedLong := false
	for _, fragment := range longFragments {
		if strings.Contains(regionText, fragment) {
			matchedLong = true
			break
		}
	}

	anchorMatches := 0
	if containsNormalized(regionText, target.AnchorHead) {
		anchorMatches++
	}
	if containsNormalized(regionText, target.AnchorMid) {
		anchorMatches++
	}
	if containsNormalized(regionText, target.AnchorTail) {
		anchorMatches++
	}

	neighborMatches := 0
	if containsNormalized(regionText, target.PrevWeakHint) {
		neighborMatches++
	}
	if containsNormalized(regionText, target.NextWeakHint) {
		neighborMatches++
	}

	roleLiteralMatched := containsNormalized(regionText, target.Role)

	score := 0
	if matchedLong {
		score += 5
	}
	score += anchorMatches * 3
	score += neighborMatches * 2

	otherMatched := matchedLong || anchorMatches > 0 || neighborMatches > 0
	if roleLiteralMatched && otherMatched {
		score++
	}

	state := VerifyStateAbsent
	switch {
	case score >= 8 && matchedLong && roleLiteralMatched:
		state = VerifyStateConfirmed
	case score >= 8 && anchorMatches >= 2 && (roleLiteralMatched || neighborMatches > 0):
		state = VerifyStateConfirmed
	case score >= 4:
		state = VerifyStateAmbiguous
	}

	return viewportRegion{
		score: score,
		state: state,
	}
}

func longStableFragments(text string) []string {
	text = session.NormalizeText(text)
	runes := []rune(text)
	if len(runes) < 24 {
		return nil
	}

	segments := []string{
		string(runes[:24]),
		string(runes[(len(runes)-24)/2 : (len(runes)-24)/2+24]),
		string(runes[len(runes)-24:]),
	}

	out := make([]string, 0, len(segments))
	seen := make(map[string]struct{}, len(segments))
	for _, segment := range segments {
		if segment == "" {
			continue
		}
		if _, ok := seen[segment]; ok {
			continue
		}
		seen[segment] = struct{}{}
		out = append(out, segment)
	}
	return out
}

func containsNormalized(haystack, needle string) bool {
	needle = session.NormalizeText(needle)
	if needle == "" {
		return false
	}
	return strings.Contains(haystack, needle)
}

func mergeViewportRegions(regions []viewportRegion) []viewportRegion {
	if len(regions) == 0 {
		return nil
	}

	merged := make([]viewportRegion, 0, len(regions))
	current := struct {
		best viewportRegion
		end  int
	}{
		best: regions[0],
		end:  regions[0].end,
	}

	for i := 1; i < len(regions); i++ {
		region := regions[i]
		if region.start < current.end {
			if region.end > current.end {
				current.end = region.end
			}
			current.best = *betterViewportRegion(&current.best, &region)
			continue
		}

		merged = append(merged, current.best)
		current.best = region
		current.end = region.end
	}

	merged = append(merged, current.best)
	return merged
}

func bestViewportRegionInRegions(regions []viewportRegion) *viewportRegion {
	var best *viewportRegion
	for i := range regions {
		best = betterViewportRegion(best, &regions[i])
	}
	return best
}

func betterViewportRegion(current, candidate *viewportRegion) *viewportRegion {
	if candidate == nil {
		return current
	}
	if current == nil {
		copy := *candidate
		return &copy
	}

	currentRank := viewportRegionRank(current.state)
	candidateRank := viewportRegionRank(candidate.state)
	switch {
	case candidateRank > currentRank:
		copy := *candidate
		return &copy
	case candidateRank < currentRank:
		return current
	case candidate.score > current.score:
		copy := *candidate
		return &copy
	case candidate.score < current.score:
		return current
	case candidate.start < current.start:
		copy := *candidate
		return &copy
	default:
		return current
	}
}

func viewportRegionRank(state VerifyState) int {
	switch state {
	case VerifyStateConfirmed:
		return 3
	case VerifyStateAmbiguous:
		return 2
	default:
		return 1
	}
}
