package host

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHostRoundTripsInputAndOutput(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")

	h := New()
	ctx := context.Background()

	cmd := []string{os.Args[0], "-test.run=TestHelperProcess", "--", "echo-back"}
	if err := h.Start(ctx, cmd, nil); err != nil {
		t.Fatal(err)
	}

	if err := h.WriteInput([]byte("ping\n")); err != nil {
		t.Fatal(err)
	}

	select {
	case chunk := <-h.Output():
		if !bytes.Contains(chunk, []byte("ping")) {
			t.Fatalf("expected echoed ping, got %q", chunk)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PTY output")
	}
}

func TestHostWaitDoesNotDependOnOutputDrain(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")

	h := New()
	ctx := context.Background()

	cmd := []string{os.Args[0], "-test.run=TestHelperProcess", "--", "spam"}
	if err := h.Start(ctx, cmd, nil); err != nil {
		t.Fatal(err)
	}

	waitErrCh := make(chan error, 1)
	go func() {
		waitErrCh <- h.Wait()
	}()

	select {
	case err := <-waitErrCh:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for host wait")
	}

	deadline := time.After(2 * time.Second)
	var output strings.Builder
	for {
		select {
		case chunk, ok := <-h.Output():
			if !ok {
				got := strings.TrimSpace(strings.ReplaceAll(output.String(), "\r\n", "\n"))
				lines := strings.Split(got, "\n")
				if len(lines) != 1024 {
					t.Fatalf("expected 1024 lines, got %d", len(lines))
				}
				return
			}
			output.Write(chunk)
		case <-deadline:
			t.Fatal("timed out waiting for output channel to close")
		}
	}
}

func TestHostCancelReleasesWait(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")

	h := New()
	ctx, cancel := context.WithCancel(context.Background())

	cmd := []string{os.Args[0], "-test.run=TestHelperProcess", "--", "block"}
	if err := h.Start(ctx, cmd, nil); err != nil {
		t.Fatal(err)
	}

	waitErrCh := make(chan error, 1)
	go func() {
		waitErrCh <- h.Wait()
	}()

	time.AfterFunc(50*time.Millisecond, cancel)

	select {
	case err := <-waitErrCh:
		if err == nil {
			t.Fatal("expected wait to return an error after cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for host wait after cancel")
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-h.Output():
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for output channel to close after cancel")
		}
	}
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}

	args := os.Args
	mode := ""
	for i, arg := range args {
		if arg != "--" || len(args) <= i+1 {
			continue
		}
		mode = args[i+1]
		break
	}

	switch mode {
	case "echo-back":
		_, _ = io.Copy(os.Stdout, os.Stdin)
		os.Exit(0)
	case "spam":
		for i := 0; i < 1024; i++ {
			_, _ = fmt.Fprintf(os.Stdout, "spam-%04d\n", i)
		}
		os.Exit(0)
	case "block":
		select {}
	default:
		os.Exit(2)
	}
}
