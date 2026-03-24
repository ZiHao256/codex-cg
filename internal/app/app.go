package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/creack/pty"
	"golang.org/x/term"

	"github.com/ZiHao256/codex-cg/internal/host"
	"github.com/ZiHao256/codex-cg/internal/jump"
	"github.com/ZiHao256/codex-cg/internal/overlay"
	"github.com/ZiHao256/codex-cg/internal/profile"
	"github.com/ZiHao256/codex-cg/internal/screen"
	"github.com/ZiHao256/codex-cg/internal/session"
)

type runnerHost interface {
	Start(ctx context.Context, argv []string, env []string) error
	WriteInput(data []byte) error
	Output() <-chan []byte
	Resize(cols, rows int) error
	Wait() error
	Close() error
}

type runState struct {
	host         runnerHost
	screen       *screen.Model
	startedAt    time.Time
	cwd          string
	codexHome    string
	binding      bindingSpec
	boundSession *session.BoundSession
	indexer      *session.Indexer
	mu           sync.Mutex
	lastOutputAt time.Time
	outputSeq    uint64
	outputSignal chan struct{}
}

type teaProgram interface {
	Run() (tea.Model, error)
}

type ctrlGResult struct {
	target   jump.ResolvedTarget
	total    int
	selected bool
	err      error
}

type bindingMode uint8

const (
	bindingModeFresh bindingMode = iota
	bindingModeResumeLast
	bindingModeResumeSessionID
)

type bindingSpec struct {
	Mode      bindingMode
	SessionID string
}

const ctrlG = byte(0x07)

const (
	appBusyWindow                 = 150 * time.Millisecond
	appInputSeqWindow             = 30 * time.Millisecond
	appStableWindow               = 120 * time.Millisecond
	appStableTimeout              = 2 * time.Second
	appStablePollStep             = 50 * time.Millisecond
	appOverlayInputCoalesceWindow = 20 * time.Millisecond
	appNotifyPrefix               = "[cg]"
)

var (
	errWaitStableDeadlineExceeded           = errors.New("wait stable deadline exceeded")
	defaultRawModeController                = &rawModeController{}
	newRunnerHost                           = func() runnerHost { return host.New() }
	appStdin                                = os.Stdin
	appStdout                     io.Writer = os.Stdout
	appEnviron                              = os.Environ
	appGetsizeFull                          = func(f *os.File) (*pty.Winsize, error) { return pty.GetsizeFull(f) }
	appSignalNotify                         = signal.Notify
	appSignalStop                           = signal.Stop
	appCodexBinary                          = "codex"
	appNow                                  = time.Now
	appGetwd                                = os.Getwd
	appResolveCodexHome                     = defaultCodexHome
	appRawModeEnable                        = defaultRawModeController.Enable
	appRawModeDisable                       = defaultRawModeController.Disable
	appTeaProgram                           = func(model tea.Model, opts ...tea.ProgramOption) teaProgram {
		return tea.NewProgram(model, opts...)
	}
	appBindFreshSession  = session.WaitUntilBound
	appBindLatestSession = session.BindLatestInCWD
	appBindSessionID     = session.BindResumeReference
	appMessageLoader     = func(ctx context.Context, state *runState) ([]session.MessageAnchor, error) {
		return loadSessionMessages(ctx, state)
	}
	appOverlayOpener = func(messages []session.MessageAnchor, input io.Reader) (overlay.SelectionResult, error) {
		return openAnchorOverlay(messages, input)
	}
	appJumper = func(target jump.ResolvedTarget, total int, state *runState) error {
		return jumpToAnchor(target, total, state)
	}
	appJumpConfig = func() jump.Config {
		return jump.Config{
			PageBudget:    64,
			FineTuneSteps: 3,
			Deadline:      1500 * time.Millisecond,
			RetryReserve:  400 * time.Millisecond,
		}
	}
	appNotifyNonFatal = func(err error) {
		if err == nil {
			return
		}
		_, _ = fmt.Fprintf(appStdout, "\r\n%s %v\r\n", appNotifyPrefix, err)
	}
)

