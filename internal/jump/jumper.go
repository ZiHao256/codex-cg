package jump

import (
	"time"

	"github.com/ZiHao256/codex-cg/internal/screen"
	"github.com/ZiHao256/codex-cg/internal/session"
)

const (
	ReasonSessionNotBound      = "session_not_bound"
	ReasonBusy                 = "busy"
	ReasonTranscriptOpenFailed = "transcript_open_failed"
	ReasonAnchorNotFound       = "anchor_not_found"
	ReasonViewportUnstable     = "viewport_unstable"
	ReasonProfileMismatch      = "profile_mismatch"
	ReasonAmbiguousMatch       = "ambiguous_match"
	ReasonTimeBudgetExceeded   = "time_budget_exceeded"
)

type Host interface {
	SessionBound() bool
	Busy() bool
	MainScreen() bool
	Snapshot() screen.Snapshot
	SendKey(data []byte) error
	WaitStable() (screen.Snapshot, error)
}

type Profile interface {
	TranscriptOpenKey() []byte
	PageUpKey() []byte
	PageDownKey() []byte
	HomeKey() []byte
	EndKey() []byte
	UpKey() []byte
	DownKey() []byte
	MatchesTranscriptOpen(snapshot screen.Snapshot) bool
}

type Config struct {
	PageBudget    int
	FineTuneSteps int
	Deadline      time.Duration
	RetryReserve  time.Duration
	Now           func() time.Time
}

type Request struct {
	Target        ResolvedTarget
	TotalMessages int
}

type Result struct {
	Success bool
	Reason  string
}

type state int

const (
	statePreflight state = iota
	stateOpenTranscript
	stateChooseScanPlan
	stateScanPages
	stateFineTune
	stateDone
)

func (s state) String() string {
	switch s {
	case statePreflight:
		return "Preflight"
	case stateOpenTranscript:
		return "OpenTranscript"
	case stateChooseScanPlan:
		return "ChooseScanPlan"
	case stateScanPages:
		return "ScanPages"
	case stateFineTune:
		return "FineTune"
	case stateDone:
		return "Done"
	default:
		return "Unknown"
	}
}

type Jumper struct {
	host    Host
	profile Profile
	cfg     Config

	lastTrace []state
}

type scanPlan struct {
	name        string
	startKey    []byte
	forwardKey  []byte
	backwardKey []byte
}

type sideSearchResult struct {
	confirmed bool
	hit       VerifyResult
	ambiguous bool
	reason    string
}

type sideNavigator struct {
	currentOffset   int
	currentSnapshot screen.Snapshot
}

