package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"github.com/creack/pty"
)

var errNotStarted = errors.New("pty host not started")

type PTYHost struct {
	mu         sync.Mutex
	ptmx       *os.File
	output     chan []byte
	cmd        *exec.Cmd
	started    bool
	ptmxOnce   sync.Once
	outputOnce sync.Once
	waitDone   chan struct{}
	waitErr    error
	queueMu    sync.Mutex
	queueCond  *sync.Cond
	queue      [][]byte
	readerDone bool
}

func New() *PTYHost {
	h := &PTYHost{
		output:   make(chan []byte, 32),
		waitDone: make(chan struct{}),
	}
	h.queueCond = sync.NewCond(&h.queueMu)
	return h
}

func (h *PTYHost) Start(ctx context.Context, argv []string, env []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.started {
		return fmt.Errorf("pty host already started")
	}
	if len(argv) == 0 {
		return fmt.Errorf("pty host requires a command")
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if env != nil {
		cmd.Env = env
	}

	ptmx, err := pty.Start(cmd)
	if err != nil {
		h.closeOutput()
		return err
	}

	h.ptmx = ptmx
	h.cmd = cmd
	h.started = true

	go h.readLoop()
	go h.publishLoop()
	go func() {
		<-ctx.Done()
		_ = h.closePTY()
	}()
	go h.reap()

	return nil
}

func (h *PTYHost) WriteInput(data []byte) error {
	h.mu.Lock()
	ptmx := h.ptmx
	h.mu.Unlock()

	if ptmx == nil {
		return errNotStarted
	}

	for len(data) > 0 {
		n, err := ptmx.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}

	return nil
}

func (h *PTYHost) Output() <-chan []byte {
	return h.output
}

func (h *PTYHost) Close() error {
	return h.closePTY()
}

func (h *PTYHost) Resize(cols, rows int) error {
	h.mu.Lock()
	ptmx := h.ptmx
	h.mu.Unlock()

	if ptmx == nil {
		return errNotStarted
	}
	if cols <= 0 || rows <= 0 {
		return fmt.Errorf("invalid PTY size %dx%d", cols, rows)
	}

	return pty.Setsize(ptmx, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
}

func (h *PTYHost) Wait() error {
	h.mu.Lock()
	cmd := h.cmd
	h.mu.Unlock()

	if cmd == nil {
		return errNotStarted
	}

	<-h.waitDone

	h.mu.Lock()
	defer h.mu.Unlock()
	return h.waitErr
}

func (h *PTYHost) readLoop() {
	defer h.closePTY()
	defer h.finishReader()

	buf := make([]byte, 4096)
	for {
		h.mu.Lock()
		ptmx := h.ptmx
		h.mu.Unlock()

		if ptmx == nil {
			return
		}

		n, err := ptmx.Read(buf)
		if n > 0 {
			chunk := append([]byte(nil), buf[:n]...)
			h.enqueue(chunk)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			if errors.Is(err, os.ErrClosed) {
				return
			}
			var pathError *os.PathError
			if errors.As(err, &pathError) {
				return
			}
			return
		}
	}
}

func (h *PTYHost) publishLoop() {
	defer h.closeOutput()

	for {
		chunk, ok := h.nextChunk()
		if !ok {
			return
		}
		h.output <- chunk
	}
}

func (h *PTYHost) reap() {
	h.mu.Lock()
	cmd := h.cmd
	h.mu.Unlock()
	if cmd == nil {
		return
	}

	err := cmd.Wait()

	h.mu.Lock()
	h.waitErr = err
	h.mu.Unlock()
	close(h.waitDone)
}

func (h *PTYHost) enqueue(chunk []byte) {
	h.queueMu.Lock()
	defer h.queueMu.Unlock()

	h.queue = append(h.queue, chunk)
	h.queueCond.Signal()
}

func (h *PTYHost) nextChunk() ([]byte, bool) {
	h.queueMu.Lock()
	defer h.queueMu.Unlock()

	for len(h.queue) == 0 && !h.readerDone {
		h.queueCond.Wait()
	}
	if len(h.queue) == 0 {
		return nil, false
	}

	chunk := h.queue[0]
	h.queue[0] = nil
	h.queue = h.queue[1:]
	return chunk, true
}

func (h *PTYHost) finishReader() {
	h.queueMu.Lock()
	defer h.queueMu.Unlock()

	h.readerDone = true
	h.queueCond.Broadcast()
}

func (h *PTYHost) closePTY() error {
	h.ptmxOnce.Do(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.ptmx != nil {
			_ = h.ptmx.Close()
			h.ptmx = nil
		}
	})
	return nil
}

func (h *PTYHost) closeOutput() {
	h.outputOnce.Do(func() {
		close(h.output)
	})
}