func BuildCodexArgs(args []string) []string {
	return args
}

func resolveBindingSpec(args []string) bindingSpec {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-C" || arg == "--cd":
			if i+1 < len(args) {
				i++
			}
			continue
		case strings.HasPrefix(arg, "--cd="):
			continue
		case arg != "resume":
			continue
		}

		for j := i + 1; j < len(args); j++ {
			next := args[j]
			switch {
			case next == "-C" || next == "--cd":
				if j+1 < len(args) {
					j++
				}
			case strings.HasPrefix(next, "--cd="):
			case next == "--last":
				return bindingSpec{Mode: bindingModeResumeLast}
			case strings.HasPrefix(next, "-"):
			default:
				return bindingSpec{Mode: bindingModeResumeSessionID, SessionID: next}
			}
		}
		break
	}
	return bindingSpec{Mode: bindingModeFresh}
}

func resolveBindingCwd(args []string) (string, error) {
	current, err := appGetwd()
	if err != nil {
		current = ""
	}

	effective := current
	for i := 0; i < len(args); i++ {
		arg := args[i]

		var value string
		switch {
		case arg == "-C" || arg == "--cd":
			if i+1 >= len(args) {
				return "", fmt.Errorf("missing value for %s", arg)
			}
			value = args[i+1]
			i++
		case strings.HasPrefix(arg, "--cd="):
			value = strings.TrimPrefix(arg, "--cd=")
		default:
			continue
		}

		if filepath.IsAbs(value) {
			effective = filepath.Clean(value)
			continue
		}
		if current == "" {
			return "", fmt.Errorf("resolve relative cwd %q: working directory unavailable", value)
		}
		effective = filepath.Clean(filepath.Join(current, value))
	}

	return effective, nil
}