func New(host Host, profile Profile, cfg Config) *Jumper {
	if cfg.PageBudget <= 0 {
		cfg.PageBudget = 64
	}
	if cfg.FineTuneSteps < 0 {
		cfg.FineTuneSteps = 0
	}
	if cfg.Deadline <= 0 {
		cfg.Deadline = 1500 * time.Millisecond
	}
	if cfg.RetryReserve <= 0 {
		cfg.RetryReserve = 400 * time.Millisecond
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Jumper{
		host:    host,
		profile: profile,
		cfg:     cfg,
	}
}

func (j *Jumper) Jump(req Request) Result {
	if j == nil || j.host == nil || j.profile == nil {
		return Result{Reason: ReasonProfileMismatch}
	}

	j.lastTrace = nil

	current := statePreflight
	deadlineAt := j.now().Add(j.cfg.Deadline)

	var (
		result   Result
		plan     scanPlan
		snapshot screen.Snapshot
		hit      VerifyResult
	)

	for {
		j.recordState(current)

		switch current {
		case statePreflight:
			snapshot = j.host.Snapshot()
			switch {
			case !j.host.SessionBound():
				result = Result{Reason: ReasonSessionNotBound}
				current = stateDone
			case j.host.Busy():
				result = Result{Reason: ReasonBusy}
				current = stateDone
			case !j.host.MainScreen() && j.profile.MatchesTranscriptOpen(snapshot):
				current = stateChooseScanPlan
			case !j.host.MainScreen():
				result = Result{Reason: ReasonProfileMismatch}
				current = stateDone
			default:
				current = stateOpenTranscript
			}
		case stateOpenTranscript:
			if reason := j.openTranscript(deadlineAt); reason != "" {
				result = Result{Reason: reason}
				current = stateDone
				continue
			}
			current = stateChooseScanPlan
		case stateChooseScanPlan:
			plan = j.chooseScanPlan(req.Target.Seq, req.TotalMessages)
			var reason string
			snapshot, reason = j.moveToPlanStart(plan, deadlineAt)
			if reason != "" {
				result = Result{Reason: reason}
				current = stateDone
				continue
			}
			current = stateScanPages
		case stateScanPages:
			var reason string
			hit, reason = j.searchWithRetry(plan, req.Target, snapshot, deadlineAt)
			if reason != "" {
				result = Result{Reason: reason}
				current = stateDone
				continue
			}
			current = stateFineTune
		case stateFineTune:
			if reason := j.fineTune(hit, req.Target, deadlineAt); reason != "" {
				result = Result{Reason: reason}
				current = stateDone
				continue
			}
			result = Result{Success: true}
			current = stateDone
		case stateDone:
			return result
		default:
			return Result{Reason: ReasonProfileMismatch}
		}
	}
}

func (j *Jumper) recordState(current state) {
	j.lastTrace = append(j.lastTrace, current)
}

func (j *Jumper) openTranscript(deadlineAt time.Time) string {
	if err := j.host.SendKey(j.profile.TranscriptOpenKey()); err != nil {
		return ReasonTranscriptOpenFailed
	}

	snapshot, reason := j.waitStableChecked(deadlineAt)
	if reason != "" {
		return reason
	}
	if !j.profile.MatchesTranscriptOpen(snapshot) {
		return ReasonTranscriptOpenFailed
	}
	return ""
}

func (j *Jumper) chooseScanPlan(seq, total int) scanPlan {
	if total <= 0 {
		total = seq
	}
	if seq*2 <= total {
		return scanPlan{
			name:        "HOME",
			startKey:    j.profile.HomeKey(),
			forwardKey:  j.profile.PageDownKey(),
			backwardKey: j.profile.PageUpKey(),
		}
	}
	return scanPlan{
		name:        "END",
		startKey:    j.profile.EndKey(),
		forwardKey:  j.profile.PageUpKey(),
		backwardKey: j.profile.PageDownKey(),
	}
}

func (j *Jumper) oppositePlan(plan scanPlan) scanPlan {
	if plan.name == "HOME" {
		return scanPlan{
			name:        "END",
			startKey:    j.profile.EndKey(),
			forwardKey:  j.profile.PageUpKey(),
			backwardKey: j.profile.PageDownKey(),
		}
	}
	return scanPlan{
		name:        "HOME",
		startKey:    j.profile.HomeKey(),
		forwardKey:  j.profile.PageDownKey(),
		backwardKey: j.profile.PageUpKey(),
	}
}

func (j *Jumper) moveToPlanStart(plan scanPlan, deadlineAt time.Time) (screen.Snapshot, string) {
	if err := j.host.SendKey(plan.startKey); err != nil {
		return screen.Snapshot{}, ReasonViewportUnstable
	}

	snapshot, reason := j.waitStableChecked(deadlineAt)
	if reason != "" {
		return screen.Snapshot{}, reason
	}
	if !j.profile.MatchesTranscriptOpen(snapshot) {
		return screen.Snapshot{}, ReasonProfileMismatch
	}
	return snapshot, ""
}

func (j *Jumper) searchWithRetry(primary scanPlan, target ResolvedTarget, landing screen.Snapshot, deadlineAt time.Time) (VerifyResult, string) {
	primaryResult := j.searchSide(primary, target, landing, deadlineAt)
	if primaryResult.reason != "" {
		return VerifyResult{}, primaryResult.reason
	}
	if primaryResult.confirmed {
		return primaryResult.hit, ""
	}

	if reason := j.checkRetryBudget(deadlineAt); reason != "" {
		return VerifyResult{}, reason
	}

	oppositeLanding, reason := j.moveToPlanStart(j.oppositePlan(primary), deadlineAt)
	if reason != "" {
		return VerifyResult{}, reason
	}

	oppositeResult := j.searchSide(j.oppositePlan(primary), target, oppositeLanding, deadlineAt)
	if oppositeResult.reason != "" {
		return VerifyResult{}, oppositeResult.reason
	}
	if oppositeResult.confirmed {
		return oppositeResult.hit, ""
	}

	if primaryResult.ambiguous || oppositeResult.ambiguous {
		return VerifyResult{}, ReasonAmbiguousMatch
	}
	return VerifyResult{}, ReasonAnchorNotFound
}

func (j *Jumper) searchSide(plan scanPlan, target ResolvedTarget, landing screen.Snapshot, deadlineAt time.Time) sideSearchResult {
	navigator := sideNavigator{currentSnapshot: landing}
	positiveBlocked := false
	negativeBlocked := false
	inspected := 0
	sawAmbiguous := false

	for radius := 0; inspected < j.cfg.PageBudget; radius++ {
		progressed := false
		for _, offset := range offsetsForRadius(radius) {
			if inspected >= j.cfg.PageBudget {
				break
			}
			if offset > 0 && positiveBlocked {
				continue
			}
			if offset < 0 && negativeBlocked {
				continue
			}

			snapshot, reachable, reason := j.moveToOffset(plan, &navigator, offset, deadlineAt)
			if reason != "" {
				return sideSearchResult{ambiguous: sawAmbiguous, reason: reason}
			}
			if !reachable {
				if offset > 0 {
					positiveBlocked = true
				}
				if offset < 0 {
					negativeBlocked = true
				}
				continue
			}

			progressed = true
			inspected++

			verification := VerifyViewport(target, snapshot)
			switch verification.State {
			case VerifyStateConfirmed:
				verification.Row = resolveFineTuneRow(target, snapshot, verification.Row)
				return sideSearchResult{
					confirmed: true,
					hit:       verification,
					ambiguous: sawAmbiguous,
				}
			case VerifyStateAmbiguous:
				sawAmbiguous = true
			}
		}

		if radius > 0 && !progressed {
			break
		}
		if positiveBlocked && negativeBlocked {
			break
		}
	}

	return sideSearchResult{ambiguous: sawAmbiguous}
}

func offsetsForRadius(radius int) []int {
	if radius == 0 {
		return []int{0}
	}
	return []int{radius, -radius}
}

func (j *Jumper) moveToOffset(plan scanPlan, navigator *sideNavigator, targetOffset int, deadlineAt time.Time) (screen.Snapshot, bool, string) {
	if navigator == nil {
		return screen.Snapshot{}, false, ReasonProfileMismatch
	}
	if targetOffset == navigator.currentOffset {
		return navigator.currentSnapshot, true, ""
	}

	for navigator.currentOffset != targetOffset {
		if reason := j.checkDeadline(deadlineAt); reason != "" {
			return screen.Snapshot{}, false, reason
		}

		key := plan.forwardKey
		delta := 1
		if targetOffset < navigator.currentOffset {
			key = plan.backwardKey
			delta = -1
		}

		previous := navigator.currentSnapshot
		if err := j.host.SendKey(key); err != nil {
			return screen.Snapshot{}, false, ReasonViewportUnstable
		}

		next, reason := j.waitStableChecked(deadlineAt)
		if reason != "" {
			return screen.Snapshot{}, false, reason
		}
		if !j.profile.MatchesTranscriptOpen(next) {
			return screen.Snapshot{}, false, ReasonProfileMismatch
		}
		if sameSnapshot(previous, next) {
			return navigator.currentSnapshot, false, ""
		}

		navigator.currentSnapshot = next
		navigator.currentOffset += delta
	}

	return navigator.currentSnapshot, true, ""
}

func (j *Jumper) fineTune(hit VerifyResult, target ResolvedTarget, deadlineAt time.Time) string {
	if j.cfg.FineTuneSteps == 0 {
		return ""
	}

	snapshot := j.host.Snapshot()
	if len(snapshot.Rows) == 0 || hit.Row < 0 {
		return ""
	}

	topHalf := len(snapshot.Rows) / 2
	if hit.Row < topHalf {
		return ""
	}

	steps := hit.Row - topHalf
	if steps > j.cfg.FineTuneSteps {
		steps = j.cfg.FineTuneSteps
	}
	for i := 0; i < steps; i++ {
		if err := j.host.SendKey(j.profile.UpKey()); err != nil {
			return ReasonViewportUnstable
		}
		next, reason := j.waitStableChecked(deadlineAt)
		if reason != "" {
			return reason
		}
		if !j.profile.MatchesTranscriptOpen(next) {
			return ReasonProfileMismatch
		}
	}

	finalSnapshot := j.host.Snapshot()
	if !j.profile.MatchesTranscriptOpen(finalSnapshot) {
		return ReasonProfileMismatch
	}
	switch VerifyViewport(target, finalSnapshot).State {
	case VerifyStateConfirmed:
		return ""
	case VerifyStateAmbiguous:
		return ReasonAmbiguousMatch
	case VerifyStateAbsent:
		return ReasonViewportUnstable
	}
	return ReasonViewportUnstable
}

func (j *Jumper) waitStableChecked(deadlineAt time.Time) (screen.Snapshot, string) {
	snapshot, err := j.host.WaitStable()
	if err != nil {
		return screen.Snapshot{}, ReasonViewportUnstable
	}
	if reason := j.checkDeadline(deadlineAt); reason != "" {
		return screen.Snapshot{}, reason
	}
	return snapshot, ""
}

func (j *Jumper) checkRetryBudget(deadlineAt time.Time) string {
	if reason := j.checkDeadline(deadlineAt); reason != "" {
		return reason
	}
	if deadlineAt.Sub(j.now()) < j.cfg.RetryReserve {
		return ReasonTimeBudgetExceeded
	}
	return ""
}

func (j *Jumper) checkDeadline(deadlineAt time.Time) string {
	if !j.now().Before(deadlineAt) {
		return ReasonTimeBudgetExceeded
	}
	return ""
}

func (j *Jumper) now() time.Time {
	if j != nil && j.cfg.Now != nil {
		return j.cfg.Now()
	}
	return time.Now()
}

func resolveFineTuneRow(target ResolvedTarget, snapshot screen.Snapshot, fallback int) int {
	if len(snapshot.Rows) == 0 {
		return fallback
	}

	bestRow := 0
	bestScore := -1
	if fallback >= 0 && fallback < len(snapshot.Rows) {
		bestRow = fallback
		bestScore = rowEvidenceScore(target, snapshot.Rows[fallback])
	}

	for idx, row := range snapshot.Rows {
		score := rowEvidenceScore(target, row)
		if score <= bestScore {
			continue
		}
		bestScore = score
		bestRow = idx
	}

	return bestRow
}

func rowEvidenceScore(target ResolvedTarget, row string) int {
	row = session.NormalizeText(row)
	if row == "" {
		return 0
	}

	matchedLong := false
	for _, fragment := range longStableFragments(target.TextNorm) {
		if containsNormalized(row, fragment) {
			matchedLong = true
			break
		}
	}

	anchorMatches := 0
	if containsNormalized(row, target.AnchorHead) {
		anchorMatches++
	}
	if containsNormalized(row, target.AnchorMid) {
		anchorMatches++
	}
	if containsNormalized(row, target.AnchorTail) {
		anchorMatches++
	}

	neighborMatches := 0
	if containsNormalized(row, target.PrevWeakHint) {
		neighborMatches++
	}
	if containsNormalized(row, target.NextWeakHint) {
		neighborMatches++
	}

	score := anchorMatches*3 + neighborMatches*2
	if matchedLong {
		score += 5
	}
	if containsNormalized(row, target.Role) && (matchedLong || anchorMatches > 0 || neighborMatches > 0) {
		score++
	}

	return score
}

func sameSnapshot(a, b screen.Snapshot) bool {
	if len(a.Rows) != len(b.Rows) {
		return false
	}
	for i := range a.Rows {
		if a.Rows[i] != b.Rows[i] {
			return false
		}
	}
	return true
}