func Run(ctx context.Context, args []string) (retErr error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	h := newRunnerHost()
	defer h.Close()

	cwd, err := resolveBindingCwd(args)
	if err != nil {
		return err
	}
	state := &runState{
		host:         h,
		startedAt:    appNow(),
		cwd:          cwd,
		codexHome:    appResolveCodexHome(),
		binding:      resolveBindingSpec(args),
		outputSignal: make(chan struct{}, 1),
	}

	argv := append([]string{appCodexBinary}, BuildCodexArgs(args)...)
	if err := h.Start(ctx, argv, appEnviron()); err != nil {
		return err
	}
	if err := appRawModeEnable(); err != nil {
		return err
	}
	defer func() {
		if err := appRawModeDisable(); retErr == nil && err != nil {
			retErr = err
		}
	}()

	width, height := 80, 24
	if ws, err := appGetsizeFull(appStdin); err == nil && ws != nil {
		if ws.Cols > 0 {
			width = int(ws.Cols)
		}
		if ws.Rows > 0 {
			height = int(ws.Rows)
		}
	}
	state.screen = screen.New(width, height)

	resize := func() {
		ws, err := appGetsizeFull(appStdin)
		if err != nil || ws == nil {
			return
		}
		_ = h.Resize(int(ws.Cols), int(ws.Rows))
	}

	resize()

	sigwinch := make(chan os.Signal, 1)
	appSignalNotify(sigwinch, syscall.SIGWINCH)
	defer appSignalStop(sigwinch)

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-sigwinch:
				resize()
			}
		}
	}()

	waitErrCh := make(chan error, 1)
	go func() {
		waitErrCh <- h.Wait()
	}()

	stdinByteCh := make(chan byte, 128)
	stdinErrCh := make(chan error, 1)
	go func() {
		readInputLoop(ctx, appStdin, stdinByteCh, stdinErrCh)
	}()

	output := h.Output()
	var exitErr error
	var runErr error
	drainOnly := false
	overlayMode := false
	jumpMode := false
	var pendingInput []byte
	var overlayInputCh chan byte
	var overlayDoneCh chan ctrlGResult
	var jumpDoneCh chan error
	var inputTimer *time.Timer
	var inputTimerCh <-chan time.Time

	closeOverlayInput := func() {
		if overlayInputCh != nil {
			close(overlayInputCh)
			overlayInputCh = nil
		}
	}

	ctxDone := ctx.Done()
	shutdown := func() {
		if inputTimer != nil {
			inputTimer.Stop()
			inputTimer = nil
			inputTimerCh = nil
		}
		closeOverlayInput()
		ctxDone = nil
		cancel()
		_ = h.Close()
	}

	stopInputTimer := func() {
		if inputTimer == nil {
			return
		}
		if !inputTimer.Stop() {
			select {
			case <-inputTimer.C:
			default:
			}
		}
		inputTimer = nil
		inputTimerCh = nil
	}

	startInputTimer := func() {
		if inputTimer == nil {
			inputTimer = time.NewTimer(appInputSeqWindow)
			inputTimerCh = inputTimer.C
			return
		}
		if !inputTimer.Stop() {
			select {
			case <-inputTimer.C:
			default:
			}
		}
		inputTimer.Reset(appInputSeqWindow)
	}

	beginOverlay := func() {
		overlayMode = true
		overlayInputCh = make(chan byte, 128)
		overlayDoneCh = make(chan ctrlGResult, 1)
		go func(input <-chan byte, done chan<- ctrlGResult) {
			done <- handleCtrlG(ctx, state, input)
		}(overlayInputCh, overlayDoneCh)
	}

	flushPendingInput := func() error {
		if len(pendingInput) == 0 {
			stopInputTimer()
			return nil
		}
		data := append([]byte(nil), pendingInput...)
		pendingInput = nil
		stopInputTimer()
		return h.WriteInput(data)
	}

	for output != nil || waitErrCh != nil || overlayDoneCh != nil || jumpDoneCh != nil {
		select {
		case chunk, ok := <-output:
			if !ok {
				output = nil
				continue
			}
			if state.screen != nil {
				if err := state.screen.ApplyANSI(chunk); err != nil {
					if runErr == nil {
						runErr = err
					}
					drainOnly = true
					shutdown()
					continue
				}
			}
			state.markOutput()
			if drainOnly || overlayMode {
				continue
			}
			if err := writeAll(appStdout, chunk); err != nil {
				if runErr == nil {
					runErr = err
				}
				drainOnly = true
				shutdown()
			}
		case b, ok := <-stdinByteCh:
			if !ok {
				if err := flushPendingInput(); err != nil {
					if runErr == nil {
						runErr = err
					}
					drainOnly = true
					shutdown()
				}
				stdinByteCh = nil
				closeOverlayInput()
				continue
			}

			if overlayMode {
				if overlayInputCh == nil {
					continue
				}
				select {
				case overlayInputCh <- b:
				case <-ctx.Done():
				}
				continue
			}
			if jumpMode {
				continue
			}

			if len(pendingInput) == 0 && b == ctrlG {
				beginOverlay()
				continue
			}

			switch {
			case len(pendingInput) == 0 && b == 0x1b:
				pendingInput = append(pendingInput, b)
				startInputTimer()
				continue
			case len(pendingInput) > 0:
				pendingInput = append(pendingInput, b)
				match, incomplete := isCtrlGKeySequence(pendingInput)
				if match {
					pendingInput = nil
					stopInputTimer()
					beginOverlay()
					continue
				}
				if incomplete {
					startInputTimer()
					continue
				}
				if err := flushPendingInput(); err != nil {
					if runErr == nil {
						runErr = err
					}
					drainOnly = true
					shutdown()
				}
				continue
			}

			if err := h.WriteInput([]byte{b}); err != nil {
				if runErr == nil {
					runErr = err
				}
				drainOnly = true
				shutdown()
			}
		case result, ok := <-overlayDoneCh:
			if !ok {
				overlayDoneCh = nil
				overlayMode = false
				closeOverlayInput()
				continue
			}
			overlayDoneCh = nil
			overlayMode = false
			closeOverlayInput()
			if result.err != nil {
				appNotifyNonFatal(result.err)
				continue
			}
			if result.selected {
				jumpMode = true
				jumpDoneCh = make(chan error, 1)
				go func(target jump.ResolvedTarget, total int) {
					jumpDoneCh <- appJumper(target, total, state)
				}(result.target, result.total)
			}
		case err, ok := <-jumpDoneCh:
			if !ok {
				jumpDoneCh = nil
				jumpMode = false
				continue
			}
			jumpDoneCh = nil
			jumpMode = false
			if err != nil {
				appNotifyNonFatal(fmt.Errorf("jump: %w", err))
			}
		case err, ok := <-waitErrCh:
			if !ok {
				waitErrCh = nil
				continue
			}
			waitErrCh = nil
			exitErr = err
			ctxDone = nil
		case err := <-stdinErrCh:
			if waitErrCh == nil {
				stdinErrCh = nil
				continue
			}
			if runErr == nil {
				runErr = err
			}
			drainOnly = true
			stdinErrCh = nil
			shutdown()
		case <-ctxDone:
			shutdown()
		case <-inputTimerCh:
			if err := flushPendingInput(); err != nil {
				if runErr == nil {
					runErr = err
				}
				drainOnly = true
				shutdown()
			}
		}
	}

	if runErr != nil {
		return runErr
	}

	return exitErr
}

func readInputLoop(ctx context.Context, input io.Reader, out chan<- byte, errCh chan<- error) {
	defer close(out)

	buf := make([]byte, 256)
	for {
		n, err := input.Read(buf)
		if n > 0 {
			for _, b := range buf[:n] {
				select {
				case <-ctx.Done():
					return
				case out <- b:
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			select {
			case errCh <- err:
			default:
			}
			return
		}
	}
}

func handleCtrlG(ctx context.Context, state *runState, stdinByteCh <-chan byte) (ret ctrlGResult) {
	if err := prepareOverlaySurface(state); err != nil {
		ret.err = fmt.Errorf("overlay prepare: %w", err)
		return ret
	}

	messages, err := appMessageLoader(ctx, state)
	if err != nil {
		ret.err = fmt.Errorf("overlay load messages: %w", err)
		return ret
	}
	if len(messages) == 0 {
		ret.err = fmt.Errorf("overlay no messages available")
		return ret
	}

	result, err := appOverlayOpener(messages, &overlayInputReader{
		ctx: ctx,
		ch:  stdinByteCh,
	})
	if err != nil {
		ret.err = fmt.Errorf("overlay open: %w", err)
		return ret
	}
	if result.Cancelled || !result.Selected {
		return ret
	}

	target, err := jump.ResolveTarget(messages, result.Anchor)
	if err != nil {
		ret.err = fmt.Errorf("overlay resolve target: %w", err)
		return ret
	}

	ret.target = target
	ret.total = len(messages)
	ret.selected = true
	return ret
}

func prepareOverlaySurface(state *runState) error {
	if state == nil || state.host == nil || state.screen == nil {
		return nil
	}

	snapshot := state.screen.Snapshot()
	if !profile.Codex0116.MatchesTranscriptOpen(snapshot) {
		return nil
	}

	adapter := &jumpHostAdapter{
		host:   state.host,
		screen: state.screen,
		state:  state,
	}
	if err := adapter.SendKey([]byte("q")); err != nil {
		return err
	}
	snapshot, err := adapter.WaitStable()
	if err != nil {
		return err
	}
	if profile.Codex0116.MatchesTranscriptOpen(snapshot) {
		return fmt.Errorf("transcript still open")
	}
	return nil
}

func loadSessionMessages(ctx context.Context, state *runState) ([]session.MessageAnchor, error) {
	if state == nil {
		return nil, fmt.Errorf("nil run state")
	}
	if state.indexer == nil {
		var (
			bound session.BoundSession
			err   error
		)
		switch state.binding.Mode {
		case bindingModeResumeLast:
			bound, err = appBindLatestSession(ctx, state.codexHome, state.cwd)
		case bindingModeResumeSessionID:
			bound, err = appBindSessionID(ctx, state.codexHome, state.binding.SessionID)
		default:
			bound, err = appBindFreshSession(ctx, state.codexHome, state.cwd, state.startedAt)
		}
		if err != nil {
			return nil, err
		}
		state.boundSession = &bound
		state.indexer = &session.Indexer{FilePath: bound.FilePath}
	}
	if err := state.indexer.Refresh(); err != nil {
		return nil, err
	}
	return state.indexer.Messages(), nil
}

func openAnchorOverlay(messages []session.MessageAnchor, input io.Reader) (overlay.SelectionResult, error) {
	model := overlay.NewModel(messages)
	program := appTeaProgram(
		model,
		tea.WithInput(input),
		tea.WithOutput(appStdout),
		tea.WithAltScreen(),
	)
	finalModel, err := program.Run()
	if err != nil {
		return overlay.SelectionResult{}, err
	}

	finalOverlay, ok := finalModel.(overlay.Model)
	if !ok {
		return overlay.SelectionResult{}, fmt.Errorf("unexpected overlay model type %T", finalModel)
	}
	result, ok := finalOverlay.Result()
	if !ok {
		return overlay.SelectionResult{Cancelled: true}, nil
	}
	return result, nil
}

type overlayInputReader struct {
	ctx context.Context
	ch  <-chan byte
}

func (r *overlayInputReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}

	select {
	case <-r.ctx.Done():
		return 0, io.EOF
	case b, ok := <-r.ch:
		if !ok {
			return 0, io.EOF
		}
		p[0] = b
	}

	n := 1
	if len(p) == 1 {
		return n, nil
	}

	// Bubble Tea treats short reads as event boundaries, so coalesce
	// escape-prefixed sequences (for arrows and similar keys) before
	// returning them to the input parser.
	if p[0] == 0x1b {
		timer := time.NewTimer(appOverlayInputCoalesceWindow)
		defer timer.Stop()

		for n < len(p) {
			select {
			case <-r.ctx.Done():
				return n, nil
			case b, ok := <-r.ch:
				if !ok {
					return n, nil
				}
				p[n] = b
				n++
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(appOverlayInputCoalesceWindow)
			case <-timer.C:
				return n, nil
			}
		}
		return n, nil
	}

	for n < len(p) {
		select {
		case b, ok := <-r.ch:
			if !ok {
				return n, nil
			}
			p[n] = b
			n++
		default:
			return n, nil
		}
	}
	return n, nil
}

func isCtrlGKeySequence(buf []byte) (match bool, incomplete bool) {
	if len(buf) == 0 {
		return false, false
	}
	if buf[0] != 0x1b {
		return false, false
	}
	if len(buf) == 1 {
		return false, true
	}
	if buf[1] != '[' {
		return false, false
	}
	if len(buf) == 2 {
		return false, true
	}

	for i := 2; i < len(buf); i++ {
		b := buf[i]
		switch {
		case b >= '0' && b <= '9':
		case b == ';' || b == ':':
		case b == 'u':
			if i != len(buf)-1 {
				return false, false
			}
			return isCtrlGCsiUSequence(buf[2:i]), false
		default:
			return false, false
		}
	}
	return false, true
}

func isCtrlGCsiUSequence(body []byte) bool {
	parts := strings.Split(string(body), ";")
	if len(parts) < 2 {
		return false
	}

	keyCode, ok := parseLeadingInt(parts[0])
	if !ok || keyCode != int('g') {
		return false
	}

	modifiers, ok := parseLeadingInt(parts[1])
	if !ok || modifiers < 1 {
		return false
	}
	ctrlHeld := ((modifiers - 1) & 4) != 0
	if !ctrlHeld {
		return false
	}

	if eventType, ok := parseTrailingInt(parts[1]); ok && eventType == 3 {
		return false
	}
	return true
}

func parseLeadingInt(raw string) (int, bool) {
	field := raw
	if idx := strings.IndexByte(field, ':'); idx >= 0 {
		field = field[:idx]
	}
	if field == "" {
		return 0, false
	}
	value := 0
	for _, r := range field {
		if r < '0' || r > '9' {
			return 0, false
		}
		value = value*10 + int(r-'0')
	}
	return value, true
}

func parseTrailingInt(raw string) (int, bool) {
	idx := strings.IndexByte(raw, ':')
	if idx < 0 || idx == len(raw)-1 {
		return 0, false
	}
	return parseLeadingInt(raw[idx+1:])
}

func jumpToAnchor(target jump.ResolvedTarget, total int, state *runState) error {
	if state == nil || state.host == nil || state.screen == nil {
		return fmt.Errorf("jump state unavailable")
	}

	cfg := appJumpConfig()
	adapter := &jumpHostAdapter{
		host:         state.host,
		screen:       state.screen,
		sessionBound: state.boundSession != nil,
		state:        state,
		waitDeadline: appNow().Add(cfg.Deadline),
	}
	j := jump.New(
		adapter,
		codexProfileAdapter{profile: profile.Codex0116},
		cfg,
	)
	result := j.Jump(jump.Request{
		Target:        target,
		TotalMessages: total,
	})
	if !result.Success {
		if result.Reason == jump.ReasonViewportUnstable && adapter.waitDeadlineExceeded() {
			result.Reason = jump.ReasonTimeBudgetExceeded
		}
		return fmt.Errorf("jump failed: %s", result.Reason)
	}
	return nil
}

type jumpHostAdapter struct {
	host         runnerHost
	screen       *screen.Model
	sessionBound bool
	state        *runState
	mu           sync.Mutex
	awaitSeq     uint64
	awaitPending bool
	waitDeadline time.Time
	waitTimedOut bool
}

func (h *jumpHostAdapter) SessionBound() bool {
	return h.sessionBound
}

func (h *jumpHostAdapter) Busy() bool {
	snapshot := h.Snapshot()
	if snapshotContainsAny(snapshot, "esc to interrupt", "crafting a response", "starting mcp servers", "working") {
		return true
	}
	if h.state == nil {
		return false
	}
	last := h.state.lastOutput()
	if last.IsZero() {
		return false
	}
	return appNow().Sub(last) < appBusyWindow
}

func (h *jumpHostAdapter) MainScreen() bool {
	snapshot := h.Snapshot()
	if len(snapshot.Rows) == 0 {
		return false
	}
	return !profile.Codex0116.MatchesTranscriptOpen(snapshot)
}

func snapshotContainsAny(snapshot screen.Snapshot, markers ...string) bool {
	if len(markers) == 0 {
		return false
	}
	rows := make([]string, 0, len(snapshot.Rows))
	for _, row := range snapshot.Rows {
		rows = append(rows, strings.ToLower(row))
	}
	for _, marker := range markers {
		needle := strings.ToLower(marker)
		for _, row := range rows {
			if strings.Contains(row, needle) {
				return true
			}
		}
	}
	return false
}

func (h *jumpHostAdapter) Snapshot() screen.Snapshot {
	if h.screen == nil {
		return screen.Snapshot{}
	}
	return h.screen.Snapshot()
}

func (h *jumpHostAdapter) SendKey(data []byte) error {
	if h.state != nil {
		h.mu.Lock()
		h.awaitSeq = h.state.currentOutputSeq()
		h.awaitPending = true
		h.mu.Unlock()
	}
	if h.host == nil {
		return nil
	}
	return h.host.WriteInput(data)
}

func (h *jumpHostAdapter) WaitStable() (screen.Snapshot, error) {
	if h.state == nil {
		return h.Snapshot(), nil
	}

	h.setWaitTimedOut(false)
	deadline := appNow().Add(appStableTimeout)
	if !h.waitDeadline.IsZero() {
		deadline = h.waitDeadline
	}
	awaitSeq, awaitPending := h.takeAwaitState()
	sawNewOutput := !awaitPending
	for {
		last := h.state.lastOutput()
		now := appNow()
		if !sawNewOutput {
			sawNewOutput = h.state.currentOutputSeq() > awaitSeq
		}
		if sawNewOutput && (last.IsZero() || now.Sub(last) >= appStableWindow) {
			return h.Snapshot(), nil
		}
		if !now.Before(deadline) {
			h.setWaitTimedOut(true)
			return screen.Snapshot{}, errWaitStableDeadlineExceeded
		}

		wait := appStablePollStep
		remaining := deadline.Sub(now)
		if wait > remaining {
			wait = remaining
		}
		if sawNewOutput {
			stableWait := appStableWindow - now.Sub(last)
			if stableWait < wait {
				wait = stableWait
			}
		}
		if wait <= 0 {
			h.setWaitTimedOut(true)
			return screen.Snapshot{}, errWaitStableDeadlineExceeded
		}
		h.state.waitForOutput(wait)
	}
}

type codexProfileAdapter struct {
	profile profile.TranscriptProfile
}

func (p codexProfileAdapter) TranscriptOpenKey() []byte {
	return p.profile.Keys.TranscriptOpen
}

func (p codexProfileAdapter) PageUpKey() []byte {
	return p.profile.Keys.PageUp
}

func (p codexProfileAdapter) PageDownKey() []byte {
	return p.profile.Keys.PageDown
}

func (p codexProfileAdapter) HomeKey() []byte {
	return p.profile.Keys.Home
}

func (p codexProfileAdapter) EndKey() []byte {
	return p.profile.Keys.End
}

func (p codexProfileAdapter) UpKey() []byte {
	return p.profile.Keys.Up
}

func (p codexProfileAdapter) DownKey() []byte {
	return p.profile.Keys.Down
}

func (p codexProfileAdapter) MatchesTranscriptOpen(snapshot screen.Snapshot) bool {
	return p.profile.MatchesTranscriptOpen(snapshot)
}

func defaultCodexHome() string {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home
	}
	userHome, err := os.UserHomeDir()
	if err != nil || userHome == "" {
		return ".codex"
	}
	return filepath.Join(userHome, ".codex")
}

func writeAll(w io.Writer, chunk []byte) error {
	for len(chunk) > 0 {
		n, err := w.Write(chunk)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		chunk = chunk[n:]
	}
	return nil
}

func (s *runState) markOutput() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.lastOutputAt = appNow()
	s.outputSeq++
	s.mu.Unlock()

	if s.outputSignal == nil {
		return
	}
	select {
	case s.outputSignal <- struct{}{}:
	default:
	}
}

func (s *runState) lastOutput() time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastOutputAt
}

func (s *runState) currentOutputSeq() uint64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outputSeq
}

func (s *runState) waitForOutput(wait time.Duration) {
	if s == nil || s.outputSignal == nil {
		time.Sleep(wait)
		return
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-s.outputSignal:
	case <-timer.C:
	}
}

func (h *jumpHostAdapter) takeAwaitState() (uint64, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	seq := h.awaitSeq
	pending := h.awaitPending
	h.awaitSeq = 0
	h.awaitPending = false
	return seq, pending
}

func (h *jumpHostAdapter) setWaitTimedOut(timedOut bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.waitTimedOut = timedOut
}

func (h *jumpHostAdapter) waitDeadlineExceeded() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.waitTimedOut
}

type rawModeController struct {
	mu    sync.Mutex
	file  *os.File
	state *term.State
}

func (c *rawModeController) Enable() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if appStdin == nil {
		return nil
	}
	if c.state != nil && c.file == appStdin {
		return nil
	}
	if c.state != nil {
		if err := term.Restore(int(c.file.Fd()), c.state); err != nil {
			return err
		}
		c.file = nil
		c.state = nil
	}
	if !term.IsTerminal(int(appStdin.Fd())) {
		return nil
	}

	state, err := term.MakeRaw(int(appStdin.Fd()))
	if err != nil {
		return err
	}
	c.file = appStdin
	c.state = state
	return nil
}

func (c *rawModeController) Disable() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.state == nil || c.file == nil {
		return nil
	}
	err := term.Restore(int(c.file.Fd()), c.state)
	c.file = nil
	c.state = nil
	return err
}
